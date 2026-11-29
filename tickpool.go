package main

import "time"

// tickPool runs due schedules side by side, so that a slow one does not hold
// back the rest. While anything is running it also takes what falls due: a
// timer cannot start a second tick until this one ends.
type tickPool struct {
	parallel int
	// poll is how often it looks for more while busy. window is how long it
	// goes on looking: past it, a tick finishes what it has, and reports.
	poll, window time.Duration
}

// drain runs everything list returns, at most parallel at a time. run reports
// whether the schedule actually ran: one that did not (held elsewhere, or the
// store failed) is not tried again in this tick, which would spin on it.
func (p tickPool) drain(list func() ([]string, error), run func(string) bool) error {
	pending, err := list()
	if err != nil {
		return err
	}
	type result struct {
		id  string
		ran bool
	}
	started := time.Now()
	done := make(chan result)
	running, queued, retired := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, id := range pending {
		queued[id] = true
	}
	var listErr error
	every := time.NewTicker(p.poll)
	defer every.Stop()
	for {
		for len(pending) > 0 && len(running) < max(p.parallel, 1) {
			id := pending[0]
			pending = pending[1:]
			delete(queued, id)
			running[id] = true
			go func() { done <- result{id, run(id)} }()
		}
		if len(running) == 0 {
			return listErr
		}
		select {
		case r := <-done:
			delete(running, r.id)
			retired[r.id] = !r.ran
		case <-every.C:
		}
		if time.Since(started) >= p.window {
			continue
		}
		more, err := list()
		if err != nil {
			listErr = err // what is running still has to finish
			continue
		}
		for _, id := range more {
			if !running[id] && !queued[id] && !retired[id] {
				pending, queued[id] = append(pending, id), true
			}
		}
	}
}
