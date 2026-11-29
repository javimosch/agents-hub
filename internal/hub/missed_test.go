package hub

import (
	"context"
	"testing"
	"time"

	"github.com/javimosch/agents-hub/internal/flow"
)

// A slot is missed when a LATER one also passed before the run: one late run
// stands for the first, and for none of the others.
func TestMissedSlotsAreTheLaterOnesThatAlsoPassed(t *testing.T) {
	cases := []struct {
		name     string
		s        Schedule
		due, now string
		want     int
	}{
		{"on time", Schedule{EverySecs: 60}, "2026-11-28T12:00:00Z", "2026-11-28T12:00:01Z", 0},
		{"late within the slot", Schedule{EverySecs: 60}, "2026-11-28T12:00:00Z", "2026-11-28T12:00:59Z", 0},
		{"one more passed", Schedule{EverySecs: 60}, "2026-11-28T12:00:00Z", "2026-11-28T12:01:00Z", 1},
		{"an hour of minutes", Schedule{EverySecs: 60}, "2026-11-28T12:00:00Z", "2026-11-28T13:00:00Z", 60},
		{"a week of minutes", Schedule{EverySecs: 60}, "2026-11-21T12:00:00Z", "2026-11-28T12:00:00Z", 10080},
		{"daily, same day", Schedule{At: "12:00"}, "2026-11-28T12:00:00Z", "2026-11-28T23:00:00Z", 0},
		{"daily, three days off", Schedule{At: "12:00"}, "2026-11-25T12:00:00Z", "2026-11-28T12:30:00Z", 3},
		{"daily across a clock change", Schedule{At: "12:00", TZ: "Europe/Paris"}, "2026-10-23T10:00:00Z", "2026-10-26T11:00:00Z", 3},
		{"no cadence", Schedule{}, "2026-11-28T12:00:00Z", "2026-11-29T12:00:00Z", 0},
		{"early", Schedule{EverySecs: 60}, "2026-11-28T12:00:00Z", "2026-11-28T11:00:00Z", 0},
	}
	for _, c := range cases {
		c.s.NextRunAt = c.due
		if got := c.s.MissedSlots(at(t, c.now)); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestARunAndItsScheduleSayWhatWasMissed(t *testing.T) {
	h, _ := newTestHub(t)
	sayFlow(t, h, sayHello)
	a := flowSchedule(t, h, Schedule{EverySecs: 60, Inputs: map[string]string{"team": "ops"}})

	for _, missed := range []int{60, 2} {
		run, err := h.RunFlowSchedule(context.Background(), FlowScheduleOptions{
			Schedule: reread(t, h, a), Trigger: "schedule", Missed: missed, Timeout: time.Minute,
			NewEngine: func(f *flow.Flow) (*flow.Engine, error) { return &flow.Engine{Flow: f}, nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		stored, err := h.GetScheduleRun(run.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.Missed != missed {
			t.Errorf("run says %d missed, want %d", stored.Missed, missed)
		}
	}

	if got := reread(t, h, a).MissedTotal; got != 62 {
		t.Errorf("schedule says %d missed in all, want 62", got)
	}
}
