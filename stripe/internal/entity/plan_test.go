// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "testing"

func TestPlan(t *testing.T) {
	p := Plan{SeatMonth: 1, SeatYear: 2, AgentMonth: 3, AgentYear: 4}
	for i, got := range []int64{p.Price(ItemSeat, PeriodMonth), p.Price(ItemSeat, PeriodYear), p.Price(ItemAgent, PeriodMonth), p.Price(ItemAgent, PeriodYear)} {
		if got != int64(i+1) {
			t.Errorf("price %d is %d", i+1, got)
		}
	}
	for state, want := range map[PlanState]string{PlanDraft: "draft", PlanOnSale: "on sale", PlanOffSale: "not on sale", PlanDeleted: "deleted", 0: "unknown"} {
		if got := state.String(); got != want {
			t.Errorf("%d is %q", state, got)
		}
	}
	if e := (WrongError{Field: "name", Text: "No."}); e.Error() != "No." {
		t.Error(e)
	}
}
