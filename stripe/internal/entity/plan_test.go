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
	if e := (StaysError{Plan: "Beta"}); e.Error() != "Beta cannot be deleted." {
		t.Error(e)
	}
}

func TestBoughtAt(t *testing.T) {
	now := Plan{Name: "Pro", SeatMonth: 2500, SeatYear: 25000, AgentMonth: 200, AgentYear: 2000}
	month, year := now, now
	month.AgentMonth, year.AgentYear = 100, 1000
	for seat, want := range map[Price]Plan{
		{Period: PeriodMonth, Amount: 2000, AgentAmount: 100}:  month,
		{Period: PeriodYear, Amount: 20000, AgentAmount: 1000}: year,
		{Period: PeriodMonth, Amount: 2000}:                    now, // no extra agents were sold then
		{}:                                                     now,
	} {
		if got := now.BoughtAt(seat); got != want {
			t.Errorf("%+v: %+v", seat, got)
		}
	}
}
