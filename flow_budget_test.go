package main

import "testing"

// A flow's ask step spends the same money a chat does, so it is checked
// against, and counted in, the same daily allowance.
func TestAFlowAskStepCarriesTheDailyBudget(t *testing.T) {
	got := askDefaults(Config{DailyTokenBudget: 5000}).DailyBudget

	if got != 5000 {
		t.Errorf("daily budget = %d, want 5000", got)
	}
}
