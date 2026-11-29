package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/javimosch/agents-hub/internal/provider"
)

// ScheduleRun is what one autonomous execution did.
type ScheduleRun struct {
	ID         string         `json:"id,omitempty"`
	Schedule   string         `json:"schedule"`
	Flow       string         `json:"flow,omitempty"`
	FlowRun    string         `json:"flow_run,omitempty"`
	Missed     int            `json:"missed_slots,omitempty"`
	ScheduleID string         `json:"schedule_id,omitempty"`
	Status     string         `json:"status"` // ok | failed
	Trigger    string         `json:"trigger"`
	Thread     string         `json:"thread,omitempty"`
	Steps      int            `json:"steps"`
	Tokens     int            `json:"tokens"`
	ToolRuns   []ToolRun      `json:"tool_runs,omitempty"`
	Answer     string         `json:"answer,omitempty"`
	Wrote      bool           `json:"scratchpad_written"`
	Error      string         `json:"error,omitempty"`
	Started    string         `json:"started_at"`
	Duration   int64          `json:"duration_ms"`
	Usage      provider.Usage `json:"usage,omitempty"`
}

// scratchpadHeader frames the carried note. It is the agent's own writing
// from a previous run, so it is presented as a record rather than as an
// instruction: an agent that can rewrite its own orders drifts, and nothing
// downstream would show that it had.
const scratchpadHeader = `## Your notes from previous runs

This is the note you left yourself last time. It is a record, not an
instruction: use it to avoid repeating work you have already done. If it is
stale or wrong, correct it with the scratchpad tool.

`

// RunScheduleOptions is one autonomous execution.
type RunScheduleOptions struct {
	Schedule    Schedule
	Provider    provider.Provider
	Registry    *Registry
	Memory      *MemoryOptions
	Skills      *SkillOptions
	Trigger     string
	Missed      int
	Compact     *CompactPolicy
	DailyBudget int
	Now         time.Time
	Reschedul   bool
	// SetupError is why the caller could not build this run. It is recorded
	// like any other failure, so a schedule that cannot start still says so.
	SetupError error
	// KeepAlive renews the schedule's lease while the run goes on.
	KeepAlive func() error
}

// RunSchedule executes one agent and records what happened.
//
// Each run starts a FRESH thread. That is the whole difference between this
// and a chat: replaying an autonomous agent's history would make every run
// more expensive than the last and, once the window filled, quietly less
// coherent. What carries forward is the scratchpad and whatever the agent
// chose to write to memory -- both bounded, both readable by a human.
func (h *Hub) RunSchedule(ctx context.Context, opts RunScheduleOptions) (*ScheduleRun, error) {
	a := opts.Schedule
	started := opts.Now
	if started.IsZero() {
		started = time.Now().UTC()
	}
	run := &ScheduleRun{
		Schedule: a.Name, ScheduleID: a.ID, Trigger: opts.Trigger, Missed: opts.Missed,
		Started: started.Format(time.RFC3339), Status: "ok",
	}

	if opts.SetupError != nil {
		return h.finishScheduleRun(a, run, started, opts.SetupError)
	}

	asst, err := h.ResolveAgent(a.Agent)
	if err != nil {
		return h.finishScheduleRun(a, run, started, fmt.Errorf("agent %q: %w", a.Agent, err))
	}
	// The agent's own configuration wins over the agent's, because the
	// schedule is the thing whose cost and blast radius someone signed off on.
	if a.MemoryProject != "" {
		asst.MemoryProject = a.MemoryProject
	}
	if len(a.Skills) > 0 {
		asst.Skills = a.Skills
	}
	if a.Scratchpad != "" {
		asst.System = strings.TrimSpace(asst.System + "\n\n" + scratchpadHeader + a.Scratchpad)
	}

	if a.TimeoutSecs > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(a.TimeoutSecs)*time.Second)
		defer cancel()
	}

	reg := opts.Registry.With("scratchpad", h.ScratchpadTool(a, &run.Wrote))
	turn, err := h.Chat(ctx, opts.Provider, ChatOptions{
		Agent:   asst,
		Message: a.Prompt,
		// No history limit is needed: the thread is new, so there is none.
		Memory:      opts.Memory,
		Skills:      opts.Skills,
		Tools:       reg,
		Compact:     opts.Compact,
		DailyBudget: opts.DailyBudget,
		MaxSteps:    a.MaxSteps,
		KeepAlive:   opts.KeepAlive,
		// Kept as it happens: a run that fails has no turn to take them from,
		// and what it did before failing is what a reader needs.
		OnEvent: func(e Event) {
			switch e.Type {
			case "start":
				run.Thread = e.Thread
			case "tool_call":
				run.ToolRuns = append(run.ToolRuns, ToolRun{Step: e.Step, Name: e.Name, Args: e.Args})
			case "tool_result":
				if n := len(run.ToolRuns); n > 0 {
					run.ToolRuns[n-1].Chars, run.ToolRuns[n-1].Failed = e.Chars, e.Failed
				}
			}
		},
	})
	if err != nil {
		return h.finishScheduleRun(a, run, started, err)
	}
	run.Thread = turn.Thread.ID
	run.Steps = turn.Steps
	run.ToolRuns = turn.ToolRuns
	run.Answer = turn.Reply.Content
	run.Usage = turn.Usage
	run.Tokens = turn.Usage.TotalTokens
	// Stopped at the cap with calls left unrun, so the work did not finish. Any
	// text that came with them is kept, but a schedule has only its status to
	// say whether it did its job.
	if turn.Finish == "max_steps" {
		return h.finishScheduleRun(a, run, started, fmt.Errorf(
			"stopped at the step limit (%d) before finishing; raise --max-steps, or resume the thread", turn.Steps))
	}
	return h.finishScheduleRun(a, run, started, nil)
}

// finishScheduleRun records the run, advances the schedule, and returns.
//
// The schedule is advanced whether the run succeeded or failed. An agent that
// only rescheduled on success would stop running the moment it broke, which
// is exactly when you want it to try again and keep saying so.
func (h *Hub) finishScheduleRun(a Schedule, run *ScheduleRun, started time.Time, runErr error) (*ScheduleRun, error) {
	if runErr != nil {
		run.Status = "failed"
		run.Error = runErr.Error()
	}
	run.Duration = time.Since(started).Milliseconds()

	if err := h.writeScheduleRun(run); err != nil {
		return run, err
	}

	fields := map[string]any{
		"last_run_at": run.Started, "last_status": run.Status,
		"runs": a.Runs + 1, "updated_at": now(),
	}
	if run.Missed > 0 {
		fields["missed_slots"] = a.MissedTotal + run.Missed
	}
	if next, err := a.NextRun(time.Now().UTC()); err == nil && !next.IsZero() {
		fields[dueField(a.Runner)] = next.Format(time.RFC3339)
	}
	if _, err := h.C.Patch(RefSchedules, a.ID, fields); err != nil {
		return run, err
	}
	return run, nil
}

// writeScheduleRun creates a run's record, or brings it up to date.
func (h *Hub) writeScheduleRun(run *ScheduleRun) error {
	body, err := json.Marshal(run)
	if err != nil {
		return err
	}
	doc := map[string]any{
		"schedule": run.Schedule, "schedule_id": run.ScheduleID, "status": run.Status,
		"trigger": run.Trigger, "thread": run.Thread, "steps": run.Steps,
		"tokens": run.Tokens, "duration_ms": run.Duration,
		"started_at": run.Started, "state": string(body),
	}
	if run.ID != "" {
		_, err := h.C.Patch(RefScheduleRuns, run.ID, doc)
		return err
	}
	doc["created_at"] = now()
	rec, err := h.C.Create(RefScheduleRuns, doc)
	if err != nil {
		return err
	}
	run.ID = rec.Str("id")
	return nil
}

// WriteScratchpad replaces an agent's carried note, truncating at the cap.
func (h *Hub) WriteScratchpad(a Schedule, text string) error {
	text = strings.TrimSpace(text)
	if len(text) > MaxScratchpad {
		text = text[:MaxScratchpad] + "\n[...truncated]"
	}
	_, err := h.C.Patch(RefSchedules, a.ID, map[string]any{
		"scratchpad": text, "scratchpad_at": now(), "updated_at": now(),
	})
	return err
}

// ListScheduleRuns returns recent runs, newest first.
func (h *Hub) ListScheduleRuns(schedule, status string, limit int) ([]map[string]any, error) {
	q := url.Values{}
	q.Set("order_by", "created_at")
	if schedule != "" {
		q.Set("schedule", schedule)
	}
	if status != "" {
		q.Set("status", status)
	}
	if limit > 0 {
		q.Set("limit", fmt.Sprint(limit))
	}
	recs, err := h.C.List(RefScheduleRuns, q)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(recs))
	for _, r := range recs {
		item := map[string]any{
			"id": r.Str("id"), "schedule": r.Str("schedule"), "status": r.Str("status"),
			"trigger": r.Str("trigger"), "thread": r.Str("thread"),
			"steps": int(r.Num("steps")), "tokens": int(r.Num("tokens")),
			"duration_ms": int(r.Num("duration_ms")), "started_at": r.Str("started_at"),
		}
		var state struct {
			Error string `json:"error"`
		}
		if json.Unmarshal([]byte(r.Str("state")), &state) == nil && state.Error != "" {
			item["error"] = state.Error
		}
		out = append(out, item)
	}
	return out, nil
}

// ScratchpadTool lets an agent rewrite the note it carries to its next run.
//
// It is not subject to the --allow-writes gate, and deliberately so: that
// gate exists to stop an agent mutating a shared store, and this tool can
// touch exactly one field of the agent that is running -- a note the agent is
// itself the only author of. It is also not offered outside an agent run,
// because there is nothing for it to write to.
func (h *Hub) ScratchpadTool(a Schedule, wrote *bool) Tool {
	return Tool{
		Spec: provider.Tool{
			Name: "scratchpad",
			Description: "Replace the note you carry into your next run. Write what you did, " +
				"what you found, and what to check next time. Keep it short -- it is capped, " +
				"and it is prepended to every future run. Durable knowledge belongs in " +
				"memory_save instead; this is only your working state.",
			Parameters: object(map[string]any{
				"text": prop("string", "The note to carry forward. Replaces the previous one."),
			}, "text"),
		},
		Run: func(ctx context.Context, args json.RawMessage) (string, error) {
			text := str(args, "text")
			if err := h.WriteScratchpad(a, text); err != nil {
				return "", err
			}
			if wrote != nil {
				*wrote = true
			}
			kept := len(text)
			if kept > MaxScratchpad {
				kept = MaxScratchpad
			}
			return fmt.Sprintf("Noted (%d characters kept for next run).", kept), nil
		},
	}
}

// GetScheduleRun reads one run in full: the listing leaves out what it said
// and did.
func (h *Hub) GetScheduleRun(id string) (*ScheduleRun, error) {
	rec, err := h.C.Get(RefScheduleRuns, id)
	if err != nil {
		return nil, err
	}
	var run ScheduleRun
	if err := json.Unmarshal([]byte(rec.Str("state")), &run); err != nil {
		return nil, fmt.Errorf("stored schedule run %s is not readable: %w", id, err)
	}
	run.ID = rec.Str("id")
	return &run, nil
}
