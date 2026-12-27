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
	// One of a later release closes nobody.
	if s := StatusToEntity(99); s != entity.StatusUnknown || s.Closed() {
		t.Errorf("a later release's: %d", s)
	}
}

func TestSubscription(t *testing.T) {
	ended, at, free, customer := time.Unix(5, 0), time.Unix(9, 0), time.Unix(7, 0), "cus_1"
	row := model.Subscription{
		OrganizationID: 1, UpdatedAt: at, CustomerID: &customer, SubscriptionID: "sub_1", Status: model.StatusEnded, Seats: 2, ExtraAgents: 3, PlanID: 2, PriceID: "price_1", UnknownPrice: true,
		TrialUsed: true, EndedAt: &ended, FreeEndsAt: &free, SyncedAt: &at, NextSyncAt: 20, Readings: 4,
	}
	s := SubscriptionToEntity(row)
	want := entity.Subscription{
		OrganizationID: 1, CustomerID: customer, SubscriptionID: "sub_1", Status: entity.StatusEnded, Seats: 2, ExtraAgents: 3, PlanID: 2, PriceID: "price_1", UnknownPrice: true,
		TrialUsed: true, EndedAt: ended, FreeEndsAt: free, SyncedAt: at, Readings: 4,
	}
	if s != want {
		t.Errorf("read %+v", s)
	}
	// A reading writes neither the customer nor the end of Free.
	row.CustomerID, row.FreeEndsAt = nil, nil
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

func TestAnswer(t *testing.T) {
	at, ended := time.Unix(9, 0), time.Unix(5, 0)
	prices := []model.Price{{ID: "seat", PlanID: 2, Item: model.ItemSeat}, {ID: "agent", PlanID: 2, Item: model.ItemAgent}, {ID: "other", PlanID: 3, Item: model.ItemAgent}}
	items := []service.Item{{PriceID: "agent", Quantity: 1}, {PriceID: "seat", Quantity: 2}}
	free := entity.Subscription{OrganizationID: 1, CustomerID: "cus_1", Status: entity.StatusFree, PlanID: entity.PlanFree}
	for answer, want := range map[service.Status]entity.Status{
		service.StatusTrialing: entity.StatusTrial, service.StatusActive: entity.StatusActive,
		service.StatusPastDue: entity.StatusPastDue, service.StatusUnpaid: entity.StatusUnpaid,
	} {
		got := AnswerToEntity(free, service.Subscription{ID: "sub_1", Status: answer, Items: items, TrialUsed: true}, prices, at)
		if got != (entity.Subscription{
			OrganizationID: 1, CustomerID: "cus_1", SubscriptionID: "sub_1", Status: want, PlanID: 2, PriceID: "seat", Seats: 2, ExtraAgents: 1, TrialUsed: true, SyncedAt: at,
		}) {
			t.Errorf("%d: %+v", answer, got)
		}
	}
	nothing := free
	nothing.SyncedAt = at
	marked := free
	marked.UnknownPrice = true
	if got := AnswerToEntity(marked, service.Subscription{}, nil, at); got != nothing {
		t.Errorf("nothing bought: %+v", got)
	}
	// There is no guess what is at another's price, of two plans, or nobody's.
	nothing.UnknownPrice = true
	for name, items := range map[string][]service.Item{
		"a price of another's": {{PriceID: "seat", Quantity: 1}, {PriceID: "else", Quantity: 1}},
		"two plans":            {{PriceID: "seat", Quantity: 1}, {PriceID: "other", Quantity: 1}},
		"for nobody":           {{PriceID: "seat"}, {PriceID: "agent", Quantity: 1}},
		"no items":             nil,
	} {
		if got := AnswerToEntity(free, service.Subscription{ID: "sub_1", Status: service.StatusEnded, EndedAt: ended, Items: items}, prices, at); got != nothing {
			t.Errorf("%s: %+v", name, got)
		}
	}
	over := AnswerToEntity(free, service.Subscription{ID: "sub_1", Status: service.StatusEnded, EndedAt: ended, Items: items}, prices, at)
	if over.Status != entity.StatusEnded || over.EndedAt != ended || over.TrialUsed || over.PlanID != 2 {
		t.Errorf("ended: %+v", over)
	}
	// Subscribing again takes the end back, and the trial stays used.
	over.TrialUsed = true
	if again := AnswerToEntity(over, service.Subscription{ID: "sub_2", Status: service.StatusActive, Items: items}, prices, at); !again.EndedAt.IsZero() || !again.TrialUsed || again.SubscriptionID != "sub_2" {
		t.Errorf("again: %+v", again)
	}
	if got := PriceIDs(service.Subscription{Items: items}); !reflect.DeepEqual(got, []string{"agent", "seat"}) {
		t.Errorf("prices %v", got)
	}
}

func TestPlans(t *testing.T) {
	at := time.Unix(9, 0)
	got := PlansToModel([]entity.Plan{
		{ID: 5, Name: "Big", Description: "For many", Kind: entity.PlanSold, State: entity.PlanOnSale, Position: 3, TrialDays: 7, AgentsIncluded: 10, AgentsMost: 500, SeatMonth: 1, SeatYear: 2, AgentMonth: 3, AgentYear: 4},
		{ID: 6, Kind: entity.PlanGiven, State: entity.PlanOffSale}, {ID: 7, Kind: entity.PlanSold, State: entity.PlanDraft},
	}, at)
	want := []model.Plan{
		{ID: 5, CreatedAt: at, UpdatedAt: at, Name: "Big", Description: "For many", Kind: model.PlanSold, State: model.PlanOnSale, Position: 3, TrialDays: 7, AgentsIncluded: 10, AgentsMost: 500, SeatMonth: 1, SeatYear: 2, AgentMonth: 3, AgentYear: 4},
		{ID: 6, CreatedAt: at, UpdatedAt: at, Kind: model.PlanGiven, State: model.PlanOffSale}, {ID: 7, CreatedAt: at, UpdatedAt: at, Kind: model.PlanSold, State: model.PlanDraft},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestWebhook(t *testing.T) {
	if got := WebhookToEntity([]byte("{}"), "signed"); string(got.Body) != "{}" || got.Signature != "signed" {
		t.Errorf("%+v", got)
	}
}
