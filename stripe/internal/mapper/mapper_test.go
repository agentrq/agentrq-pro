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
		OrganizationID: 1, UpdatedAt: at, CustomerID: &customer, SubscriptionID: "sub_1", Status: model.StatusEnded, Seats: 2, ExtraAgents: 3,
		TrialUsed: true, EndedAt: &ended, FreeEndsAt: &free, SyncedAt: &at, NextSyncAt: 20, Readings: 4,
	}
	s := SubscriptionToEntity(row)
	want := entity.Subscription{
		OrganizationID: 1, CustomerID: customer, SubscriptionID: "sub_1", Status: entity.StatusEnded, Seats: 2, ExtraAgents: 3,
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
	free := entity.Subscription{OrganizationID: 1, CustomerID: "cus_1", Status: entity.StatusFree}
	for answer, want := range map[service.Status]entity.Status{
		service.StatusNothing: entity.StatusFree, service.StatusTrialing: entity.StatusTrial, service.StatusActive: entity.StatusActive,
		service.StatusPastDue: entity.StatusPastDue, service.StatusUnpaid: entity.StatusUnpaid,
	} {
		got := AnswerToEntity(free, service.Subscription{ID: "sub_1", Status: answer, Seats: 2, ExtraAgents: 1, TrialUsed: true}, at)
		if got.Status != want || !got.TrialUsed || got.SyncedAt != at || (got.SubscriptionID == "sub_1") != (answer != service.StatusNothing) {
			t.Errorf("%d: %+v", answer, got)
		}
	}
	over := AnswerToEntity(free, service.Subscription{ID: "sub_1", Status: service.StatusEnded, EndedAt: ended, Seats: 1}, at)
	if over.Status != entity.StatusEnded || over.EndedAt != ended || over.TrialUsed {
		t.Errorf("ended: %+v", over)
	}
	// Subscribing again takes the end back, and the trial stays used.
	over.TrialUsed = true
	if again := AnswerToEntity(over, service.Subscription{ID: "sub_2", Status: service.StatusActive, Seats: 1}, at); !again.EndedAt.IsZero() || !again.TrialUsed || again.SubscriptionID != "sub_2" {
		t.Errorf("again: %+v", again)
	}
}
