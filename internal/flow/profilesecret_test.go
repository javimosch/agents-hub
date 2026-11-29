package flow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const profileSecret = "tok-9c41d7+a/b"

func runWithSecret(t *testing.T, e Engine, steps map[string]Step) *Run {
	t.Helper()
	e.Flow = &Flow{Name: "f", Start: "a", Steps: steps}
	e.Secrets = map[string]string{"API": profileSecret}
	run := NewRun(e.Flow, nil)
	e.Start(context.Background(), run)
	return run
}

func kept(t *testing.T, run *Run) string {
	t.Helper()
	b, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAProfileSecretCannotGoWhereItWouldBeKeptOrShownToAModel(t *testing.T) {
	ref := "{{secret.API}}"
	cases := map[string]Step{
		"a set value":    {Type: TypeSet, Var: "v", Value: ref},
		"a message":      {Type: TypeMessage, Text: "key " + ref},
		"a prompt":       {Type: TypeAsk, Agent: "a", Prompt: ref, Var: "o"},
		"a question":     {Type: TypeCollect, Var: "v", Prompt: ref},
		"a script input": {Type: TypeScript, Script: "s", Input: `{"k":"` + ref + `"}`},
	}
	for name, step := range cases {
		t.Run(name, func(t *testing.T) {
			reached := false
			run := runWithSecret(t, Engine{
				Ask: func(context.Context, string, string, string) (string, string, int, error) {
					reached = true
					return "", "", 0, nil
				},
				Script: func(context.Context, string, any) (string, bool, error) {
					reached = true
					return "", true, nil
				},
			}, map[string]Step{"a": step})

			if run.Status != StatusFailed || reached || strings.Contains(kept(t, run), profileSecret) {
				t.Errorf("status=%s reached=%v run=%s", run.Status, reached, kept(t, run))
			}
			problems := Validate(&Flow{Name: "f", Start: "a", Steps: map[string]Step{"a": step}}, nil, nil)
			if !Fatal(problems) {
				t.Error("validate accepted it")
			}
		})
	}
}

func TestAServiceThatRepeatsAProfileSecretDoesNotGetItKept(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := json.Marshal(map[string]string{"got": r.Header.Get("X-Key"), "query": r.URL.RawQuery})
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	var during []string
	e := Engine{Limits: Limits{Hosts: []string{strings.TrimPrefix(srv.URL, "http://")}},
		BeforeStep: func(r *Run) error { b, _ := json.Marshal(r); during = append(during, string(b)); return nil }}

	run := runWithSecret(t, e, map[string]Step{
		"a": {Type: TypeHTTP, URL: srv.URL + "/?k={{secret.API}}", Headers: map[string]string{"X-Key": "{{secret.API}}"}, Var: "r", Next: "b"},
		"b": {Type: TypeMessage, Text: "{{r}}"}})

	if run.Status != StatusCompleted {
		t.Fatalf("status=%s %s", run.Status, run.Error)
	}
	for _, text := range append(during, kept(t, run)) {
		if strings.Contains(text, "9c41d7") {
			t.Errorf("kept the secret: %s", text)
		}
	}
	if !strings.Contains(run.Data["r"], redacted) {
		t.Errorf("r = %q, want it marked", run.Data["r"])
	}
}

func TestWhatACommandOrScriptOrModelRepeatsIsNotKeptEither(t *testing.T) {
	e := Engine{
		Limits: Limits{Commands: []string{"cat"}},
		Script: func(context.Context, string, any) (string, bool, error) { return profileSecret, true, nil },
		Ask: func(context.Context, string, string, string) (string, string, int, error) {
			return "it is " + profileSecret, "t", 1, nil
		},
	}

	// Progress is saved before every step, so cleaning up at the end is late.
	var during []string
	e.BeforeStep = func(r *Run) error { during = append(during, kept(t, r)); return nil }

	run := runWithSecret(t, e, map[string]Step{
		"d": {Type: TypeSet, Var: "z", Value: "last"},
		"a": {Type: TypeCmd, Command: "cat", Stdin: "{{secret.API}}", Var: "c", Next: "b"},
		"b": {Type: TypeScript, Script: "s", Var: "s", Next: "c"},
		"c": {Type: TypeAsk, Agent: "x", Prompt: "p", Var: "o", Next: "d"}})

	if run.Status != StatusCompleted || len(during) != 4 {
		t.Fatalf("status=%s saves=%d error=%s", run.Status, len(during), run.Error)
	}
	for i, text := range append(during, kept(t, run)) {
		if strings.Contains(text, profileSecret) {
			t.Errorf("save %d kept the secret: %s", i, text)
		}
	}
}
