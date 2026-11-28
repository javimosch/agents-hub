package flow

import (
	"fmt"
	"slices"
	"strings"
)

// Schedulable says why a flow could not run with nobody there: it would stop
// to ask for something, or it needs a secret input, which is never stored.
// A value another step sets counts as available, whichever path sets it, so a
// run can still pause; the schedule is then held.
func Schedulable(f *Flow, inputs map[string]string) error {
	secrets := SecretVars(f)
	if len(secrets) > 0 {
		return fmt.Errorf("it asks for the secret %s when it runs; a scheduled flow can only use the "+
			"runner's own secrets, as {{secret.NAME}}", strings.Join(secrets, ", "))
	}
	set := map[string]bool{}
	for _, s := range f.Steps {
		if s.Type != TypeCollect && s.Var != "" {
			set[s.Var] = true
		}
	}
	var missing []string
	for _, s := range f.Steps {
		if s.Type != TypeCollect || set[s.Var] {
			continue
		}
		v, given := inputs[s.Var]
		if (!given || (s.Required && strings.TrimSpace(v) == "")) && !slices.Contains(missing, s.Var) {
			missing = append(missing, s.Var)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("nobody will be there to give it %s; add --input <name>=<value>",
			strings.Join(missing, ", "))
	}
	return nil
}
