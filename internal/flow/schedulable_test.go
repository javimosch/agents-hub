package flow

import "testing"

func TestWhatMayBeScheduled(t *testing.T) {
	ask := Step{Type: TypeCollect, Var: "team", Prompt: "which?", Next: "e"}
	need := Step{Type: TypeCollect, Var: "team", Prompt: "which?", Required: true, Next: "e"}
	secret := Step{Type: TypeCollect, Var: "pw", Prompt: "password", Secret: true, Next: "e"}
	set := Step{Type: TypeSet, Var: "team", Value: "ops", Next: "q"}
	end := Step{Type: TypeEnd}
	cases := []struct {
		name   string
		steps  map[string]Step
		inputs map[string]string
		ok     bool
	}{
		{"nothing to ask", map[string]Step{"e": end}, nil, true},
		{"input supplied", map[string]Step{"q": need, "e": end}, map[string]string{"team": "ops"}, true},
		{"input missing", map[string]Step{"q": ask, "e": end}, nil, false},
		{"required input empty", map[string]Step{"q": need, "e": end}, map[string]string{"team": " "}, false},
		{"optional input empty", map[string]Step{"q": ask, "e": end}, map[string]string{"team": ""}, true},
		{"set by another step", map[string]Step{"s": set, "q": ask, "e": end}, nil, true},
		{"asks for a secret", map[string]Step{"q": secret, "e": end}, nil, false},
		{"a secret given as input", map[string]Step{"q": secret, "e": end}, map[string]string{"pw": "x"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Schedulable(&Flow{Name: "f", Start: "e", Steps: c.steps}, c.inputs)

			if (err == nil) != c.ok {
				t.Errorf("err = %v, want schedulable = %v", err, c.ok)
			}
		})
	}
}
