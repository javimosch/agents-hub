package hub

import (
	"testing"
	"time"
)

func TestWhichMachineMayRunASchedule(t *testing.T) {
	cases := []struct {
		name, runner, here string
		want               bool
	}{
		{"untargeted, unnamed machine", "", "", true},
		{"untargeted, named machine", "", "box", true},
		{"targeted here", "box", "box", true},
		{"targeted elsewhere", "box", "laptop", false},
		{"targeted, unnamed machine", "box", "", false},
	}
	for _, c := range cases {
		if got := (Schedule{Runner: c.runner}).RunsOn(c.here); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEnablingReleasesAHeldScheduleWithoutFiringMissedSlots(t *testing.T) {
	h, store := newTestHub(t)
	sayFlow(t, h, sayHello)
	a := flowSchedule(t, h, Schedule{EverySecs: 3600, Inputs: map[string]string{"team": "ops"}})
	if _, err := h.UpdateSchedule(a.ID, map[string]any{"due_at": "2020-01-01T00:00:00Z", "blocked": "why"}); err != nil {
		t.Fatal(err)
	}

	got, err := h.SetScheduleEnabled(reread(t, h, a), true, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}

	if got.Blocked != "" || got.NextRunAt <= "2020-01-02" || store.all(RefSchedules)[0].Str("next_run_at") != "" {
		t.Errorf("blocked=%q next=%q old field=%q", got.Blocked, got.NextRunAt, store.all(RefSchedules)[0].Str("next_run_at"))
	}
}
