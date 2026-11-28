package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Without a terminal -i must fail before anything happens: not wait, and not
// start a run that nobody will answer.
func TestInteractiveIsRefusedBeforeAnythingRuns(t *testing.T) {
	cases := []struct {
		name string
		args []string
		code int
		typ  string
	}{
		{"no terminal", []string{"flow", "run", "f", "-i"}, 82, "no_terminal"},
		{"long form", []string{"flow", "resume", "r1", "--interactive"}, 82, "no_terminal"},
		{"told both ways", []string{"flow", "run", "f", "-i", "--no-interactive"}, 85, "invalid_value"},
		{"a command that never asks", []string{"flow", "list", "-i"}, 80, "unknown_flag"},
		{"another command", []string{"chat", "--agent", "a", "--message", "m", "-i"}, 80, "unknown_flag"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := 0
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				_, _ = w.Write([]byte(`{"records":[]}`))
			}))
			t.Cleanup(backend.Close)
			cmd := exec.Command(os.Args[0], c.args...)
			cmd.Env = cliEnv(t, backend.URL)
			cmd.Stdin = strings.NewReader("an answer\n")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			var exit *exec.ExitError
			if err := cmd.Run(); !errors.As(err, &exit) {
				t.Fatalf("got %v, want a failing exit", err)
			}
			var body struct {
				Error struct {
					Code int    `json:"code"`
					Type string `json:"type"`
				} `json:"error"`
			}
			if err := json.Unmarshal(stderr.Bytes(), &body); err != nil {
				t.Fatalf("not a typed error: %s", stderr.String())
			}
			if body.Error.Code != c.code || body.Error.Type != c.typ || calls != 0 {
				t.Errorf("got %d %s after %d backend calls, want %d %s and none",
					body.Error.Code, body.Error.Type, calls, c.code, c.typ)
			}
		})
	}
}
