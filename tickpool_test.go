package main

import (
	"slices"
	"sync"
	"testing"
	"time"
)

// board stands in for the store: what is due, and what happened.
type board struct {
	mu            sync.Mutex
	due           []string
	started       []string
	running, peak int
	block         map[string]chan struct{}
	stays         map[string]bool // still due after running
}

func (b *board) list() ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.due), nil
}

func (b *board) run(id string) bool {
	b.mu.Lock()
	b.started = append(b.started, id)
	b.running++
	b.peak = max(b.peak, b.running)
	gate := b.block[id]
	b.mu.Unlock()
	if gate != nil {
		<-gate
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.running--
	if !b.stays[id] {
		b.due = slices.DeleteFunc(b.due, func(x string) bool { return x == id })
		return true
	}
	return false // it did not run: somebody else has it
}

func (b *board) count(id string) (n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.started {
		if s == id {
			n++
		}
	}
	return n
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
	}
}

func drainIn(b *board, parallel int, window time.Duration) chan error {
	done := make(chan error, 1)
	go func() {
		done <- tickPool{parallel: parallel, poll: time.Millisecond, window: window}.drain(b.list, b.run)
	}()
	return done
}

func TestASlowRunDoesNotHoldBackTheRest(t *testing.T) {
	slow := make(chan struct{})
	b := &board{due: []string{"slow", "a", "b", "c", "d", "e"}, block: map[string]chan struct{}{"slow": slow}}

	done := drainIn(b, 3, time.Minute)
	eventually(t, "the others run while the slow one does", func() bool { return b.count("e") == 1 })
	close(slow)

	if err := <-done; err != nil || b.peak > 3 || len(b.started) != 6 {
		t.Errorf("err=%v peak=%d started=%v", err, b.peak, b.started)
	}
}

func TestOneAtATimeKeepsTheOrder(t *testing.T) {
	b := &board{due: []string{"a", "b", "c"}}

	if err := <-drainIn(b, 1, time.Minute); err != nil || b.peak != 1 || !slices.Equal(b.started, []string{"a", "b", "c"}) {
		t.Errorf("err=%v peak=%d started=%v", err, b.peak, b.started)
	}
}

// A timer cannot start a second tick while one runs, so a running tick has to
// take what falls due meanwhile.
func TestWhatFallsDueWhileATickIsBusyIsTaken(t *testing.T) {
	slow := make(chan struct{})
	b := &board{due: []string{"slow"}, block: map[string]chan struct{}{"slow": slow}}

	done := drainIn(b, 2, time.Minute)
	eventually(t, "the slow one starts", func() bool { return b.count("slow") == 1 })
	b.mu.Lock()
	b.due = append(b.due, "late")
	b.mu.Unlock()
	eventually(t, "the late one runs", func() bool { return b.count("late") == 1 })
	// And again, when it falls due again.
	b.mu.Lock()
	b.due = append(b.due, "late")
	b.mu.Unlock()
	eventually(t, "the late one runs again", func() bool { return b.count("late") == 2 })
	close(slow)

	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestWhatCouldNotRunIsNotTriedAgainInTheSameTick(t *testing.T) {
	slow := make(chan struct{})
	b := &board{due: []string{"slow", "held"}, block: map[string]chan struct{}{"slow": slow},
		stays: map[string]bool{"held": true}}

	done := drainIn(b, 2, time.Minute)
	eventually(t, "held is tried", func() bool { return b.count("held") == 1 })
	time.Sleep(30 * time.Millisecond) // many polls
	close(slow)
	<-done

	if n := b.count("held"); n != 1 {
		t.Errorf("tried %d times, want once", n)
	}
}

// Or a tick that always has something running would never report.
func TestAfterItsWindowATickTakesNothingNewButFinishesWhatWasDue(t *testing.T) {
	slow := make(chan struct{})
	b := &board{due: []string{"slow", "a", "b"}, block: map[string]chan struct{}{"slow": slow}}

	done := drainIn(b, 2, time.Nanosecond)
	eventually(t, "what was due at the start runs", func() bool { return b.count("b") == 1 })
	b.mu.Lock()
	b.due = append(b.due, "late")
	b.mu.Unlock()
	time.Sleep(30 * time.Millisecond)
	close(slow)
	<-done

	if n := b.count("late"); n != 0 {
		t.Errorf("the late one ran %d times after the window", n)
	}
}
