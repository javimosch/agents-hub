package hub

import (
	"context"
	"errors"
	"fmt"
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
