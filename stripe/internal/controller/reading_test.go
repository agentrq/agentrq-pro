// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

func TestCounts(t *testing.T) {
	const none, trial, active, pastDue, unpaid, ended, unknown = entity.StatusNone, entity.StatusTrial, entity.StatusActive, entity.StatusPastDue, entity.StatusUnpaid, entity.StatusEnded, entity.StatusUnknown
	for name, tc := range map[string]struct {
		// The newest first; want is the place of the one that counts, -1 for none.
		held []entity.Status
		want int
	}{
		"nothing":                             {nil, -1},
		"a first payment that never came":     {[]entity.Status{none}, -1},
		"it ended":                            {[]entity.Status{none, ended}, 1},
		"the newest of two that ended":        {[]entity.Status{ended, ended}, 0},
		"one that runs beside one that ended": {[]entity.Status{none, ended, active}, 2},
		"a trial beside one that ended":       {[]entity.Status{ended, trial}, 1},
		"unpaid beside one that ended":        {[]entity.Status{ended, unpaid}, 1},
		"tried again beside an unpaid one":    {[]entity.Status{unpaid, pastDue}, 1},
		"something new beside one that ended": {[]entity.Status{ended, unknown}, 1},
	} {
		bought := make([]entity.Bought, len(tc.held))
		for i, s := range tc.held {
			bought[i] = entity.Bought{ID: string(rune('a' + i)), Status: s}
		}
		want := ""
		if tc.want >= 0 {
			want = bought[tc.want].ID
		}
		if got := counts(bought); got.ID != want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestApply(t *testing.T) {
	at, over := time.Unix(9, 0), time.Unix(5, 0)
	prices := map[string]entity.Price{
		"seat": {ID: "seat", PlanID: 2, Item: entity.ItemSeat}, "agent": {ID: "agent", PlanID: 2, Item: entity.ItemAgent}, "other": {ID: "other", PlanID: 3, Item: entity.ItemAgent},
	}
	items := []entity.Paid{{PriceID: "agent", Quantity: 1}, {PriceID: "seat", Quantity: 2}}
	free := entity.Subscription{OrganizationID: 1, CustomerID: "cus_1", Status: entity.StatusFree, PlanID: entity.PlanFree}
	one := func(s entity.Status, items []entity.Paid) []entity.Bought {
		return []entity.Bought{{ID: "sub_1", Status: s, Items: items}}
	}

	for _, status := range []entity.Status{entity.StatusTrial, entity.StatusActive, entity.StatusPastDue, entity.StatusUnpaid} {
		// The trial was an earlier one's.
		got, err := apply(free, append(one(status, items), entity.Bought{Status: entity.StatusNone, Trial: true}), prices, at)
		if err != nil || got != (entity.Subscription{
			OrganizationID: 1, CustomerID: "cus_1", SubscriptionID: "sub_1", Status: status, PlanID: 2, PriceID: "seat", Seats: 2, ExtraAgents: 1, TrialUsed: true, SyncedAt: at,
		}) {
			t.Errorf("%d: %+v, %v", status, got, err)
		}
	}

	read, marked := free, free
	read.SyncedAt, marked.UnknownPrice = at, true
	if got, err := apply(marked, nil, prices, at); err != nil || got != read {
		t.Errorf("nothing bought: %+v, %v", got, err)
	}
	// There is no guess what is at another's price, of two plans, or nobody's.
	read.UnknownPrice = true
	for name, items := range map[string][]entity.Paid{
		"a price of another's": {{PriceID: "seat", Quantity: 1}, {PriceID: "else", Quantity: 1}},
		"two plans":            {{PriceID: "seat", Quantity: 1}, {PriceID: "other", Quantity: 1}},
		"for nobody":           {{PriceID: "seat"}, {PriceID: "agent", Quantity: 1}},
		"no items":             nil,
	} {
		if got, err := apply(free, one(entity.StatusActive, items), prices, at); err != nil || got != read {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	// Nothing changes without a clear answer.
	for name, s := range map[string]entity.Status{"a status of tomorrow": entity.StatusUnknown, "ended at no time": entity.StatusEnded} {
		if got, err := apply(marked, one(s, items), prices, at); !errors.Is(err, entity.ErrNoAnswer) || got != marked {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}

	bought := one(entity.StatusEnded, items)
	bought[0].EndedAt = over
	ended, err := apply(free, bought, prices, at)
	if err != nil || ended.Status != entity.StatusEnded || ended.EndedAt != over || ended.PlanID != 2 {
		t.Errorf("ended: %+v, %v", ended, err)
	}
	// Subscribing again takes the end back, and the trial stays used.
	ended.TrialUsed = true
	if again, err := apply(ended, one(entity.StatusActive, items), prices, at); err != nil || !again.EndedAt.IsZero() || !again.TrialUsed || again.Status != entity.StatusActive {
		t.Errorf("again: %+v, %v", again, err)
	}
}
