package hub

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/javimosch/agents-hub/internal/bkn"
	"github.com/javimosch/agents-hub/internal/flow"
)

// A flow acts on the world, so a scheduled one runs AT MOST once per slot.
// Before its first step the slot is taken and a "running" record is left; the
// flow run is saved before every step. A run that never reports is therefore
// visible, is not run again, and holds its schedule until somebody looks.

// Schedule run statuses beyond ok and failed.
const (
	RunRunning     = "running"
	RunNeedsInput  = "needs_input"
	RunInterrupted = "interrupted"
)

// checkFlowSchedule refuses what could never run unattended, and resolves the
// flow's id.
func (h *Hub) checkFlowSchedule(a *Schedule) error {
	switch {
	case a.Agent != "" || a.Prompt != "":
		return fmt.Errorf("a schedule runs a flow, or an agent with a prompt, not both")
	case len(a.Tools) > 0 || len(a.Skills) > 0 || a.MemoryProject != "":
		return fmt.Errorf("--tools, --skills and --memory-project are for agent schedules")
	case strings.TrimSpace(a.Runner) == "":
		return fmt.Errorf("a flow schedule needs --runner: the one machine that may run it")
	}
	f, err := h.FindFlow(a.Flow)
	if err != nil {
		return err // unwrapped: not found and unreachable keep their exit codes
	}
	if err := flow.Schedulable(f, a.Inputs); err != nil {
		return fmt.Errorf("flow %s cannot be scheduled: %w", f.Name, err)
	}
	a.Flow, a.FlowID = f.Name, f.ID
	return nil
}

// FlowScheduleOptions is one unattended run of a scheduled flow.
type FlowScheduleOptions struct {
	Schedule Schedule
	Trigger  string
	// Missed is how many later slots passed before this run started.
	Missed int
	// NewEngine builds the engine under this machine's rules.
	NewEngine func(*flow.Flow) (*flow.Engine, error)
	KeepAlive func() error
	Timeout   time.Duration
}

// RunFlowSchedule runs a schedule's flow once. The caller holds the lease and
// has read the schedule since taking it. An error means the store failed; the
// run is then left open, to be reported as interrupted.
func (h *Hub) RunFlowSchedule(ctx context.Context, opts FlowScheduleOptions) (*ScheduleRun, error) {
	a := opts.Schedule
	started := time.Now().UTC()
	run := &ScheduleRun{Schedule: a.Name, ScheduleID: a.ID, Flow: a.Flow, Trigger: opts.Trigger,
		Missed:  opts.Missed,
		Started: started.Format(time.RFC3339), Status: RunRunning}
	if err := h.writeScheduleRun(run); err != nil {
		return run, err
	}
	claim := map[string]any{"open_run": run.ID, "last_run_at": run.Started,
		"last_status": RunRunning, "updated_at": now()}
	if opts.Missed > 0 {
		claim["missed_slots"] = a.MissedTotal + opts.Missed
	}
	if next, err := a.NextRun(time.Now().UTC()); err == nil && !next.IsZero() {
		claim[dueField(a.Runner)] = next.Format(time.RFC3339)
	}
	if _, err := h.C.Patch(RefSchedules, a.ID, claim); err != nil {
		return run, err
	}

	end := func(status, why, blocked string) (*ScheduleRun, error) {
		run.Status, run.Error = status, why
		run.Duration = time.Since(started).Milliseconds()
		return run, h.closeScheduleRun(a, run, blocked)
	}
	f, err := h.FindFlow(a.FlowID)
	if err == nil {
		err = flow.Schedulable(f, a.Inputs)
	}
	var engine *flow.Engine
	if err == nil {
		engine, err = opts.NewEngine(f)
	}
	if err != nil {
		return end("failed", "flow "+a.Flow+": "+err.Error(), "")
	}

	fr := flow.NewRun(f, a.Inputs)
	if _, err := h.SaveRun(fr); err != nil {
		return run, err
	}
	run.FlowRun = fr.ID
	if err := h.writeScheduleRun(run); err != nil {
		return run, err
	}
	var lost error
	engine.BeforeStep = func(r *flow.Run) error {
		if opts.KeepAlive != nil {
			if lost = opts.KeepAlive(); lost != nil {
				return lost
			}
		}
		_, err := h.SaveRun(r)
		return err
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	engine.Start(ctx, fr)
	if _, err := h.SaveRun(fr); err != nil {
		return run, err
	}
	run.Steps, run.Tokens, run.Thread = fr.Steps, fr.Tokens, fr.Thread
	run.Answer = strings.Join(fr.Messages, "\n")
	status, why, blocked := outcomeOf(fr)
	if lost != nil {
		// Somebody else has the schedule now, and it is theirs to write.
		run.Status, run.Error = status, why
		run.Duration = time.Since(started).Milliseconds()
		return run, h.writeScheduleRun(run)
	}
	return end(status, why, blocked)
}

// outcomeOf reads a stopped flow run as a schedule run.
func outcomeOf(fr *flow.Run) (status, why, blocked string) {
	switch fr.Status {
	case flow.StatusCompleted:
		return "ok", "", ""
	case flow.StatusPaused:
		why = "flow run " + fr.ID + " paused for input nobody was there to give"
		if fr.Needs != nil {
			why += ": " + fr.Needs.Var
		}
		return RunNeedsInput, why, why
	}
	return "failed", fr.Error, ""
}

// SettleInterrupted finishes off a run that never reported, and returns it, or
// nil when there is none. The caller holds the lease, which is what says that
// nothing is still running it.
func (h *Hub) SettleInterrupted(a Schedule) (*ScheduleRun, error) {
	if a.OpenRun == "" {
		return nil, nil
	}
	run, err := h.GetScheduleRun(a.OpenRun)
	if bkn.NotFound(err) {
		_, err = h.C.Patch(RefSchedules, a.ID, map[string]any{"open_run": "", "updated_at": now()})
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	blocked := ""
	switch {
	case run.Status != RunRunning: // recorded, but the schedule was not told
		if run.Status == RunNeedsInput {
			blocked = run.Error
		}
	default:
		where := "before its first step"
		var fr *flow.Run
		if run.FlowRun != "" {
			if fr, err = h.GetRun(run.FlowRun); err != nil {
				return nil, err
			}
		}
		if fr != nil && fr.Status != flow.StatusRunning { // it got to the end
			run.Status, run.Error, blocked = outcomeOf(fr)
			run.Steps, run.Tokens = fr.Steps, fr.Tokens
			break
		}
		if fr != nil {
			where = "at step " + fr.Cursor
		}
		run.Status = RunInterrupted
		run.Error = "the run stopped " + where + " and never reported; that step may or may not " +
			"have happened. It was not run again"
		blocked = run.Error
		if fr != nil {
			// Left "running" it could be resumed, and act a second time.
			fr.Status, fr.Error = flow.StatusFailed, "interrupted: "+run.Error
			if _, err := h.SaveRun(fr); err != nil {
				return nil, err
			}
		}
	}
	return run, h.closeScheduleRun(a, run, blocked)
}

// closeScheduleRun records how a run ended and tells its schedule.
func (h *Hub) closeScheduleRun(a Schedule, run *ScheduleRun, blocked string) error {
	if err := h.writeScheduleRun(run); err != nil {
		return err
	}
	fields := map[string]any{"open_run": "", "last_status": run.Status,
		"runs": a.Runs + 1, "updated_at": now()}
	if blocked != "" {
		fields["blocked"] = blocked
	}
	_, err := h.C.Patch(RefSchedules, a.ID, fields)
	return err
}
