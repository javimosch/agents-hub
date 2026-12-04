package flow

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAJailedJobCommandRunsInsideCell(t *testing.T) {
	cell, calls := fakeCell(t, `{"v":1,"outcome":"exit","exit_code":7}`, 7)
	lim := jailed(cell)
	lim.Jails["echo"] = "--net none"
	var w bytes.Buffer

	code, err := RunCmdTo(context.Background(), lim, "echo", []string{"hi"}, &w)

	if err != nil || code != 7 || w.String() != "ran-inside\n" {
		t.Errorf("code=%d err=%v output=%q, want 7 and the output", code, err, w.String())
	}
	got := called(t, calls)
	if !strings.Contains(got, "--net none") || !strings.Contains(got, "/echo hi") {
		t.Errorf("cell was called with %q", got)
	}
}

func TestAJailedJobThatDidNotRunIsNotAResult(t *testing.T) {
	cases := map[string]struct{ status, says string }{
		"setup failure": {`{"v":1,"outcome":"setup_failure","stage":3}`, "could not be set up"},
		"signal":        {`{"v":1,"outcome":"signaled","signal":9}`, "killed by signal 9"},
		"no report":     {"", "did not report"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			cell, _ := fakeCell(t, c.status, 0)

			code, err := RunCmdTo(context.Background(), jailed(cell), "echo", nil, &bytes.Buffer{})

			if err == nil || !strings.Contains(err.Error(), c.says) || code != -1 {
				t.Errorf("code=%d err=%v, want -1 and %q", code, err, c.says)
			}
		})
	}
}

func TestAJailedJobNeverRunsWithoutItsJail(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	lim := Limits{Commands: []string{"touch"}, Jails: map[string]string{"touch": ""},
		Cell: filepath.Join(t.TempDir(), "no-such-cell")}

	_, err := RunCmdTo(context.Background(), lim, "touch", []string{marker}, &bytes.Buffer{})

	if _, serr := os.Stat(marker); err == nil || serr == nil {
		t.Errorf("err=%v, marker exists=%v", err, serr == nil)
	}
}

func TestRequiringJailsRefusesAnUncoveredModelCommand(t *testing.T) {
	p := ToolPolicy{Commands: []string{"echo", "true"}, Jails: map[string]string{"echo": ""}, RequireJail: true}

	if _, err := p.Resolve("echo", nil); err != nil {
		t.Errorf("covered: %v", err)
	}
	if _, err := p.Resolve("true", nil); err == nil || !strings.Contains(err.Error(), "jail") {
		t.Errorf("uncovered: err=%v, want a refusal naming the jail", err)
	}
	p.RequireJail = false
	if _, err := p.Resolve("true", nil); err != nil {
		t.Errorf("not required: %v", err)
	}
}
