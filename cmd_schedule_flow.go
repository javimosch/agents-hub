package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/javimosch/agents-hub/internal/flow"
	"github.com/javimosch/agents-hub/internal/hub"
	"github.com/javimosch/agents-hub/internal/out"
	"github.com/javimosch/agents-hub/internal/provider"
)

// executeFlowSchedule runs a scheduled flow under this machine's unattended
// rules. Like executeSchedule it must not exit: the caller holds the lease.
func executeFlowSchedule(h *hub.Hub, cfg Config, fl *flags, a hub.Schedule, trigger string, missed int, lease *hub.Lease) (*hub.ScheduleRun, error) {
	seconds := a.TimeoutSecs
	if seconds <= 0 {
		seconds = 1800
	}
	return h.RunFlowSchedule(context.Background(), hub.FlowScheduleOptions{
		Schedule: a, Trigger: trigger, Missed: missed, Timeout: time.Duration(seconds) * time.Second,
		KeepAlive: func() error { return h.RenewLease(lease) },
		NewEngine: func(f *flow.Flow) (*flow.Engine, error) {
			engine := &flow.Engine{Flow: f, Secrets: cfg.Secrets, MaxSteps: a.MaxSteps,
				Limits: cfg.flowLimits(true), Script: h.Scripter()}
			engine.Limits.Timeout = time.Duration(fl.intVal("step-timeout", 60)) * time.Second
			if usesAsk(f) {
				p, err := provider.New(cfg.Provider, provider.Config{
					BaseURL: cfg.ProviderURL, APIKey: cfg.ProviderKey, Timeout: cfg.providerTimeout(),
				})
				if err != nil {
					return nil, err
				}
				engine.Ask = h.Asker(p, askDefaults(cfg))
			}
			return engine, nil
		},
	})
}

// outcome is what happened to one schedule this tick or run.
type outcome struct {
	run  *hub.ScheduleRun
	held *hub.Lease // set when somebody else is running it
	err  error      // the store failed
}

// underLease takes a schedule's lease, reads the schedule again, and hands it
// to work. Reading again matters: what was listed before the lease was ours
// may have run, or been held, since.
func underLease(h *hub.Hub, fl *flags, id string, work func(hub.Schedule, *hub.Lease) outcome) outcome {
	lease, err := h.AcquireLease(id, hub.Owner(), time.Duration(fl.intVal("lease-ttl", 1800))*time.Second)
	if err != nil {
		return outcome{err: err}
	}
	if !lease.Held {
		return outcome{held: &lease}
	}
	defer func() {
		if rerr := h.ReleaseLease(id, lease); rerr != nil {
			out.Log("could not release the lease on schedule %s: %v", id, rerr)
		}
	}()
	a, err := h.FindSchedule(id)
	if err != nil {
		return outcome{err: err}
	}
	return work(a, &lease)
}

func execute(h *hub.Hub, cfg Config, fl *flags, a hub.Schedule, trigger string, missed int, lease *hub.Lease) outcome {
	if a.Flow == "" {
		run, err := executeSchedule(h, cfg, fl, a, trigger, missed, lease)
		return outcome{run: run, err: err}
	}
	// A flow schedule without a runner was not made by this version's create.
	if a.Runner == "" {
		return outcome{err: fmt.Errorf("flow schedule %s names no runner", a.Name)}
	}
	run, err := executeFlowSchedule(h, cfg, fl, a, trigger, missed, lease)
	return outcome{run: run, err: err}
}

// scheduleTick runs everything that is due here. This is what a timer calls:
// one entry point, however many schedules, and no daemon holding state.
func scheduleTick(fl *flags) {
	parallel := 4
	if v := fl.str("parallel"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 32 {
			out.Fail(out.InvalidValue, "invalid_value", "--parallel takes a number from 1 to 32")
		}
		parallel = n
	}
	h, cfg := hubFor(fl)
	// Jobs first: a supervisor that died leaves a record saying "running"
	// forever, and a tick is the only thing that comes round regularly enough
	// to notice.
	if reaped, rerr := h.ReapJobs(time.Minute); rerr == nil && reaped > 0 {
		out.Log("marked %d job(s) failed whose supervisor had gone", reaped)
	}

	all, err := h.ListSchedules(0)
	if err != nil {
		fail(err, "list schedules")
	}
	results := []map[string]any{}
	ran, failed, skipped, missed := 0, 0, 0, 0
	note := func(name string, o outcome) {
		switch {
		case o.held != nil:
			skipped++
			results = append(results, map[string]any{"schedule": name, "status": "skipped",
				"held_by": o.held.HeldBy, "lease_expires": o.held.Expires.UTC().Format(time.RFC3339)})
		case o.err != nil:
			failed++
			results = append(results, map[string]any{"schedule": name, "status": "failed", "error": o.err.Error()})
		case o.run != nil:
			ran++
			missed += o.run.Missed
			if o.run.Status != "ok" {
				failed++
			}
			results = append(results, map[string]any{"schedule": name, "status": o.run.Status,
				"run": o.run.ID, "missed_slots": o.run.Missed, "steps": o.run.Steps, "tokens": o.run.Tokens, "error": o.run.Error})
		}
	}

	// Runs that never reported come first, whether or not anything is due:
	// waiting for the next slot could mean a day of silence.
	for _, a := range all {
		if a.OpenRun == "" || a.Runner == "" || !a.RunsOn(cfg.Runner) {
			continue
		}
		o := underLease(h, fl, a.ID, func(now hub.Schedule, _ *hub.Lease) outcome {
			run, err := h.SettleInterrupted(now)
			return outcome{run: run, err: err}
		})
		// A held lease means it is still running, which is not news.
		if o.held == nil {
			note(a.Name, o)
		}
	}

	elsewhere := map[string]bool{}
	names := map[string]string{}
	var mu sync.Mutex // guards what the runs report into
	list := func() ([]string, error) {
		due, err := h.DueSchedules(time.Now().UTC())
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		ids := []string{}
		for _, a := range due {
			if !a.RunsOn(cfg.Runner) {
				elsewhere[a.ID] = true
				continue
			}
			ids, names[a.ID] = append(ids, a.ID), a.Name
		}
		return ids, nil
	}
	pool := tickPool{parallel: parallel, poll: 5 * time.Second, window: 30 * time.Minute}
	err = pool.drain(list, func(id string) bool {
		o := underLease(h, fl, id, func(now hub.Schedule, lease *hub.Lease) outcome {
			at := time.Now().UTC()
			if !isDue(now, at) || now.OpenRun != "" {
				return outcome{}
			}
			return execute(h, cfg, fl, now, "schedule", now.MissedSlots(at), lease)
		})
		mu.Lock()
		defer mu.Unlock()
		note(names[id], o)
		return o.run != nil
	})
	if err != nil {
		fail(err, "list due schedules")
	}

	// Held ones stay visible for as long as they are held: a failed unit that
	// turns green a minute later is one nobody sees.
	after, err := h.ListSchedules(0)
	if err != nil {
		fail(err, "list schedules")
	}
	blocked := []string{}
	for _, a := range after {
		if a.Enabled && a.Blocked != "" && a.RunsOn(cfg.Runner) {
			blocked = append(blocked, a.Name)
		}
	}
	fields := map[string]any{"ran": ran, "failed": failed, "skipped": skipped,
		"elsewhere": len(elsewhere), "missed": missed, "blocked": blocked, "runs": results}
	b, _ := json.Marshal(fields)
	switch {
	case failed > 0:
		// A timer that always exits 0 is a timer nobody looks at.
		out.Fail(out.ExternalError, "schedule_run_failed",
			pluralSchedules(failed)+" failed", string(b))
	case len(blocked) > 0:
		out.Fail(out.ExternalError, "schedule_blocked",
			pluralSchedules(len(blocked))+" held until somebody looks: "+fmt.Sprint(blocked),
			"ahub schedule show "+blocked[0], "ahub schedule enable "+blocked[0], string(b))
	}
	out.Data(fields)
}

func isDue(a hub.Schedule, at time.Time) bool {
	t, err := time.Parse(time.RFC3339, a.NextRunAt)
	return a.Enabled && a.Blocked == "" && err == nil && !t.After(at)
}

func refuseWrongRunner(a hub.Schedule, cfg Config) {
	if !a.RunsOn(cfg.Runner) {
		out.Fail(out.Conflict, "wrong_runner", fmt.Sprintf(
			"schedule %s runs only on the machine named %q; this one is named %q", a.Name, a.Runner, cfg.Runner),
			"run it there, or name this machine with `ahub config set --runner <name>`")
	}
}

func scheduleRunOne(fl *flags) {
	h, cfg := hubFor(fl)
	a := resolveSchedule(h, scheduleRef(fl))
	refuseWrongRunner(a, cfg)
	// A manual run takes the same lease, so `schedule run` while a timer is
	// mid-run waits its turn rather than doubling up.
	var blocked string
	o := underLease(h, fl, a.ID, func(now hub.Schedule, lease *hub.Lease) outcome {
		if now.OpenRun != "" && now.Flow != "" {
			if _, err := h.SettleInterrupted(now); err != nil {
				return outcome{err: err}
			}
			var err error
			if now, err = h.FindSchedule(now.ID); err != nil {
				return outcome{err: err}
			}
		}
		if blocked = now.Blocked; blocked != "" {
			return outcome{}
		}
		return execute(h, cfg, fl, now, "manual", 0, lease)
	})
	// Nothing above exits, so the lease is back before anything below does.
	switch {
	case o.held != nil:
		out.Fail(out.Conflict, "already_running",
			"schedule "+a.Name+" is already running, held by "+o.held.HeldBy,
			"wait for it, or `ahub schedule show "+a.Name+"` to see it")
	case o.err != nil:
		fail(o.err, "run schedule")
	case blocked != "":
		out.Fail(out.Conflict, "schedule_blocked", "schedule "+a.Name+" is held: "+blocked,
			"look at what happened, then `ahub schedule enable "+a.Name+"`")
	}
	run := o.run
	fields := map[string]any{
		"run": run.ID, "schedule": run.Schedule, "status": run.Status,
		"steps": run.Steps, "tokens": run.Tokens, "thread": run.Thread,
		"answer": run.Answer, "tool_runs": run.ToolRuns, "flow_run": run.FlowRun,
		"scratchpad_written": run.Wrote, "duration_ms": run.Duration,
	}
	if run.Status != "ok" {
		b, _ := json.Marshal(fields)
		out.Fail(out.ExternalError, "schedule_run_failed", run.Error, string(b))
	}
	out.Data(fields)
}
