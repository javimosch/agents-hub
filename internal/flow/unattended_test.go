package flow

import (
	"context"
	"strings"
	"testing"
)

func TestAnUnattendedCommandTakesOnlyListedArguments(t *testing.T) {
	lim := Limits{
		Unattended: true,
		Commands:   []string{"echo", "printf hello", "true"},
		ArgRules:   map[string][]string{"echo": {"hi", "--n=*"}, "printf hello": {"w*"}},
	}
	cases := []struct {
		name    string
		command string
		args    []string
		ok      bool
	}{
		{"no arguments", "true", nil, true},
		{"an argument nobody listed", "true", []string{"x"}, false},
		{"a listed value", "echo", []string{"hi"}, true},
		{"another value", "echo", []string{"bye"}, false},
		{"one of two unlisted", "echo", []string{"hi", "bye"}, false},
		{"a listed flag", "echo", []string{"--n=3"}, true},
		{"an unlisted flag", "echo", []string{"-e"}, false},
		{"after a longer prefix", "printf", []string{"hello", "world"}, true},
		{"prefix words written in the command", "printf hello", []string{"world"}, false},
		{"outside the longer prefix", "printf", []string{"bye"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := RunCmd(context.Background(), lim, c.command, c.args, "")

			if (err == nil) != c.ok {
				t.Errorf("err = %v, want allowed = %v", err, c.ok)
			}
		})
	}
}

func TestAnAttendedCommandStillTakesAnyArgument(t *testing.T) {
	lim := Limits{Commands: []string{"echo"}}

	if _, err := RunCmdIn(context.Background(), lim, "echo", []string{"-n", "x"}, "in", t.TempDir()); err != nil {
		t.Errorf("err = %v, want none: somebody asked for this run", err)
	}
}

// An allowed shell with no arguments runs whatever arrives on stdin, so stdin
// is a permission of its own.
func TestAnUnattendedCommandGetsStdinOnlyIfPermitted(t *testing.T) {
	lim := Limits{Unattended: true, Commands: []string{"sh", "cat"}, StdinCmds: []string{"cat"}}

	if _, err := RunCmd(context.Background(), lim, "sh", nil, "echo owned"); err == nil {
		t.Error("a flow fed a script to a shell that has no argument rules")
	}
	out, err := RunCmd(context.Background(), lim, "cat", nil, "data")
	if err != nil || strings.TrimSpace(out.Text) != "data" {
		t.Errorf("permitted stdin: out = %+v, err = %v", out, err)
	}
}

func TestAnUnattendedCommandCannotChooseItsDirectory(t *testing.T) {
	lim := Limits{Unattended: true, Commands: []string{"true"}}

	if _, err := RunCmdIn(context.Background(), lim, "true", nil, "", t.TempDir()); err == nil {
		t.Error("a flow chose the directory an unattended command runs in")
	}
}
