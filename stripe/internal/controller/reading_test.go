// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

func TestCounts(t *testing.T) {
	const none, trial, active, pastDue, unpaid, ended, unknown = entity.StatusNone, entity.StatusTrial, entity.StatusActive, entity.StatusPastDue, entity.StatusUnpaid, entity.StatusEnded, entity.StatusUnknown
	prices := map[string]entity.Price{"seat": {ID: "seat", PlanID: 2, Item: entity.ItemSeat}}
	type held struct {
		status entity.Status
		ours   bool
	}
	for name, tc := range map[string]struct {
		// The newest first; want is the place of the one that counts, -1 for none.
		held []held
		want int
	}{
		"nothing":                                       {nil, -1},
		"a first payment that never came":               {[]held{{none, true}}, -1},
		"it ended":                                      {[]held{{none, true}, {ended, true}}, 1},
		"the newest of two that ended":                  {[]held{{ended, true}, {ended, true}}, 0},
		"one that runs beside one that ended":           {[]held{{none, true}, {ended, true}, {active, true}}, 2},
		"a trial beside one that ended":                 {[]held{{ended, true}, {trial, true}}, 1},
		"unpaid beside one that ended":                  {[]held{{ended, true}, {unpaid, true}}, 1},
		"tried again beside an unpaid one":              {[]held{{unpaid, true}, {pastDue, true}}, 1},
		"something new beside one that ended":           {[]held{{ended, true}, {unknown, true}}, 1},
		"ours beside a newer one of another's":          {[]held{{active, false}, {active, true}}, 1},
		"ours ended, beside another's that ended later": {[]held{{ended, false}, {ended, true}}, 1},
		// That is no clear answer, so it closes nobody.
		"ours ended, beside one that runs at another's price": {[]held{{active, false}, {ended, true}}, 0},
	} {
		bought := make([]entity.Bought, len(tc.held))
		for i, h := range tc.held {
			price := "else"
			if h.ours {
				price = "seat"
			}
			bought[i] = entity.Bought{ID: string(rune('a' + i)), Status: h.status, Items: []entity.Paid{{PriceID: price, Quantity: 1}}}
		}
		want := ""
		if tc.want >= 0 {
			want = bought[tc.want].ID
		}
		if got := counts(bought, prices); got.ID != want {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := priceIDs([]entity.Bought{{Items: []entity.Paid{{PriceID: "b"}, {PriceID: "a"}}}, {Items: []entity.Paid{{PriceID: "b"}}}}); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("prices %v", got)
	}
}

// What an admin decided after a subscription was over stands, until another
// one comes, or that one runs again.
func TestAnAdminsAnswerStands(t *testing.T) {
	at := time.Unix(9, 0)
	prices := map[string]entity.Price{"seat": {ID: "seat", PlanID: 2, Item: entity.ItemSeat}}
	for _, decided := range []entity.Status{entity.StatusFree, entity.StatusFreeEnded} {
		s := entity.Subscription{SubscriptionID: "old", Status: decided, PlanID: entity.PlanFree}
		for _, tc := range []struct {
			id     string
			status entity.Status
			stands bool
		}{
			{"old", entity.StatusEnded, true}, {"old", entity.StatusUnpaid, true}, {"old", entity.StatusActive, false},
			{"new", entity.StatusEnded, false}, {"new", entity.StatusTrial, false},
		} {
			got, _, err := apply(s, []entity.Bought{{ID: tc.id, Status: tc.status, EndedAt: at, Items: []entity.Paid{{PriceID: "seat", Quantity: 1}}}}, prices, at)
			if want := map[bool]entity.Status{true: decided, false: tc.status}[tc.stands]; err != nil || got.Status != want || got.SyncedAt != at {
				t.Errorf("%d, then the %s one at %d: %+v, %v", decided, tc.id, tc.status, got, err)
			}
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
		got, _, err := apply(free, append(one(status, items), entity.Bought{Status: entity.StatusNone, Trial: true, Items: items}), prices, at)
		if err != nil || got != (entity.Subscription{
			OrganizationID: 1, CustomerID: "cus_1", SubscriptionID: "sub_1", Status: status, PlanID: 2, PlanSince: at, PriceID: "seat", AgentPriceID: "agent", Seats: 2, ExtraAgents: 1, TrialUsed: true, SyncedAt: at,
			Unfinished: entity.Unfinished{PlanID: 2, Seats: 2}, // the earlier one, as this one has no end
		}) {
			t.Errorf("%d: %+v, %v", status, got, err)
		}
	}

	// Another product's takes the trial from nobody.
	if got, _, err := apply(free, []entity.Bought{{ID: "sub_1", Status: entity.StatusTrial, Trial: true, Items: []entity.Paid{{PriceID: "else", Quantity: 1}}}}, prices, at); err != nil || got.TrialUsed {
		t.Errorf("another product's trial: %+v, %v", got, err)
	}

	read, marked := free, free
	read.SyncedAt, read.PlanSince, marked.UnknownPrice = at, at, true
	if got, _, err := apply(marked, nil, prices, at); err != nil || got != read {
		t.Errorf("nothing bought: %+v, %v", got, err)
	}
	read.PlanSince = free.PlanSince
	// There is no guess what is at another's price, of two plans, or nobody's.
	read.UnknownPrice = true
	for name, items := range map[string][]entity.Paid{
		"a price of another's": {{PriceID: "seat", Quantity: 1}, {PriceID: "else", Quantity: 1}},
		"two plans":            {{PriceID: "seat", Quantity: 1}, {PriceID: "other", Quantity: 1}},
		"for nobody":           {{PriceID: "seat"}, {PriceID: "agent", Quantity: 1}},
		"no items":             nil,
	} {
		if got, _, err := apply(free, one(entity.StatusActive, items), prices, at); err != nil || got != read {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	// Nothing changes without a clear answer.
	for name, s := range map[string]entity.Status{"a status of tomorrow": entity.StatusUnknown, "ended at no time": entity.StatusEnded} {
		if got, _, err := apply(marked, one(s, items), prices, at); !errors.Is(err, entity.ErrNoAnswer) || got != marked {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}

	bought := one(entity.StatusEnded, items)
	bought[0].EndedAt = over
	ended, _, err := apply(free, bought, prices, at)
	if err != nil || ended.Status != entity.StatusEnded || ended.EndedAt != over || ended.PlanID != 2 {
		t.Errorf("ended: %+v, %v", ended, err)
	}
	// Subscribing again takes the end back, and the trial stays used.
	ended.TrialUsed = true
	if again, _, err := apply(ended, one(entity.StatusActive, items), prices, at); err != nil || !again.EndedAt.IsZero() || !again.TrialUsed || again.Status != entity.StatusActive {
		t.Errorf("again: %+v, %v", again, err)
	}
}
