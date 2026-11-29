package hub

import "time"

// MissedSlots counts the slots that no run will stand for, if the schedule
// runs now: those after the one that is due which have also passed. A late
// schedule runs once, not once per slot, and this is what says so.
func (a Schedule) MissedSlots(now time.Time) int {
	due, err := time.Parse(time.RFC3339, a.NextRunAt)
	if err != nil || !now.After(due) {
		return 0
	}
	if a.EverySecs > 0 {
		return int(now.Sub(due) / (time.Duration(a.EverySecs) * time.Second))
	}
	missed := 0
	// A daily time: walked, because days differ in length. Bounded, in case a
	// due time is nonsense.
	for at := due; missed < 100000; missed++ {
		next, err := a.NextRun(at)
		if err != nil || next.IsZero() || next.After(now) {
			break
		}
		at = next
	}
	return missed
}
