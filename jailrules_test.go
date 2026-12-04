package main

import "testing"

func TestAJailStaysWhileAModelCanStillReachTheCommand(t *testing.T) {
	cases := []struct {
		name       string
		flow, tool []string
		kept       bool
	}{
		{"flow only", []string{"git log"}, nil, true},
		{"model only", nil, []string{"git log"}, true},
		{"neither", []string{"ls"}, []string{"ls"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &Config{AllowCmds: c.flow, AllowToolCmds: c.tool, Jails: map[string]string{"git log": ""}}

			dropUnusedJails(p)

			if _, ok := p.Jails["git log"]; ok != c.kept {
				t.Errorf("kept=%v, want %v", ok, c.kept)
			}
		})
	}
}

func TestAModelsCommandsFollowTheMachinesJailRules(t *testing.T) {
	t.Setenv("AHUB_CELL", "/opt/cell")
	c := Config{Jails: map[string]string{"git": ""}, RequireJail: true}

	p := c.toolPolicy()

	if p.Cell != "/opt/cell" || !p.RequireJail || len(p.Jails) != 1 {
		t.Errorf("policy=%+v", p)
	}
}

func TestDenyingAToolCommandDropsItsJailAndPermittingItBringsNoneBack(t *testing.T) {
	p := &Config{AllowToolCmds: []string{"git log"}, Jails: map[string]string{"git log": ""}}

	applyConfigSet(parse([]string{"--deny-tool-cmd", "git log"}), p)

	if len(p.Jails) != 0 {
		t.Errorf("jails=%v, want none", p.Jails)
	}
}

func TestAJailFitsAToolCommandPermittedInTheSameCall(t *testing.T) {
	p := &Config{}

	applyConfigSet(parse([]string{"--allow-tool-cmd", "git log", "--jail", "git log -- --net none"}), p)

	if p.Jails["git log"] != "--net none" {
		t.Errorf("jails=%v", p.Jails)
	}
}
