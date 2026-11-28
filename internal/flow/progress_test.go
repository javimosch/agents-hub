package flow

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func twoMessages() *Flow {
	return &Flow{Name: "two", Start: "a", Steps: map[string]Step{
		"a": {Type: TypeMessage, Text: "one", Next: "b"},
		"b": {Type: TypeMessage, Text: "two"},
	}}
}

func TestProgressIsReportedBeforeEachStepHappens(t *testing.T) {
	f, seen := twoMessages(), []string{}
	e := &Engine{Flow: f, BeforeStep: func(r *Run) error {
		seen = append(seen, r.Cursor+":"+string(rune('0'+len(r.Messages))))
		return nil
	}}

	e.Start(context.Background(), NewRun(f, nil))

	if want := []string{"a:0", "b:1"}; !reflect.DeepEqual(seen, want) {
		t.Errorf("reported %v, want %v (cursor:messages already said)", seen, want)
	}
}

func TestAStepThatCannotBeRecordedDoesNotRun(t *testing.T) {
	f := twoMessages()
	e := &Engine{Flow: f, BeforeStep: func(r *Run) error {
		if r.Cursor == "b" {
			return errors.New("store is down")
		}
		return nil
	}}
	run := NewRun(f, nil)

	e.Start(context.Background(), run)

	if len(run.Messages) != 1 || run.Status != StatusFailed || run.Cursor != "b" {
		t.Errorf("messages=%v status=%s cursor=%s, want only the first, failed at b",
			run.Messages, run.Status, run.Cursor)
	}
}
