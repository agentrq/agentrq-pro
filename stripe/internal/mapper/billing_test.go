// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestIdentityAndOrder(t *testing.T) {
	if got := IdentityToEntity(addon.Identity{UserID: 7, OrganizationID: 1, Email: "ada@example.com"}); got != (entity.Buyer{OrganizationID: 1, UserID: 7, Email: "ada@example.com"}) {
		t.Errorf("%+v", got)
	}
	for body, want := range map[string]entity.Order{
		`{"planId":2,"period":"year","seats":3,"seatAmount":20000,"trialDays":7}`: {PlanID: 2, Period: entity.PeriodYear, Seats: 3, SeatAmount: 20000, TrialDays: 7},
		`{"planId":2,"period":"month"}`:                                           {PlanID: 2, Period: entity.PeriodMonth},
		`{"planId":2,"period":"week"}`:                                            {PlanID: 2},
	} {
		if got, ok := OrderRequestToEntity([]byte(body)); !ok || got != want {
			t.Errorf("%s: %+v, %v", body, got, ok)
		}
	}
	if _, ok := OrderRequestToEntity([]byte("{")); ok {
		t.Error("no JSON was read")
	}
}

func TestBilling(t *testing.T) {
	at := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	pro := entity.Plan{ID: 2, Name: "Pro", Description: "For work.", TrialDays: 7, AgentsIncluded: 10, AgentsMost: 500, SeatMonth: 2000, SeatYear: 20000, AgentMonth: 100, AgentYear: 1000, State: entity.PlanOnSale}
	const offer = `{"id":2,"name":"Pro","description":"For work.","trialDays":7,"agentsIncluded":10,"agentsMost":500,"seatMonth":2000,"seatYear":20000,"agentMonth":100,"agentYear":1000}`
	for want, b := range map[string]entity.Billing{
		`{"status":"undecided","plan":null,"seats":0,"extraAgents":0,"people":0,"trialUsed":false,"canSubscribe":false,"hasCustomer":false,"offers":[]}`: {},
		`{"status":"trial","plan":` + offer + `,"period":"year","seats":2,"extraAgents":3,"people":4,"trialUsed":true,"canSubscribe":false,"hasCustomer":true,` +
			`"paidUntil":"2026-12-27T00:00:00Z","endsAt":"2026-12-28T00:00:00Z","endedAt":"2026-12-29T00:00:00Z","freeEndsAt":"2026-12-30T00:00:00Z","offers":[` + offer + `]}`: {
			Subscription: entity.Subscription{
				Status: entity.StatusTrial, CustomerID: "cus_1", Seats: 2, ExtraAgents: 3, TrialUsed: true,
				PaidUntil: at, EndsAt: at.AddDate(0, 0, 1), EndedAt: at.AddDate(0, 0, 2), FreeEndsAt: at.AddDate(0, 0, 3),
			},
			Plan: pro, Period: entity.PeriodYear, People: 4, Offers: []entity.Plan{pro},
		},
	} {
		if got, err := json.Marshal(BillingToView(b)); err != nil || string(got) != want {
			t.Errorf("%s, %v, want %s", got, err, want)
		}
	}
}

func TestCustomerToModel(t *testing.T) {
	at := time.Unix(9, 0)
	got := CustomerToModel(entity.Subscription{OrganizationID: 1, StripeAccount: "acct_1", CustomerID: "cus_1", Readings: 4}, at)
	if got.OrganizationID != 1 || got.StripeAccount != "acct_1" || *got.CustomerID != "cus_1" || got.Readings != 4 || got.NextSyncAt != 9 || !got.UpdatedAt.Equal(at) {
		t.Errorf("%+v", got)
	}
}
