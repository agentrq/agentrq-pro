// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
	"github.com/agentrq/agentrq/backend/addon"
)

var (
	statusNames = map[entity.Status]string{
		entity.StatusUnknown: "undecided", entity.StatusNone: "none", entity.StatusFree: "free", entity.StatusFreeEnded: "freeEnded",
		entity.StatusTrial: "trial", entity.StatusActive: "active", entity.StatusPastDue: "pastDue", entity.StatusUnpaid: "unpaid", entity.StatusEnded: "ended",
	}
	periodNames = map[entity.Period]string{entity.PeriodMonth: "month", entity.PeriodYear: "year"}
)

// IdentityToEntity is who is signed in.
func IdentityToEntity(i addon.Identity) entity.Buyer {
	return entity.Buyer{OrganizationID: i.OrganizationID, UserID: i.UserID, Email: i.Email}
}

// OrderRequestToEntity is the body of a request for a checkout, and false for
// one that is no JSON. A period that is none is 0, which no plan has.
func OrderRequestToEntity(body []byte) (entity.Order, bool) {
	var v view.Order
	if json.Unmarshal(body, &v) != nil {
		return entity.Order{}, false
	}
	return entity.Order{PlanID: v.PlanID, Period: keyOf(periodNames, v.Period), Seats: v.Seats, SeatAmount: v.SeatAmount, TrialDays: v.TrialDays}, true
}

// BillingToView is what an organization has and can buy, as shown.
func BillingToView(b entity.Billing) view.Billing {
	out := view.Billing{
		Status: statusNames[b.Status], Period: periodNames[b.Period], Seats: b.Seats, ExtraAgents: b.ExtraAgents, People: b.People,
		TrialUsed: b.TrialUsed, CanSubscribe: b.CanSubscribe(), HasCustomer: b.CustomerID != "",
		PaidUntil: timeToModel(b.PaidUntil), EndsAt: timeToModel(b.EndsAt), EndedAt: timeToModel(b.EndedAt), FreeEndsAt: timeToModel(b.FreeEndsAt),
		Offers: make([]view.Offer, len(b.Offers)),
	}
	if b.Plan.ID != entity.PlanNone {
		plan := offerToView(b.Plan)
		out.Plan = &plan
	}
	for i, p := range b.Offers {
		out.Offers[i] = offerToView(p)
	}
	return out
}

func offerToView(p entity.Plan) view.Offer {
	return view.Offer{
		ID: p.ID, Name: p.Name, Description: p.Description, TrialDays: p.TrialDays, AgentsIncluded: p.AgentsIncluded, AgentsMost: p.AgentsMost,
		SeatMonth: p.SeatMonth, SeatYear: p.SeatYear, AgentMonth: p.AgentMonth, AgentYear: p.AgentYear,
	}
}

// CustomerToModel are the columns that say whom Stripe knows s as, saved at
// the time at. It is due to be read at once.
func CustomerToModel(s entity.Subscription, at time.Time) model.Subscription {
	return model.Subscription{
		OrganizationID: s.OrganizationID, UpdatedAt: at, StripeAccount: s.StripeAccount, CustomerID: &s.CustomerID, NextSyncAt: at.Unix(), Readings: s.Readings,
	}
}
