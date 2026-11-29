package main

import (
	"reflect"
	"testing"
)

func TestConfigBindsASecretToHostsAndUnbindsIt(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	// The secret may be saved in the same call as its binding.
	mustCLI(t, env, "config", "set", "--secret", "API=abcd1234",
		"--secret-host", "API api.test", "--secret-host", "API api.test:8443")

	got := shownConfig(t, env)["secret_hosts"]

	if want := map[string]any{"API": []any{"api.test", "api.test:8443"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("secret_hosts = %v, want %v", got, want)
	}
	mustCLI(t, env, "config", "set", "--deny-secret-host", "API api.test")
	if want := map[string]any{"API": []any{"api.test:8443"}}; !reflect.DeepEqual(shownConfig(t, env)["secret_hosts"], want) {
		t.Errorf("after unbinding: %v", shownConfig(t, env)["secret_hosts"])
	}
}

func TestABindingThatCouldNeverApplyIsRefused(t *testing.T) {
	env := cliEnv(t, "http://127.0.0.1:1")
	mustCLI(t, env, "config", "set", "--secret", "API=abcd1234")

	for _, rule := range []string{"API", "NOPE api.test", "API https://api.test/path", "API a b"} {
		if _, err := cli(t, env, "config", "set", "--secret-host", rule); err == nil {
			t.Errorf("--secret-host %q was accepted", rule)
		}
	}
}

func TestScheduledAndAttendedLimitsBothCarryTheBindings(t *testing.T) {
	cfg := Config{SecretHosts: map[string][]string{"API": {"api.test"}}}

	for _, unattended := range []bool{false, true} {
		if got := cfg.flowLimits(unattended).SecretHosts["API"]; len(got) != 1 {
			t.Errorf("unattended=%v: bindings = %v", unattended, got)
		}
	}
}
