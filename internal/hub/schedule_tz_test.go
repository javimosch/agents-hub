package hub

import (
	"testing"
	"time"
)

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestADailyTimeIsReadInItsZone(t *testing.T) {
	cases := []struct{ name, tz, at, from, want string }{
		{"no zone is UTC", "", "12:00", "2026-11-28T00:00:00Z", "2026-11-28T12:00:00Z"},
		{"winter", "Europe/Paris", "12:00", "2026-11-28T00:00:00Z", "2026-11-28T11:00:00Z"},
		{"summer", "Europe/Paris", "12:00", "2026-07-01T00:00:00Z", "2026-07-01T10:00:00Z"},
		{"the day clocks go back is 25h long", "Europe/Paris", "12:00", "2026-10-24T10:00:00Z", "2026-10-25T11:00:00Z"},
		{"the day clocks go forward is 23h long", "Europe/Paris", "12:00", "2026-03-28T11:00:00Z", "2026-03-29T10:00:00Z"},
		{"the zone's date, not UTC's", "Pacific/Auckland", "09:00", "2026-11-28T19:00:00Z", "2026-11-28T20:00:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Schedule{At: c.at, TZ: c.tz}.NextRun(at(t, c.from))
			if err != nil {
				t.Fatal(err)
			}
			if !got.Equal(at(t, c.want)) {
				t.Errorf("next = %s, want %s", got.UTC().Format(time.RFC3339), c.want)
			}
		})
	}
}

// 02:30 does not exist on one night a year and happens twice on another. A
// daily schedule still runs exactly once on each.
func TestAClockChangeNeitherSkipsNorRepeatsADailyRun(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{"2026-03-26T12:00:00Z", "2026-10-22T12:00:00Z"} {
		due, days := at(t, from), []string{}
		for range 6 {
			next, err := Schedule{At: "02:30", TZ: "Europe/Paris"}.NextRun(due)
			if err != nil {
				t.Fatal(err)
			}
			// A tick comes a little after the time it was due.
			due = next.Add(20 * time.Second)
			days = append(days, next.In(paris).Format("01-02"))
		}
		for i := 1; i < len(days); i++ {
			prev, _ := time.Parse("01-02", days[i-1])
			if want := prev.AddDate(0, 0, 1).Format("01-02"); days[i] != want {
				t.Errorf("from %s ran on %v: want one run on each day", from, days)
				break
			}
		}
	}
}

func TestAnUnknownZoneIsAnError(t *testing.T) {
	if _, err := (Schedule{At: "12:00", TZ: "Europe/Nowhere"}).NextRun(time.Now()); err == nil {
		t.Error("an unknown zone was accepted")
	}
}
