package main

import (
	"slices"
	"strings"

	"github.com/javimosch/agents-hub/internal/out"
)

// applySecretHostRules binds secrets to the hosts they may be sent to. It runs
// after --secret, so a secret and its binding fit in one call.
func applySecretHostRules(fl *flags, p *Config) (changed []string, asked bool) {
	read := func(rule string) (name, host string) {
		fields := strings.Fields(rule)
		if len(fields) != 2 || strings.ContainsAny(fields[1], "/?#@") {
			out.Fail(out.InvalidValue, "invalid_value",
				"a binding is '<SECRET> <host>' or '<SECRET> <host:port>', got "+rule,
				"ahub config set --secret-host 'API_TOKEN api.example.com'")
		}
		return fields[0], fields[1]
	}
	for _, rule := range fl.list("secret-host") {
		asked = true
		name, host := read(rule)
		if _, ok := p.Secrets[name]; !ok {
			out.Fail(out.InvalidValue, "invalid_value", "there is no secret named "+name,
				"ahub config set --secret "+name+"=<value> --secret-host '"+name+" "+host+"'")
		}
		if !contains(p.SecretHosts[name], host) {
			if p.SecretHosts == nil {
				p.SecretHosts = map[string][]string{}
			}
			p.SecretHosts[name] = append(p.SecretHosts[name], host)
			changed = append(changed, "secret_hosts")
		}
	}
	for _, rule := range fl.list("deny-secret-host") {
		asked = true
		name, host := read(rule)
		kept := slices.DeleteFunc(slices.Clone(p.SecretHosts[name]), func(have string) bool { return have == host })
		if len(kept) != len(p.SecretHosts[name]) {
			changed = append(changed, "secret_hosts")
		}
		if len(kept) == 0 {
			delete(p.SecretHosts, name)
		} else {
			p.SecretHosts[name] = kept
		}
	}
	return changed, asked
}
