package hub

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/javimosch/agents-hub/internal/flow"
)

func sayFlow(t *testing.T, h *Hub, steps map[string]flow.Step) *flow.Flow {
	t.Helper()
	f, err := h.SaveFlow(&flow.Flow{Name: "report", Start: "a", Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

var sayHello = map[string]flow.Step{"a": {Type: flow.TypeMessage, Text: "hello {{team}}"}}

func flowSchedule(t *testing.T, h *Hub, a Schedule) Schedule {
	t.Helper()
	a.Name, a.Flow, a.Runner = "daily", "report", "box"
	got, err := h.CreateSchedule(a)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func reread(t *testing.T, h *Hub, a Schedule) Schedule {
	t.Helper()
	got, err := h.FindSchedule(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func runIt(t *testing.T, h *Hub, a Schedule, e flow.Engine) *ScheduleRun {
	t.Helper()
	run, err := h.RunFlowSchedule(context.Background(), FlowScheduleOptions{
		Schedule: a, Trigger: "schedule", Timeout: time.Minute,
		NewEngine: func(f *flow.Flow) (*flow.Engine, error) { eng := e; eng.Flow = f; return &eng, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestCreatingAFlowScheduleRefusesWhatCannotRunUnattended(t *testing.T) {
	ok := Schedule{Name: "s", Flow: "report", Runner: "box", Inputs: map[string]string{"team": "ops"}, EverySecs: 60}
	cases := map[string]func(*Schedule){
		"no runner":           func(a *Schedule) { a.Runner = "" },
		"an agent as well":    func(a *Schedule) { a.Agent = "helper" },
		"a prompt":            func(a *Schedule) { a.Prompt = "p" },
		"tools":               func(a *Schedule) { a.Tools = []string{"cmd"} },
		"no such flow":        func(a *Schedule) { a.Flow = "nope" },
		"a missing input":     func(a *Schedule) { a.Inputs = nil },
		"a zone without --at": func(a *Schedule) { a.TZ = "Europe/Paris" },
	}
	steps := map[string]flow.Step{
		"a": {Type: flow.TypeCollect, Var: "team", Prompt: "?", Next: "b"},
		"b": {Type: flow.TypeEnd},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			h, store := newTestHub(t)
			sayFlow(t, h, steps)
			a := ok
			spoil(&a)

			if _, err := h.CreateSchedule(a); err == nil {
				t.Error("it was created")
			}
			if n := len(store.all(RefSchedules)); n != 0 {
				t.Errorf("%d schedules stored", n)
			}
		})
	}
}

// An ahub from before runners reads next_run_at and would take the slot.
func TestATargetedScheduleKeepsItsDueTimeWhereOldVersionsDoNotLook(t *testing.T) {
	h, store := newTestHub(t)
	sayFlow(t, h, sayHello)

	a := flowSchedule(t, h, Schedule{EverySecs: 60, Inputs: map[string]string{"team": "ops"}})
	runIt(t, h, a, flow.Engine{})

	doc := store.all(RefSchedules)[0]
	if doc.Str("next_run_at") != "" {
		t.Errorf("next_run_at = %q, want none", doc.Str("next_run_at"))
	}
	if got := reread(t, h, a); got.NextRunAt == "" || got.Inputs["team"] != "ops" || got.FlowID == "" {
		t.Errorf("read back: next=%q inputs=%v flow_id=%q", got.NextRunAt, got.Inputs, got.FlowID)
	}
}

func TestAScheduledFlowRunsAndIsRecorded(t *testing.T) {
	h, _ := newTestHub(t)
	sayFlow(t, h, sayHello)
	a := flowSchedule(t, h, Schedule{EverySecs: 60, Inputs: map[string]string{"team": "ops"}})

	run := runIt(t, h, a, flow.Engine{})

	stored, err := h.GetScheduleRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	fr, err := h.GetRun(stored.FlowRun)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != "ok" || stored.Answer != "hello ops" || fr.Status != flow.StatusCompleted {
		t.Errorf("status=%s answer=%q flow=%s", stored.Status, stored.Answer, fr.Status)
	}
	if got := reread(t, h, a); got.OpenRun != "" || got.Blocked != "" || got.Runs != 1 || got.LastStatus != "ok" {
		t.Errorf("schedule after: %+v", got)
	}
}

// What must already be true when the first step happens, so that a crash
// during it leaves a record and cannot run the slot again.
func TestTheSlotIsTakenAndProgressSavedBeforeAStepRuns(t *testing.T) {
	h, _ := newTestHub(t)
	sayFlow(t, h, map[string]flow.Step{
		"a": {Type: flow.TypeMessage, Text: "first", Next: "b"},
		"b": {Type: flow.TypeScript, Script: "act"}})
	a := flowSchedule(t, h, Schedule{EverySecs: 3600})
	if _, err := h.UpdateSchedule(a.ID, map[string]any{"due_at": "2020-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	var during Schedule
	var saved *flow.Run
	var record *ScheduleRun

	runIt(t, h, reread(t, h, a), flow.Engine{
		Script: func(context.Context, string, any) (string, bool, error) {
			during = reread(t, h, a)
			record, _ = h.GetScheduleRun(during.OpenRun)
			if record != nil {
				saved, _ = h.GetRun(record.FlowRun)
			}
			return "done", true, nil
		}})

	if record == nil || record.Status != "running" {
		t.Fatalf("run record while acting = %+v, want running", record)
	}
	if saved == nil || saved.Cursor != "b" || len(saved.Messages) != 1 {
		t.Errorf("flow run while acting = %+v, want saved with step a done and its cursor on b", saved)
	}
	if during.NextRunAt <= "2020-01-02" {
		t.Errorf("due = %q while acting, want the slot already taken", during.NextRunAt)
	}
}

func TestAPauseOrAnInterruptionHoldsTheSchedule(t *testing.T) {
	t.Run("pause", func(t *testing.T) {
		h, _ := newTestHub(t)
		sayFlow(t, h, sayHello)
		a := flowSchedule(t, h, Schedule{EverySecs: 60, Inputs: map[string]string{"team": "ops"}})
		// A later step sets "more", so it passes the check, and then the run
		// asks for it before getting there.
		sayFlow(t, h, map[string]flow.Step{
			"a": {Type: flow.TypeCollect, Var: "more", Prompt: "?", Next: "b"},
			"b": {Type: flow.TypeSet, Var: "more", Value: "x"}})

		run := runIt(t, h, a, flow.Engine{})

		got := reread(t, h, a)
		if run.Status != RunNeedsInput || got.Blocked == "" {
			t.Errorf("status=%s blocked=%q, want needs_input and held", run.Status, got.Blocked)
		}
	})
	t.Run("interruption", func(t *testing.T) {
		h, _ := newTestHub(t)
		sayFlow(t, h, map[string]flow.Step{"a": {Type: flow.TypeScript, Script: "act"}})
		a := flowSchedule(t, h, Schedule{EverySecs: 60})
		died := errors.New("the process dies here")
		func() {
			defer func() { _ = recover() }()
			runIt(t, h, a, flow.Engine{Script: func(context.Context, string, any) (string, bool, error) {
				panic(died)
			}})
		}()
		left := reread(t, h, a)

		run, err := h.SettleInterrupted(left)
		if err != nil {
			t.Fatal(err)
		}

		if run == nil || run.Status != "interrupted" || !strings.Contains(run.Error, "step a") {
			t.Fatalf("run = %+v, want interrupted at step a", run)
		}
		fr, err := h.GetRun(run.FlowRun)
		if err != nil {
			t.Fatal(err)
		}
		if fr.Status != flow.StatusFailed {
			t.Errorf("flow run = %s: left running it could be resumed, and act twice", fr.Status)
		}
		got := reread(t, h, a)
		if got.OpenRun != "" || got.Blocked == "" || got.LastStatus != "interrupted" {
			t.Errorf("schedule after: open=%q blocked=%q last=%q", got.OpenRun, got.Blocked, got.LastStatus)
		}
		if again, _ := h.SettleInterrupted(got); again != nil {
			t.Error("the same interruption was reported twice")
		}
	})
}

func TestAHeldScheduleIsNeverDue(t *testing.T) {
	h, _ := newTestHub(t)
	sayFlow(t, h, sayHello)
	a := flowSchedule(t, h, Schedule{EverySecs: 60, Inputs: map[string]string{"team": "ops"}})
	if _, err := h.UpdateSchedule(a.ID, map[string]any{"due_at": "2020-01-01T00:00:00Z", "blocked": "why"}); err != nil {
		t.Fatal(err)
	}

	due, err := h.DueSchedules(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Errorf("due = %d, want none", len(due))
	}
}

func TestAFlowThatCannotRunUnattendedAnyMoreDoesNotStart(t *testing.T) {
	h, store := newTestHub(t)
	sayFlow(t, h, sayHello)
	a := flowSchedule(t, h, Schedule{EverySecs: 60, Inputs: map[string]string{"team": "ops"}})
	sayFlow(t, h, map[string]flow.Step{"a": {Type: flow.TypeCollect, Var: "team", Prompt: "?", Secret: true}})

	run := runIt(t, h, a, flow.Engine{})

	if run.Status != "failed" || len(store.all(RefFlowRuns)) != 0 {
		t.Errorf("status=%s flow runs=%d, want failed with none started", run.Status, len(store.all(RefFlowRuns)))
	}
}
