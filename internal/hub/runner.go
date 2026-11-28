package hub

import "time"

// RunsOn reports whether a machine of this name may run the schedule. A
// schedule that names no runner runs anywhere.
func (a Schedule) RunsOn(runner string) bool { return a.Runner == "" || a.Runner == runner }

// SetScheduleEnabled turns a schedule on or off. Turning it on also releases a
// held one, and computes a fresh due time, so that it does not fire for the
// slots it slept through.
func (h *Hub) SetScheduleEnabled(a Schedule, on bool, from time.Time) (Schedule, error) {
	fields := map[string]any{"enabled": on}
	if on {
		fields["blocked"] = ""
		if next, err := a.NextRun(from); err == nil && !next.IsZero() {
			fields[dueField(a.Runner)] = next.Format(time.RFC3339)
		}
	}
	return h.UpdateSchedule(a.ID, fields)
}
