package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// failure runs the CLI and returns exit code and stderr; it must fail.
func failure(t *testing.T, env []string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = env
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	ee, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("ahub %v: want a failure, got %v", args, err)
	}
	return ee.ExitCode(), stderr.String()
}

func TestSetProfileRefusesAnUnknownProfile(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	mustCLI(t, env, "config", "set", "--model", "m1")
	code, msg := failure(t, env, "config", "set-profile", "ghost")
	if code == 0 || !strings.Contains(msg, "unknown_profile") || !strings.Contains(msg, "ghost") ||
		!strings.Contains(msg, "default") || !strings.Contains(msg, `"recoverable":false`) {
		t.Errorf("exit %d: %s", code, msg)
	}
	if got := shownConfig(t, env)["model"]; got != "m1" {
		t.Errorf("active profile changed: model = %v", got)
	}
	mustCLI(t, env, "config", "set", "--profile", "other", "--model", "m2")
	mustCLI(t, env, "config", "set-profile", "other")
}

func TestConfigSetRejectsBadValuesNamingTheFlag(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	cases := [][]string{
		{"--provider-url", "::not a url"}, {"--provider-url", "ftp://x"},
		{"--allow-cmd", ""}, {"--allow-cmd", "echo hi; rm -rf /"},
		{"--timeout", "abc"}, {"--timeout", "0"}, {"--daily-token-budget", "-100"},
	}
	for _, c := range cases {
		code, msg := failure(t, env, append([]string{"config", "set"}, c...)...)
		if code == 0 || !strings.Contains(msg, "invalid_value") || !strings.Contains(msg, c[0]) ||
			strings.Contains(msg, "give at least one") {
			t.Errorf("%v: exit %d: %s", c, code, msg)
		}
	}
	cfg := shownConfig(t, env)
	if cfg["provider_url"] != "" || cfg["allow_cmds"] != nil {
		t.Errorf("a rejected value was stored: %v", cfg)
	}
}
