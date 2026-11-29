package hub

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/javimosch/agents-hub/internal/bkn"
)

// Schedule collections.
const (
	RefSchedules    = NS + "/schedules"
	RefScheduleRuns = NS + "/schedule_runs"
)

// Schedule is a standing instruction: run this agent, on this schedule, with
// no user in the loop.
//
// The interesting field is Scratchpad. An autonomous agent that replayed its
// whole conversation history would get more expensive every run and, once the
// window filled, quietly less coherent. Instead each run starts a fresh
// thread and carries forward one bounded note that the agent itself writes.
// Knowledge that deserves to outlive the agent goes to memgraph through the
// memory_save tool; the scratchpad is only "where I got to last time".
type Schedule struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// A schedule runs an agent with a prompt, or a flow with inputs.
	Flow   string            `json:"flow,omitempty"`
	FlowID string            `json:"flow_id,omitempty"`
	Inputs map[string]string `json:"inputs,omitempty"`
	// Runner is the one machine that may run it. A flow schedule needs one.
	Runner string `json:"runner,omitempty"`
	// OpenRun is the run record of a flow run that has not finished.
	OpenRun string `json:"open_run,omitempty"`
	// Blocked is why it is held until somebody enables it again.
	Blocked string `json:"blocked,omitempty"`
	// MissedTotal counts, over its life, the slots no run stood for.
	MissedTotal int    `json:"missed_slots,omitempty"`
	Agent       string `json:"agent"`
	Prompt      string `json:"prompt"`

	// Schedule. EverySecs and At are the whole vocabulary: anything more
	// elaborate is a systemd timer calling `ahub schedule run <name>`, which is
	// a scheduler that already exists and that nobody has to debug here.
	EverySecs int    `json:"every_secs,omitempty"`
	At        string `json:"at,omitempty"` // HH:MM, daily
	// TZ is the IANA zone At is read in. Empty means UTC.
	TZ      string `json:"tz,omitempty"`
	Enabled bool   `json:"enabled"`

	Tools         []string `json:"tools,omitempty"`
	Skills        []string `json:"skills,omitempty"`
	MemoryProject string   `json:"memory_project,omitempty"`
	MaxSteps      int      `json:"max_steps,omitempty"`
	TimeoutSecs   int      `json:"timeout_secs,omitempty"`

	Scratchpad   string `json:"scratchpad,omitempty"`
	ScratchpadAt string `json:"scratchpad_at,omitempty"`

	LastRunAt  string `json:"last_run_at,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
	NextRunAt  string `json:"next_run_at,omitempty"`
	Runs       int    `json:"runs"`

	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// MaxScratchpad bounds what one run may carry to the next. The whole point of
// a scratchpad over history is that it cannot grow without limit; a cap that
// is never enforced is a cap that does not exist.
const MaxScratchpad = 4000

func scheduleFrom(r bkn.Record) Schedule {
	a := Schedule{
		ID: r.Str("id"), Name: r.Str("name"), Agent: r.Str("agent"),
		Prompt: r.Str("prompt"), At: r.Str("at"),
		EverySecs:     int(r.Num("every_secs")),
		Enabled:       r["enabled"] != false,
		MemoryProject: r.Str("memory_project"),
		MaxSteps:      int(r.Num("max_steps")),
		TimeoutSecs:   int(r.Num("timeout_secs")),
		Scratchpad:    r.Str("scratchpad"), ScratchpadAt: r.Str("scratchpad_at"),
		LastRunAt: r.Str("last_run_at"), LastStatus: r.Str("last_status"),
		Runs:      int(r.Num("runs")),
		CreatedAt: r.Str("created_at"), UpdatedAt: r.Str("updated_at"),
		Flow: r.Str("flow"), FlowID: r.Str("flow_id"), Runner: r.Str("runner"),
		TZ: r.Str("tz"), MissedTotal: int(r.Num("missed_slots")), OpenRun: r.Str("open_run"), Blocked: r.Str("blocked"),
	}
	a.NextRunAt = r.Str(dueField(a.Runner))
	if raw := r.Str("inputs"); raw != "" {
		_ = json.Unmarshal([]byte(raw), &a.Inputs)
	}
	a.Tools = append(a.Tools, asList(r["tools"])...)
	a.Skills = append(a.Skills, asList(r["skills"])...)
	return a
}

// dueField is where a schedule's next due time is kept. A targeted schedule
// keeps it apart: an ahub from before runners looks only at next_run_at, and
// so cannot take a slot that is not its to run.
func dueField(runner string) string {
	if runner != "" {
		return "due_at"
	}
	return "next_run_at"
}

// NextRun computes when an agent should run after a given moment.
//
// It is computed forward from now rather than from the previous due time, so
// a machine that was off for a week runs once when it comes back instead of
// trying to catch up on every missed slot at once.
func (a Schedule) NextRun(from time.Time) (time.Time, error) {
	switch {
	case a.EverySecs > 0:
		return from.Add(time.Duration(a.EverySecs) * time.Second), nil
	case a.At != "":
		hh, mm, err := parseAt(a.At)
		if err != nil {
			return time.Time{}, err
		}
		loc := from.Location()
		if a.TZ != "" {
			if loc, err = time.LoadLocation(a.TZ); err != nil {
				return time.Time{}, fmt.Errorf("unknown time zone %q: use an IANA name like Europe/Paris", a.TZ)
			}
		}
		// Built from the calendar date each time: a day is not always 24h.
		local := from.In(loc)
		next := time.Date(local.Year(), local.Month(), local.Day(), hh, mm, 0, 0, loc)
		if !next.After(from) {
			next = time.Date(local.Year(), local.Month(), local.Day()+1, hh, mm, 0, 0, loc)
		}
		return next.UTC(), nil
	}
	// No schedule: the agent only ever runs when asked. That is a legitimate
	// configuration -- a webhook or a human is the trigger -- so it is not an
	// error, it simply never becomes due.
	return time.Time{}, nil
}

// ValidateAt lets the CLI reject a malformed time of day as an invalid value
// (85) before the domain reports it as a validation error (82). Both layers
// check: the CLI so the exit code matches every other bad flag value, the
// domain so a caller that bypasses the CLI cannot store an unschedulable
// agent.
func ValidateAt(s string) error {
	if s == "" {
		return nil
	}
	_, _, err := parseAt(s)
	return err
}

func parseAt(s string) (int, int, error) {
	var hh, mm int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d:%d", &hh, &mm); err != nil {
		return 0, 0, fmt.Errorf("--at takes HH:MM, got %q", s)
	}
	if hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, fmt.Errorf("--at %q is not a valid time of day", s)
	}
	return hh, mm, nil
}

// CreateSchedule stores a new schedule and computes its first due time.
func (h *Hub) CreateSchedule(a Schedule) (Schedule, error) {
	if strings.TrimSpace(a.Name) == "" {
		return Schedule{}, fmt.Errorf("name is required")
	}
	if a.TZ != "" && a.At == "" {
		return Schedule{}, fmt.Errorf("--tz says which zone --at is in; give --at too")
	}
	if a.Flow != "" {
		if err := h.checkFlowSchedule(&a); err != nil {
			return Schedule{}, err
		}
	} else if strings.TrimSpace(a.Agent) == "" {
		return Schedule{}, fmt.Errorf("agent is required")
	}
	if a.Flow == "" && strings.TrimSpace(a.Prompt) == "" {
		return Schedule{}, fmt.Errorf("prompt is required: an agent with nothing to do is a schedule that burns tokens")
	}
	if a.EverySecs > 0 && a.At != "" {
		return Schedule{}, fmt.Errorf("give --every or --at, not both")
	}
	next, err := a.NextRun(time.Now().UTC())
	if err != nil {
		return Schedule{}, err
	}
	doc := map[string]any{
		"name": a.Name, "agent": a.Agent, "prompt": a.Prompt,
		"enabled": true, "runs": 0,
		"created_at": now(), "updated_at": now(),
	}
	if a.EverySecs > 0 {
		doc["every_secs"] = a.EverySecs
	}
	if a.At != "" {
		doc["at"] = a.At
	}
	if !next.IsZero() {
		doc[dueField(a.Runner)] = next.Format(time.RFC3339)
	}
	if len(a.Inputs) > 0 {
		b, err := json.Marshal(a.Inputs)
		if err != nil {
			return Schedule{}, err
		}
		doc["inputs"] = string(b)
	}
	for k, v := range map[string]any{
		"flow": a.Flow, "flow_id": a.FlowID, "runner": a.Runner, "tz": a.TZ,
		"tools": a.Tools, "skills": a.Skills,
		"memory_project": a.MemoryProject, "max_steps": a.MaxSteps,
		"timeout_secs": a.TimeoutSecs,
	} {
		switch t := v.(type) {
		case []string:
			if len(t) > 0 {
				doc[k] = t
			}
		case string:
			if t != "" {
				doc[k] = t
			}
		case int:
			if t > 0 {
				doc[k] = t
			}
		}
	}
	rec, err := h.C.Create(RefSchedules, doc)
	if err != nil {
		return Schedule{}, err
	}
	return scheduleFrom(rec), nil
}

// FindSchedule resolves by id then by name.
func (h *Hub) FindSchedule(ref string) (Schedule, error) {
	if ref == "" {
		return Schedule{}, fmt.Errorf("name a schedule")
	}
	if rec, err := h.C.Get(RefSchedules, ref); err == nil {
		return scheduleFrom(rec), nil
	} else if !bkn.NotFound(err) {
		return Schedule{}, err
	}
	q := url.Values{}
	q.Set("name", ref)
	recs, err := h.C.List(RefSchedules, q)
	if err != nil {
		return Schedule{}, err
	}
	if len(recs) == 0 {
		return Schedule{}, &bkn.APIError{Status: 404, Type: "not_found", Message: "no schedule named " + ref}
	}
	return scheduleFrom(recs[0]), nil
}

// ListSchedules returns the caller's agents.
func (h *Hub) ListSchedules(limit int) ([]Schedule, error) {
	q := url.Values{}
	q.Set("order_by", "name")
	q.Set("order", "asc")
	var recs []bkn.Record
	var err error
	if limit > 0 {
		q.Set("limit", fmt.Sprint(limit))
		recs, err = h.C.List(RefSchedules, q)
	} else {
		recs, err = h.listAll(RefSchedules, q)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Schedule, 0, len(recs))
	for _, r := range recs {
		out = append(out, scheduleFrom(r))
	}
	return out, nil
}

// DueSchedules returns the enabled agents whose next run has arrived.
func (h *Hub) DueSchedules(at time.Time) ([]Schedule, error) {
	all, err := h.ListSchedules(0)
	if err != nil {
		return nil, err
	}
	due := []Schedule{}
	for _, a := range all {
		if !a.Enabled || a.Blocked != "" || a.NextRunAt == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, a.NextRunAt)
		if err != nil || t.After(at) {
			continue
		}
		due = append(due, a)
	}
	return due, nil
}

// UpdateSchedule merges fields into an agent.
func (h *Hub) UpdateSchedule(id string, fields map[string]any) (Schedule, error) {
	if len(fields) == 0 {
		return Schedule{}, fmt.Errorf("give at least one field to change")
	}
	fields["updated_at"] = now()
	rec, err := h.C.Patch(RefSchedules, id, fields)
	if err != nil {
		return Schedule{}, err
	}
	return scheduleFrom(rec), nil
}

// DeleteSchedule removes a schedule. Its run history is left alone: what an
// agent did is a fact, and deleting the schedule does not un-run it.
func (h *Hub) DeleteSchedule(id string) error { return h.C.Delete(RefSchedules, id) }
