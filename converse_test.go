package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/javimosch/agents-hub/internal/flow"
)

// dialogue is a flow that says something, asks for a secret, then asks again
// before it uses the secret.
func dialogue() *flow.Flow {
	return &flow.Flow{Name: "f", Start: "hello", Steps: map[string]flow.Step{
		"hello": {Type: flow.TypeMessage, Text: "welcome", Next: "mail"},
		"mail":  {Type: flow.TypeCollect, Var: "mail", Prompt: "Email?", Required: true, Next: "pw"},
		"pw":    {Type: flow.TypeCollect, Var: "pw", Prompt: "Password?", Required: true, Secret: true, Next: "terms"},
		"terms": {Type: flow.TypeCollect, Var: "terms", Prompt: "Accept?", Required: true, Next: "use"},
		"use": {Type: flow.TypeCond, When: []flow.Branch{{Var: "pw", Op: flow.OpEq, Value: "s3cret", Next: "bye"}},
			Else: "no"},
		"bye": {Type: flow.TypeMessage, Text: "bye", Next: "end"},
		"no":  {Type: flow.TypeEnd, Status: flow.StatusFailed},
		"end": {Type: flow.TypeEnd},
	}}
}

type script struct {
	answers []string // "<quit>" leaves
	asked   []string
	said    []string
	saved   []string // the status and need at each save
}

func (s *script) talk(t *testing.T, run *flow.Run) {
	t.Helper()
	f := dialogue()
	engine := &flow.Engine{Flow: f}
	err := converse(run, conversation{
		advance: func(in map[string]string) {
			if run.Status == "" || run.Steps == 0 {
				engine.Start(context.Background(), run)
				return
			}
			engine.Resume(context.Background(), run, in)
		},
		save: func() error {
			state := run.Status
			if run.Needs != nil {
				state += " " + run.Needs.Var
			}
			if _, kept := run.Data["pw"]; kept {
				state += " WITH THE SECRET"
			}
			s.saved = append(s.saved, state)
			return nil
		},
		ask: func(n flow.Need) (string, error) {
			// What is being asked was saved before the question was put.
			if last := s.saved[len(s.saved)-1]; last != "paused "+n.Var {
				t.Errorf("asked %s when the last save was %q", n.Var, last)
			}
			label := n.Prompt
			if n.Secret {
				label += " (secret)"
			}
			s.asked = append(s.asked, label)
			if len(s.answers) == 0 || s.answers[0] == "<quit>" {
				return "", errors.New("left")
			}
			a := s.answers[0]
			s.answers = s.answers[1:]
			return a, nil
		},
		say: func(m string) { s.said = append(s.said, m) },
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func TestAConversationAsksEachThingOnceAndFinishes(t *testing.T) {
	s := &script{answers: []string{"a@b", "s3cret", "yes"}}
	run := flow.NewRun(dialogue(), nil)
	s.talk(t, run)
	if run.Status != flow.StatusCompleted {
		t.Fatalf("status %s (%s)", run.Status, run.Error)
	}
	// The secret is held while the command runs, so a later pause does not
	// make a person type it twice.
	if want := []string{"Email?", "Password? (secret)", "Accept?"}; !slices.Equal(s.asked, want) {
		t.Errorf("asked %q, want %q", s.asked, want)
	}
	if want := []string{"welcome", "bye"}; !slices.Equal(s.said, want) {
		t.Errorf("said %q, want each message once", s.said)
	}
	if strings.Contains(strings.Join(s.saved, "|"), "SECRET") {
		t.Errorf("a save held the secret: %q", s.saved)
	}
}

func TestAnEmptyRequiredAnswerIsAskedAgain(t *testing.T) {
	s := &script{answers: []string{"", "a@b", "", "s3cret", "yes"}}
	run := flow.NewRun(dialogue(), nil)
	s.talk(t, run)
	if run.Status != flow.StatusCompleted || len(s.asked) != 5 {
		t.Errorf("status %s after %q", run.Status, s.asked)
	}
}

func TestLeavingKeepsAResumableRunWithoutTheSecret(t *testing.T) {
	s := &script{answers: []string{"a@b", "s3cret", "<quit>"}}
	run := flow.NewRun(dialogue(), nil)
	s.talk(t, run)
	if run.Status != flow.StatusPaused || run.Needs == nil || run.Needs.Var != "terms" {
		t.Fatalf("status %s needs %+v", run.Status, run.Needs)
	}
	if _, kept := run.Data["pw"]; kept || strings.Contains(strings.Join(s.saved, "|"), "SECRET") {
		t.Error("the secret was kept")
	}
}

// A secret given with the command is held like a typed one.
func TestASecretGivenAtTheStartIsNotAskedFor(t *testing.T) {
	s := &script{answers: []string{"a@b", "yes"}}
	f := dialogue()
	engine := &flow.Engine{Flow: f}
	given := map[string]string{"pw": "s3cret"}
	run := flow.NewRun(f, given)
	err := converse(run, conversation{
		advance: func(in map[string]string) {
			if run.Steps == 0 {
				engine.Start(context.Background(), run)
				return
			}
			engine.Resume(context.Background(), run, in)
		},
		save: func() error { return nil },
		ask: func(n flow.Need) (string, error) {
			s.asked = append(s.asked, n.Var)
			a := s.answers[0]
			s.answers = s.answers[1:]
			return a, nil
		},
		say: func(string) {},
	}, map[string]string{"pw": "s3cret"})
	if err != nil || run.Status != flow.StatusCompleted || !slices.Equal(s.asked, []string{"mail", "terms"}) {
		t.Errorf("err %v status %s (%s) asked %q", err, run.Status, run.Error, s.asked)
	}
}

func TestOnlyTheTimeSpentRunningCountsAgainstTheTimeout(t *testing.T) {
	clock := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	b := &budget{left: 10 * time.Second, now: func() time.Time { return clock }}
	var given []time.Duration
	work := func(took time.Duration) {
		b.spend(func(allowed time.Duration) {
			given = append(given, allowed)
			clock = clock.Add(took)
		})
	}
	work(3 * time.Second)
	clock = clock.Add(time.Hour) // somebody went to find their password
	work(4 * time.Second)
	work(0)
	want := []time.Duration{10 * time.Second, 7 * time.Second, 3 * time.Second}
	if !slices.Equal(given, want) {
		t.Errorf("each stretch was allowed %v, want %v", given, want)
	}
}

// Asking for the opposite must never be read as asking to be prompted.
func TestOnlyAPlainOrTrueInteractiveFlagTurnsPromptingOn(t *testing.T) {
	cases := map[string]bool{"-i": true, "--interactive": true, "--interactive=true": true,
		"--interactive=false": false, "--interactive=0": false, "--interactive=no": false}
	for arg, want := range cases {
		if got := parse([]string{"run", "f", arg}).has("interactive"); got != want {
			t.Errorf("%s: interactive = %v, want %v", arg, got, want)
		}
	}
}
