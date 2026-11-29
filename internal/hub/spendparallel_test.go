package hub

import "testing"

// Two runs finishing together can each create the day's first record.
func TestTodaysSpendIsAllOfTodaysRecords(t *testing.T) {
	h, store := newTestHub(t)
	store.seed(RefSpend, map[string]any{"day": today(), "tokens": float64(30), "turns": float64(1)})
	store.seed(RefSpend, map[string]any{"day": today(), "tokens": float64(12), "turns": float64(2)})
	store.seed(RefSpend, map[string]any{"day": "2020-01-01", "tokens": float64(999), "turns": float64(1)})

	got, err := h.SpentToday()
	if err != nil {
		t.Fatal(err)
	}

	if got.Tokens != 42 || got.Turns != 3 {
		t.Errorf("spent = %d tokens in %d turns, want 42 in 3", got.Tokens, got.Turns)
	}
}
