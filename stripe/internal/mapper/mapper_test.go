// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"reflect"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

func TestStatuses(t *testing.T) {
	for s := entity.StatusNone; s <= entity.StatusFreeEnded; s++ {
		if m := StatusToModel(s); m == 0 || StatusToEntity(m) != s {
			t.Errorf("status %d is stored as %d and read as %d", s, m, StatusToEntity(m))
		}
	}
	// One of a later release is unknown.
	if s := StatusToEntity(99); s != entity.StatusUnknown {
		t.Errorf("a later release's: %d", s)
	}
}

func TestSubscription(t *testing.T) {
	ended, at, free, customer := time.Unix(5, 0), time.Unix(9, 0), time.Unix(7, 0), "cus_1"
	row := model.Subscription{
		OrganizationID: 1, UpdatedAt: at, StripeAccount: "acct_1", CustomerID: &customer, SubscriptionID: "sub_1", Status: model.StatusEnded, Seats: 2, ExtraAgents: 3, PlanID: 2, PriceID: "price_1", UnknownPrice: true,
		TrialUsed: true, EndedAt: &ended, PaidUntil: &free, EndsAt: &at, NextFrom: &free, NextPlanID: 3, NextPriceID: "price_2", NextSeats: 4, NextExtraAgents: 5, FreeEndsAt: &free, SyncedAt: &at, PayableUntil: &ended, CheckoutPlanID: 3, PendingUntil: &at, AgentPriceID: "price_a", NextSyncAt: 20, Readings: 4,
	}
	s := SubscriptionToEntity(row)
	want := entity.Subscription{
		OrganizationID: 1, StripeAccount: "acct_1", CustomerID: customer, SubscriptionID: "sub_1", Status: entity.StatusEnded, Seats: 2, ExtraAgents: 3, PlanID: 2, PriceID: "price_1", UnknownPrice: true,
		TrialUsed: true, EndedAt: ended, PaidUntil: free, EndsAt: at, Next: entity.Next{From: free, PlanID: 3, PriceID: "price_2", Seats: 4, ExtraAgents: 5}, FreeEndsAt: free, SyncedAt: at, PayableUntil: ended, CheckoutPlanID: 3, PendingUntil: at, AgentPriceID: "price_a", Readings: 4,
	}
	if s != want {
		t.Errorf("read %+v", s)
	}
	// Until when a change holds it is stored in seconds.
	if got := SubscriptionToEntity(model.Subscription{ChangingUntil: 20}); !got.ChangingUntil.Equal(time.Unix(20, 0)) {
		t.Errorf("held until %v", got.ChangingUntil)
	}
	// A reading writes neither the customer nor the end of Free.
	row.StripeAccount, row.CustomerID, row.FreeEndsAt = "", nil, nil
	if got := ReadingToModel(s, time.Unix(20, 0)); !reflect.DeepEqual(got, row) {
		t.Errorf("stored %+v", got)
	}
	if got := SubscriptionToEntity(model.Subscription{Status: model.StatusFree}); got != (entity.Subscription{Status: entity.StatusFree}) {
		t.Errorf("an empty one: %+v", got)
	}
	if got := ReadingToModel(entity.Subscription{}, time.Unix(0, 0)); got.EndedAt != nil || got.SyncedAt != nil {
		t.Errorf("no times: %+v", got)
	}
}

func TestBought(t *testing.T) {
	ended := time.Unix(5, 0)
	for from, want := range map[service.Status]entity.Status{
		service.StatusOther: entity.StatusUnknown, service.StatusNotBegun: entity.StatusNone, service.StatusTrialing: entity.StatusTrial,
		service.StatusActive: entity.StatusActive, service.StatusPastDue: entity.StatusPastDue, service.StatusUnpaid: entity.StatusUnpaid,
		service.StatusEnded: entity.StatusEnded, 99: entity.StatusUnknown,
	} {
		got := BoughtToEntity([]service.Subscription{{ID: "sub_1", Status: from, Items: []service.Item{{ID: "si_1", PriceID: "a", Quantity: 2}}, Trial: true, EndedAt: ended, PaidFrom: ended.Add(-1), PaidUntil: ended, EndsAt: ended, Over: true, ScheduleMade: ended.Add(1),
			ScheduleID: "s_1", Ours: true, PendingUntil: ended, InvoiceID: "in_1", Next: []service.Item{{PriceID: "b", Quantity: 1}}, NextFrom: ended}})
		if !reflect.DeepEqual(got, []entity.Bought{{ID: "sub_1", Status: want, Items: []entity.Paid{{ItemID: "si_1", PriceID: "a", Quantity: 2}}, Trial: true, EndedAt: ended, PaidFrom: ended.Add(-1), PaidUntil: ended, EndsAt: ended, Over: true, ScheduleMade: ended.Add(1),
			ScheduleID: "s_1", Ours: true, PendingUntil: ended, InvoiceID: "in_1", Next: []entity.Paid{{PriceID: "b", Quantity: 1}}, NextFrom: ended}}) {
			t.Errorf("%d: %+v", from, got)
		}
	}
}

func TestPaidToService(t *testing.T) {
	if got := PaidToService([]entity.Paid{{ItemID: "si_1", PriceID: "a", Quantity: 2, WasPriceID: "b"}}); !reflect.DeepEqual(got, []service.Item{{ID: "si_1", PriceID: "a", Quantity: 2, WasPriceID: "b"}}) {
		t.Errorf("%+v", got)
	}
}

func TestPrices(t *testing.T) {
	got := PricesToEntity([]model.Price{{ID: "a", PlanID: 2, Item: model.ItemSeat}, {ID: "b", PlanID: 3, Item: model.ItemAgent}})
	if !reflect.DeepEqual(got, map[string]entity.Price{"a": {ID: "a", PlanID: 2, Item: entity.ItemSeat}, "b": {ID: "b", PlanID: 3, Item: entity.ItemAgent}}) {
		t.Errorf("%+v", got)
	}
}

func TestNew(t *testing.T) {
	at := time.Unix(9, 0)
	got := NewToModel([]int64{4, 5}, entity.StatusFree, 1, at)
	if !reflect.DeepEqual(got, []model.Subscription{
		{OrganizationID: 4, CreatedAt: at, UpdatedAt: at, Status: model.StatusFree, PlanID: 1, PlanSince: &at}, {OrganizationID: 5, CreatedAt: at, UpdatedAt: at, Status: model.StatusFree, PlanID: 1, PlanSince: &at},
	}) {
		t.Errorf("%+v", got)
	}
	if got := NewToModel([]int64{4}, entity.StatusNone, entity.PlanNone, at); got[0].PlanSince != nil {
		t.Errorf("no plan since %s", got[0].PlanSince)
	}
}

func TestWebhook(t *testing.T) {
	if got := WebhookToEntity([]byte("{}"), "signed"); string(got.Body) != "{}" || got.Signature != "signed" {
		t.Errorf("%+v", got)
	}
}
