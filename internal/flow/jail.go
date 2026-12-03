package flow

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// A jailed command runs inside cell (github.com/javimosch/cell), under flags
// the operator wrote for its prefix. A flow cannot name, change or drop them.
//
// What happened is read from cell's status file, never from the exit code: a
// tool exiting 93 and a jail failing to bind both exit 93. Anything short of a
// clear report is a failure of the jail, and a rule that cannot be honoured
// stops the step: nothing ever falls back to running bare.

// jailFor returns the flags of the most specific rule covering argv.
func (l Limits) jailFor(argv []string) (flags []string, jailed bool) {
	longest := 0
	for rule, line := range l.Jails {
		fields := strings.Fields(rule)
		if len(fields) > longest && len(argv) >= len(fields) && slices.Equal(argv[:len(fields)], fields) {
			longest, flags, jailed = len(fields), strings.Fields(line), true
		}
	}
	return flags, jailed
}

// jail is one command about to run inside cell.
type jail struct {
	cell, dir, status string
	args              []string
}

// newJail wraps a command. Each gets a status file of its own, since runs go
// side by side. close removes it.
func (l Limits) newJail(flags []string, path string, args, env []string) (*jail, error) {
	name := l.Cell
	if name == "" {
		name = "cell"
	}
	cell, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("this command must run jailed, and cell is not available: %w", err)
	}
	dir, err := os.MkdirTemp("", "ahub-jail-")
	if err != nil {
		return nil, err
	}
	j := &jail{cell: cell, dir: dir, status: filepath.Join(dir, "status.json")}
	j.args = append([]string{"run", "--status-file", j.status, "--quiet"}, flags...)
	// By name: cell takes the value from its own environment, so none shows in
	// a process listing. PATH, HOME and TERM are the jail's own.
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if name != "PATH" && name != "HOME" && name != "TERM" {
			j.args = append(j.args, "--env", name)
		}
	}
	j.args = append(append(j.args, "--", path), args...)
	return j, nil
}

func (j *jail) close() { _ = os.RemoveAll(j.dir) }

// result reads what happened. A nil error means the command itself ran and
// ended, with the returned exit code.
func (j *jail) result(rc int, stderr string) (int, error) {
	var s struct {
		Outcome  string `json:"outcome"`
		ExitCode *int   `json:"exit_code"`
		Signal   int    `json:"signal"`
		Stage    int    `json:"stage"`
	}
	raw, err := os.ReadFile(j.status)
	if err == nil {
		err = json.Unmarshal(raw, &s)
	}
	said := strings.TrimSpace(stderr)
	if len(said) > 300 {
		said = said[len(said)-300:]
	}
	switch {
	case err == nil && s.Outcome == "exit" && s.ExitCode != nil:
		return *s.ExitCode, nil
	case err == nil && s.Outcome == "setup_failure":
		return 0, fmt.Errorf("the jail could not be set up (stage %d), so the command did not run: %s", s.Stage, said)
	case err == nil && s.Outcome == "signaled":
		return 0, fmt.Errorf("the jailed command was killed by signal %d", s.Signal)
	}
	return 0, fmt.Errorf("the jail did not report what happened (cell exit %d), so this is not the command's result: %s", rc, said)
}
