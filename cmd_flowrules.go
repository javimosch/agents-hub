package main

import (
	"slices"
	"strings"

	"github.com/javimosch/agents-hub/internal/flow"
	"github.com/javimosch/agents-hub/internal/out"
)

// applyFlowRules changes what SCHEDULED flows may do here: the runner's name,
// further arguments per allowed command, and which commands may be sent stdin.
// It runs after --allow-cmd, so a command and its rules fit in one call.
func applyFlowRules(fl *flags, p *Config) (changed []string, asked bool) {
	if v := fl.str("runner"); v != "" {
		p.Runner, changed, asked = v, append(changed, "runner"), true
	}
	policy := flow.ToolPolicy{Commands: p.AllowCmds}
	refuse := func(err error) {
		out.Fail(out.InvalidValue, "invalid_value", err.Error(),
			"ahub config set --allow-cmd '<prefix>' --allow-cmd-arg '<prefix> <pattern>'")
	}
	for _, rule := range fl.list("allow-cmd-arg") {
		asked = true
		prefix, patterns, err := policy.SplitRule(rule)
		if err != nil {
			refuse(err)
		}
		for _, pattern := range patterns {
			if !contains(p.AllowCmdArgs[prefix], pattern) {
				if p.AllowCmdArgs == nil {
					p.AllowCmdArgs = map[string][]string{}
				}
				p.AllowCmdArgs[prefix] = append(p.AllowCmdArgs[prefix], pattern)
				changed = append(changed, "allow_cmd_args")
			}
		}
	}
	for _, rule := range fl.list("deny-cmd-arg") {
		asked = true
		prefix, patterns, err := policy.SplitRule(rule)
		if err != nil {
			refuse(err)
		}
		kept := slices.DeleteFunc(slices.Clone(p.AllowCmdArgs[prefix]), func(have string) bool {
			return contains(patterns, have)
		})
		if len(kept) != len(p.AllowCmdArgs[prefix]) {
			changed = append(changed, "allow_cmd_args")
		}
		if len(kept) == 0 {
			delete(p.AllowCmdArgs, prefix)
		} else {
			p.AllowCmdArgs[prefix] = kept
		}
	}
	for _, c := range fl.list("allow-cmd-stdin") {
		asked = true
		prefix := strings.Join(strings.Fields(c), " ")
		if !slices.ContainsFunc(p.AllowCmds, func(have string) bool {
			return strings.Join(strings.Fields(have), " ") == prefix
		}) {
			out.Fail(out.InvalidValue, "invalid_value", c+" is not a permitted command",
				"ahub config set --allow-cmd '"+prefix+"' --allow-cmd-stdin '"+prefix+"'")
		}
		if !contains(p.AllowCmdStdin, prefix) {
			p.AllowCmdStdin = append(p.AllowCmdStdin, prefix)
			changed = append(changed, "allow_cmd_stdin")
		}
	}
	for _, c := range fl.list("deny-cmd-stdin") {
		asked = true
		p.AllowCmdStdin = without(p.AllowCmdStdin, strings.Join(strings.Fields(c), " "))
		changed = append(changed, "allow_cmd_stdin")
	}
	return changed, asked
}

// forgetFlowRules drops what a denied command had been permitted.
func forgetFlowRules(p *Config, command string) {
	prefix := strings.Join(strings.Fields(command), " ")
	delete(p.AllowCmdArgs, prefix)
	p.AllowCmdStdin = without(p.AllowCmdStdin, prefix)
}
