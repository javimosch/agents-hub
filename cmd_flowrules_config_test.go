package main

import (
	"reflect"
	"testing"
)

func shownConfig(t *testing.T, env []string) map[string]any {
	t.Helper()
	body, err := cli(t, env, "config", "show")
	if err != nil {
		t.Fatal(err)
	}
	return body["config"].(map[string]any)
}

func TestConfigStoresAndRevokesScheduledFlowRules(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	mustCLI(t, env, "config", "set", "--runner", "box-a", "--allow-cmd", "curl", "--allow-cmd", "cat",
		"--allow-cmd-arg", "curl -s https://x/*", "--allow-cmd-stdin", "cat")

	got := shownConfig(t, env)

	if got["runner"] != "box-a" {
		t.Errorf("runner = %v", got["runner"])
	}
	if want := map[string]any{"curl": []any{"-s", "https://x/*"}}; !reflect.DeepEqual(got["allow_cmd_args"], want) {
		t.Errorf("rules = %v, want %v", got["allow_cmd_args"], want)
	}
	if want := []any{"cat"}; !reflect.DeepEqual(got["allow_cmd_stdin"], want) {
		t.Errorf("stdin = %v, want %v", got["allow_cmd_stdin"], want)
	}

	mustCLI(t, env, "config", "set", "--deny-cmd-arg", "curl -s")
	if want := map[string]any{"curl": []any{"https://x/*"}}; !reflect.DeepEqual(shownConfig(t, env)["allow_cmd_args"], want) {
		t.Errorf("after deny-cmd-arg: %v", shownConfig(t, env)["allow_cmd_args"])
	}
	// Permitting a command again must not bring old permissions back.
	mustCLI(t, env, "config", "set", "--deny-cmd", "curl", "--deny-cmd", "cat")
	mustCLI(t, env, "config", "set", "--allow-cmd", "curl", "--allow-cmd", "cat")
	after := shownConfig(t, env)
	if rules, _ := after["allow_cmd_args"].(map[string]any); len(rules) != 0 {
		t.Errorf("argument rules came back: %v", rules)
	}
	if stdin, _ := after["allow_cmd_stdin"].([]any); len(stdin) != 0 {
		t.Errorf("stdin permission came back: %v", stdin)
	}
}

func TestAScheduledFlowRuleForAnUnpermittedCommandIsRefused(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")

	for _, args := range [][]string{
		{"config", "set", "--allow-cmd-arg", "curl -s"},
		{"config", "set", "--allow-cmd-stdin", "cat"},
	} {
		if _, err := cli(t, env, args...); err == nil {
			t.Errorf("ahub %v succeeded: it would silently do nothing", args)
		}
	}
}

func TestScheduledRunsGetTheStrictLimitsAndOthersDoNot(t *testing.T) {
	cfg := Config{AllowCmds: []string{"cat"}, AllowCmdStdin: []string{"cat"},
		AllowCmdArgs: map[string][]string{"cat": {"-n"}}}

	attended := cfg.flowLimits(false)
	unattended := cfg.flowLimits(true)

	if attended.Unattended || !unattended.Unattended {
		t.Errorf("unattended: attended=%v scheduled=%v", attended.Unattended, unattended.Unattended)
	}
	if len(unattended.StdinCmds) != 1 || len(unattended.ArgRules["cat"]) != 1 {
		t.Errorf("rules not carried: %+v", unattended)
	}
}
