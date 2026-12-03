package flow

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeCell is cell as ahub meets it: an executable that takes
// `run --status-file F ... -- cmd args` and writes F before exiting. The
// statuses and exit codes are those the real one was observed to produce.
// It logs its arguments and runs nothing.
func fakeCell(t *testing.T, status string, rc int) (path string, calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	path, log := filepath.Join(dir, "cell"), filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$*" >> ` + log + `
f=; while [ $# -gt 0 ] && [ "$1" != -- ]; do [ "$1" = --status-file ] && f=$2; shift; done
` + "cat > /dev/null\necho ran-inside\n"
	if status != "" {
		script += "printf '%s' '" + status + "' > \"$f\"\n"
	}
	script += "exit " + itoa(rc) + "\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, func() []string {
		b, _ := os.ReadFile(log)
		return strings.Fields(strings.ReplaceAll(string(b), "\n", " \n "))
	}
}

func itoa(n int) string {
	if n >= 10 {
		return itoa(n/10) + itoa(n%10)
	}
	return string(rune('0' + n))
}

func jailed(cell string) Limits {
	return Limits{Commands: []string{"echo", "true"}, Jails: map[string]string{"echo": ""}, Cell: cell}
}

func called(t *testing.T, calls func() []string) string { return strings.Join(calls(), " ") }

func TestAJailedCommandRunsInsideCell(t *testing.T) {
	cell, calls := fakeCell(t, `{"v":1,"outcome":"exit","exit_code":0}`, 0)
	lim := jailed(cell)
	lim.Jails["echo"] = "--net none --bind /srv/data:/data:ro"

	out, err := RunCmd(context.Background(), lim, "echo", []string{"hi", "--status-file", "x"}, "in")
	if err != nil {
		t.Fatal(err)
	}

	got := called(t, calls)
	status := strings.Fields(got)[2]
	want := "run --status-file " + status + " --quiet --net none --bind /srv/data:/data:ro "
	if !strings.HasPrefix(got, want) || !strings.Contains(got, " -- ") || !strings.Contains(got, "/echo hi --status-file x") {
		t.Errorf("cell was called with %q", got)
	}
	if out.Text != "ran-inside\n" || out.Code != 0 {
		t.Errorf("out = %+v", out)
	}
	if _, err := os.Stat(status); !os.IsNotExist(err) {
		t.Errorf("the status file was left behind: %v", err)
	}
}

func TestTheStatusFileSaysWhatHappenedNotTheExitCode(t *testing.T) {
	cases := []struct {
		name, status string
		rc           int
		code         int
		fails        string // part of the error, or "" for a result
	}{
		{"the tool's own 93", `{"v":1,"outcome":"exit","exit_code":93}`, 93, 93, ""},
		{"the tool's own 0", `{"v":1,"outcome":"exit","exit_code":0}`, 0, 0, ""},
		{"the jail failing with 93", `{"v":1,"outcome":"setup_failure","stage":3}`, 93, 0, "jail could not be set up (stage 3)"},
		{"killed by a signal", `{"v":1,"outcome":"signaled","signal":9,"exit_code":137}`, 137, 0, "killed by signal 9"},
		{"cell's own fault", `{"v":1,"outcome":"internal"}`, 110, 0, "jail"},
		{"no status at all", "", 92, 0, "did not report"},
		{"success without a status", "", 0, 0, "did not report"},
		{"nonsense", `{{{`, 0, 0, "did not report"},
		{"an outcome nobody knows", `{"v":9,"outcome":"fine"}`, 0, 0, "did not report"},
		{"exit without a code", `{"v":1,"outcome":"exit"}`, 0, 0, "did not report"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cell, _ := fakeCell(t, c.status, c.rc)

			out, err := RunCmd(context.Background(), jailed(cell), "echo", nil, "")

			if c.fails != "" {
				if err == nil || !strings.Contains(err.Error(), c.fails) {
					t.Errorf("out=%+v err=%v, want an error saying %q", out, err, c.fails)
				}
				return
			}
			if err != nil || out.Code != c.code {
				t.Errorf("out=%+v err=%v, want code %d", out, err, c.code)
			}
		})
	}
}

func TestAMissingJailNeverMeansRunningWithoutOne(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	lim := Limits{Commands: []string{"touch"}, Jails: map[string]string{"touch": ""},
		Cell: filepath.Join(t.TempDir(), "no-such-cell")}

	_, err := RunCmd(context.Background(), lim, "touch", []string{marker}, "")

	if _, serr := os.Stat(marker); err == nil || serr == nil {
		t.Errorf("err=%v, marker exists=%v", err, serr == nil)
	}
}

func TestTheMostSpecificJailRuleApplies(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string // flags cell is given, "" when not jailed
	}{
		{"the longer prefix", []string{"hello", "x"}, "--pids 9"},
		{"the shorter one", []string{"bye"}, "--net none"},
	}
	for _, c := range cases {
		cell, calls := fakeCell(t, `{"v":1,"outcome":"exit","exit_code":0}`, 0)
		lim := Limits{Commands: []string{"echo"}, Cell: cell,
			Jails: map[string]string{"echo": "--net none", "echo hello": "--pids 9"}}

		if _, err := RunCmd(context.Background(), lim, "echo", c.args, ""); err != nil {
			t.Fatal(err)
		}

		if got := called(t, calls); !strings.Contains(got, "--quiet "+c.want+" ") {
			t.Errorf("%s: cell was called with %q, want %q", c.name, got, c.want)
		}
	}
}

func TestACommandWithoutARuleRunsBareUnlessScheduledOnesMustBeJailed(t *testing.T) {
	cases := []struct {
		name                string
		unattended, require bool
		ok                  bool
	}{
		{"attended", false, false, true},
		{"attended, required", false, true, true},
		{"scheduled", true, false, true},
		{"scheduled, required", true, true, false},
	}
	for _, c := range cases {
		cell, calls := fakeCell(t, "", 0)
		lim := jailed(cell)
		lim.Unattended, lim.RequireJail = c.unattended, c.require

		_, err := RunCmd(context.Background(), lim, "true", nil, "")

		if (err == nil) != c.ok || len(calls()) != 0 {
			t.Errorf("%s: err=%v cell calls=%v, want ok=%v and no jail", c.name, err, calls(), c.ok)
		}
	}
}

func TestAJailedCommandSeesTheAllowedVariablesByNameOnly(t *testing.T) {
	t.Setenv("AHUB_TEST_ALLOWED", "val-ue")
	t.Setenv("AHUB_TEST_OTHER", "nope")
	t.Setenv("LANG", "C.UTF-8")
	cell, calls := fakeCell(t, `{"v":1,"outcome":"exit","exit_code":0}`, 0)
	lim := jailed(cell)
	lim.Env = []string{"AHUB_TEST_ALLOWED"}

	if _, err := RunCmd(context.Background(), lim, "echo", nil, ""); err != nil {
		t.Fatal(err)
	}

	got := called(t, calls)
	if !strings.Contains(got, "--env AHUB_TEST_ALLOWED") || !strings.Contains(got, "--env LANG") {
		t.Errorf("allowed names not passed: %q", got)
	}
	if strings.Contains(got, "val-ue") || strings.Contains(got, "AHUB_TEST_OTHER") || strings.Contains(got, "--env HOME") {
		t.Errorf("passed too much: %q", got)
	}
}

func TestAFlowCannotChooseAJailedCommandsFolder(t *testing.T) {
	cell, calls := fakeCell(t, "", 0)

	_, err := RunCmdIn(context.Background(), jailed(cell), "echo", nil, "", t.TempDir())

	if err == nil || len(calls()) != 0 {
		t.Errorf("err=%v calls=%v", err, calls())
	}
}

func TestCommandsRunningTogetherGetStatusFilesOfTheirOwn(t *testing.T) {
	cell, calls := fakeCell(t, `{"v":1,"outcome":"exit","exit_code":0}`, 0)
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := RunCmd(context.Background(), jailed(cell), "echo", nil, ""); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()

	seen, fields := map[string]bool{}, calls()
	for i, f := range fields {
		if f == "--status-file" {
			seen[fields[i+1]] = true
		}
	}
	if len(seen) != 6 {
		t.Errorf("%d distinct status files for 6 runs", len(seen))
	}
}
