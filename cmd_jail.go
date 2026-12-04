package main

import (
	"slices"
	"strings"

	"github.com/javimosch/agents-hub/internal/out"
)

// applyJailRules changes which commands run inside cell, and under what.
// It runs after --allow-cmd and --allow-tool-cmd, so a command and its jail fit in one call.
func applyJailRules(fl *flags, p *Config) (changed []string, asked bool) {
	refuse := func(why string) {
		out.Fail(out.InvalidValue, "invalid_value", why,
			"ahub config set --allow-cmd '<prefix>' --jail '<prefix> -- --net none'")
	}
	for _, rule := range fl.list("jail") {
		asked = true
		// "<prefix>" or "<prefix> -- <cell flags>"
		prefix, line, _ := strings.Cut(rule+" ", " -- ")
		fields, flags := strings.Fields(prefix), strings.Fields(line)
		switch {
		case len(fields) == 0 || strings.HasPrefix(fields[0], "-"):
			refuse("--jail needs a command prefix, got " + rule)
		case !overlapsAllowed(permitted(p), fields):
			refuse(strings.Join(fields, " ") + " is not a permitted command, so a jail for it would do nothing")
		case len(flags) > 0 && !strings.HasPrefix(flags[0], "--"):
			refuse("after -- come cell's flags, got " + strings.Join(flags, " "))
		case slices.Contains(flags, "--") || slices.Contains(flags, "--status-file"):
			refuse("--status-file and -- are set for you; leave them out of the flags")
		}
		if p.Jails == nil {
			p.Jails = map[string]string{}
		}
		p.Jails[strings.Join(fields, " ")] = strings.Join(flags, " ")
		changed = append(changed, "jails")
	}
	for _, prefix := range fl.list("unjail") {
		asked = true
		key := strings.Join(strings.Fields(prefix), " ")
		if _, ok := p.Jails[key]; ok {
			delete(p.Jails, key)
			changed = append(changed, "jails")
		}
	}
	if fl.has("require-jail") {
		asked = true
		switch fl.str("require-jail") {
		case "", "true":
			p.RequireJail = true
		case "false":
			p.RequireJail = false
		default:
			refuse("--require-jail takes true or false")
		}
		changed = append(changed, "require_jail")
	}
	return changed, asked
}

// permitted is every prefix a flow or a model may run here.
func permitted(p *Config) []string { return slices.Concat(p.AllowCmds, p.AllowToolCmds) }

// overlapsAllowed reports whether a rule could ever apply: it narrows a
// permitted prefix, or covers one.
func overlapsAllowed(allowed []string, rule []string) bool {
	return slices.ContainsFunc(allowed, func(a string) bool {
		have := strings.Fields(a)
		n := min(len(have), len(rule))
		return n > 0 && slices.Equal(have[:n], rule[:n])
	})
}

// dropUnusedJails removes rules nothing permitted can reach any more. A rule
// stays as long as something it covers is still permitted.
func dropUnusedJails(p *Config) {
	for rule := range p.Jails {
		if !overlapsAllowed(permitted(p), strings.Fields(rule)) {
			delete(p.Jails, rule)
		}
	}
}
