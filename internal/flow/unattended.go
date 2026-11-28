package flow

import (
	"fmt"
	"slices"
)

// A scheduled flow runs with nobody watching, and whoever can write to the bkn
// account can have changed it since anybody looked. Attended, an allowed
// prefix admits any further argument; unattended it does not. This narrows
// what a changed definition can do. It is not a sandbox.

// unattended refuses a command a scheduled flow may not run. It applies after
// the prefix allowlist, and only ever takes away.
func (l Limits) unattended(argv []string, stdin, dir string) error {
	if !l.Unattended {
		return nil
	}
	if dir != "" {
		return fmt.Errorf("a scheduled flow cannot set a command's dir")
	}
	prefixes, err := ParsePrefixes(l.Commands)
	if err != nil {
		return err
	}
	var refused error
	for _, prefix := range prefixes {
		if _, ok := Match([]Prefix{prefix}, argv); !ok {
			continue
		}
		rest := argv[len(prefix.Fields):]
		patterns := l.ArgRules[prefix.Raw]
		i := slices.IndexFunc(rest, func(arg string) bool {
			return !slices.ContainsFunc(patterns, func(p string) bool { return matchArg(p, arg) })
		})
		switch {
		case i >= 0:
			// The argument is not repeated: it may hold a value from this run.
			refused = fmt.Errorf("a scheduled flow may add only listed arguments after %q, and argument %d "+
				"is not one. It may add: %s. An operator can permit more with "+
				"`ahub config set --allow-cmd-arg '%s <pattern>'`",
				prefix.Raw, i+1, patternList(patterns), prefix.Raw)
		case stdin != "" && !slices.Contains(l.StdinCmds, prefix.Raw):
			refused = fmt.Errorf("a scheduled flow may not send stdin to %q; an operator can permit it with "+
				"`ahub config set --allow-cmd-stdin '%s'`", prefix.Raw, prefix.Raw)
		default:
			return nil
		}
	}
	return refused
}
