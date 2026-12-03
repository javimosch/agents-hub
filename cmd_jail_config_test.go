package main

import (
	"reflect"
	"testing"
)

func jails(t *testing.T, env []string) any { return shownConfig(t, env)["jails"] }

func TestConfigStoresAndRemovesJailRules(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	// The command may be permitted in the same call. No "--" means cell's
	// defaults: no network, no host files.
	mustCLI(t, env, "config", "set", "--allow-cmd", "git", "--allow-cmd", "df -P",
		"--jail", "git log -- --bind /srv/repo:/repo:ro --workdir /repo", "--jail", "df -P")

	want := map[string]any{"git log": "--bind /srv/repo:/repo:ro --workdir /repo", "df -P": ""}
	if got := jails(t, env); !reflect.DeepEqual(got, want) {
		t.Errorf("jails = %v, want %v", got, want)
	}
	mustCLI(t, env, "config", "set", "--jail", "df -P -- --net host", "--unjail", "git log")
	if got := jails(t, env); !reflect.DeepEqual(got, map[string]any{"df -P": "--net host"}) {
		t.Errorf("after replace and unjail: %v", got)
	}
}

func TestAJailRuleThatCouldNotWorkIsRefused(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	mustCLI(t, env, "config", "set", "--allow-cmd", "df")

	for _, rule := range []string{"curl", "-- --net none", "df -- --status-file /tmp/x", "df -- --", "df -- net"} {
		if _, err := cli(t, env, "config", "set", "--jail", rule); err == nil {
			t.Errorf("--jail %q was accepted", rule)
		}
	}
}

// Taking a permission away must never leave a command that is still permitted
// running without its jail.
func TestDenyingACommandKeepsTheJailOfWhatStaysPermitted(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	mustCLI(t, env, "config", "set", "--allow-cmd", "git", "--allow-cmd", "git log", "--allow-cmd", "df",
		"--jail", "git log", "--jail", "df")

	mustCLI(t, env, "config", "set", "--deny-cmd", "git log", "--deny-cmd", "df")

	if got := jails(t, env); !reflect.DeepEqual(got, map[string]any{"git log": ""}) {
		t.Errorf("jails = %v: git is still permitted, so git log stays jailed; df is gone", got)
	}
}

func TestRequireJailIsTurnedOnAndOff(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	for _, step := range []struct {
		flag string
		want bool
	}{{"--require-jail", true}, {"--require-jail=false", false}, {"--require-jail=true", true}} {
		mustCLI(t, env, "config", "set", step.flag)
		if got := shownConfig(t, env)["require_jail"]; got != step.want {
			t.Errorf("after %s: require_jail = %v", step.flag, got)
		}
	}
	if _, err := cli(t, env, "config", "set", "--require-jail=maybe"); err == nil {
		t.Error("--require-jail=maybe was accepted")
	}
}

func TestEveryFlowRunCarriesTheJailRules(t *testing.T) {
	t.Setenv("AHUB_CELL", "/opt/x/cell")
	cfg := Config{Jails: map[string]string{"df": ""}, RequireJail: true}

	for _, unattended := range []bool{false, true} {
		lim := cfg.flowLimits(unattended)
		if _, ok := lim.Jails["df"]; !ok || !lim.RequireJail || lim.Cell != "/opt/x/cell" {
			t.Errorf("unattended=%v: %+v", unattended, lim)
		}
	}
}
