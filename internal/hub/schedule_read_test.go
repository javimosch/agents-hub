package hub

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/javimosch/agents-hub/internal/bkn"
)

func scheduled(t *testing.T, steps []step, tools *Registry) (*Hub, *ScheduleRun) {
	t.Helper()
	h, f := newTestHub(t)
	f.seed(RefAgents, map[string]any{"name": "a", "model": "m"})
	id := f.seed(RefSchedules, map[string]any{"name": "s"})
	run, err := h.RunSchedule(context.Background(), RunScheduleOptions{
		Schedule: Schedule{ID: id, Name: "s", Agent: "a", EverySecs: 60, Prompt: "go"},
		Provider: &scripted{steps: steps}, Registry: tools, Trigger: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return h, run
}

func TestOneScheduleRunReadsBackWithItsAnswerAndToolCalls(t *testing.T) {
	ran := 0
	h, run := scheduled(t, []step{asksFor(1, "c1"), answer("all well", 2)}, noopRegistry(&ran))
	got, err := h.GetScheduleRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != run.ID || got.Answer != "all well" || got.Status != "ok" || got.Tokens != 3 {
		t.Errorf("got %+v", got)
	}
	if len(got.ToolRuns) != 1 || got.ToolRuns[0].Name != "noop" || got.ToolRuns[0].Args != "{}" {
		t.Errorf("tool runs = %+v", got.ToolRuns)
	}
}

// What a run did before it failed is what somebody reading it needs.
func TestAFailedScheduleRunKeepsTheToolCallsItMade(t *testing.T) {
	ran := 0
	h, run := scheduled(t, []step{asksFor(1, "c1"), {err: fmt.Errorf("provider down")}}, noopRegistry(&ran))
	got, err := h.GetScheduleRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "failed" || got.Error != "provider down" {
		t.Errorf("status %q error %q", got.Status, got.Error)
	}
	want := ToolRun{Step: 1, Name: "noop", Args: "{}", Chars: 4}
	if len(got.ToolRuns) != 1 || got.ToolRuns[0] != want {
		t.Errorf("tool runs = %+v, want [%+v]", got.ToolRuns, want)
	}
}

func TestTheRunListSaysWhyARunFailed(t *testing.T) {
	h, _ := scheduled(t, []step{{err: errors.New("provider down")}}, nil)
	list, err := h.ListScheduleRuns("s", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["error"] != "provider down" {
		t.Errorf("list = %+v", list)
	}
}

func TestAnUnknownScheduleRunIsNotFound(t *testing.T) {
	h, _ := newTestHub(t)
	if _, err := h.GetScheduleRun("nope"); !bkn.NotFound(err) {
		t.Errorf("err = %v, want not found", err)
	}
}

// Calls left unrun at the cap mean the work was not finished, whatever text
// came with them. A schedule's status is all that says so.
func TestARunStoppedAtTheStepLimitFails(t *testing.T) {
	for name, said := range map[string]string{"with no answer": "", "mid sentence": "Let me check."} {
		t.Run(name, func(t *testing.T) {
			var steps []step
			for i := 0; i < 8; i++ { // the default cap
				s := asksFor(1, fmt.Sprint("c", i))
				s.resp.Content = said
				steps = append(steps, s)
			}
			ran := 0
			h, run := scheduled(t, steps, noopRegistry(&ran))
			got, err := h.GetScheduleRun(run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if run.Status != "failed" || got.Status != "failed" {
				t.Fatalf("status = %q, stored %q; want failed", run.Status, got.Status)
			}
			if !strings.Contains(got.Error, "step limit") {
				t.Errorf("error = %q, want it to name the step limit", got.Error)
			}
			// What it did is kept, and so is what it cost.
			if got.Answer != said || got.Steps != 8 || got.Tokens != 8 || len(got.ToolRuns) != ran || got.Thread == "" {
				t.Errorf("answer %q steps %d tokens %d calls %d (ran %d) thread %q",
					got.Answer, got.Steps, got.Tokens, len(got.ToolRuns), ran, got.Thread)
			}
		})
	}
}

func TestARunThatAnswersOnItsLastStepSucceeds(t *testing.T) {
	var steps []step
	for i := 0; i < 7; i++ {
		steps = append(steps, asksFor(1, fmt.Sprint("c", i)))
	}
	ran := 0
	_, run := scheduled(t, append(steps, answer("done", 1)), noopRegistry(&ran))
	if run.Status != "ok" || run.Steps != 8 {
		t.Errorf("status %q after %d steps (%s), want ok after 8", run.Status, run.Steps, run.Error)
	}
}
