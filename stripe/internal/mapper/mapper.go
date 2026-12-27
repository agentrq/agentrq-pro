// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package mapper turns what one layer of the Stripe add-on holds into what
// the next one takes.
package mapper

import (
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
)

// The pairs of a status, as worked on and as stored.
var statuses = map[entity.Status]model.Status{
	entity.StatusFreeEnded: model.StatusFreeEnded,
	entity.StatusNone:      model.StatusNone,
	entity.StatusFree:      model.StatusFree,
	entity.StatusTrial:     model.StatusTrial,
	entity.StatusActive:    model.StatusActive,
	entity.StatusPastDue:   model.StatusPastDue,
	entity.StatusUnpaid:    model.StatusUnpaid,
	entity.StatusEnded:     model.StatusEnded,
}

// StatusToModel is s as stored; 0, which no row has, for one nobody decided.
func StatusToModel(s entity.Status) model.Status { return statuses[s] }

// StatusToEntity is a stored status; one that a later release wrote is
// unknown, which closes nobody.
func StatusToEntity(s model.Status) entity.Status {
	for e, m := range statuses {
		if m == s {
			return e
		}
	}
	return entity.StatusUnknown
}

func timeToEntity(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

func timeToModel(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// SubscriptionToEntity is a row as it is worked on.
func SubscriptionToEntity(m model.Subscription) entity.Subscription {
	out := entity.Subscription{
		OrganizationID: m.OrganizationID, StripeAccount: m.StripeAccount, SubscriptionID: m.SubscriptionID, Status: StatusToEntity(m.Status),
		Seats: m.Seats, ExtraAgents: m.ExtraAgents, TrialUsed: m.TrialUsed,
		PlanID: m.PlanID, PriceID: m.PriceID, UnknownPrice: m.UnknownPrice,
		EndedAt: timeToEntity(m.EndedAt), FreeEndsAt: timeToEntity(m.FreeEndsAt), SyncedAt: timeToEntity(m.SyncedAt), Readings: m.Readings,
	}
	if m.CustomerID != nil {
		out.CustomerID = *m.CustomerID
	}
	return out
}

// ReadingToModel are the columns that a reading writes of s: not the customer,
// nor what an admin decides.
func ReadingToModel(s entity.Subscription, next time.Time) model.Subscription {
	return model.Subscription{
		OrganizationID: s.OrganizationID, UpdatedAt: s.SyncedAt, SubscriptionID: s.SubscriptionID, Status: StatusToModel(s.Status),
		Seats: s.Seats, ExtraAgents: s.ExtraAgents, TrialUsed: s.TrialUsed,
		PlanID: s.PlanID, PriceID: s.PriceID, UnknownPrice: s.UnknownPrice,
		EndedAt: timeToModel(s.EndedAt), SyncedAt: timeToModel(s.SyncedAt), NextSyncAt: next.Unix(), Readings: s.Readings,
	}
}

// WebhookToEntity is a request to the webhook's address.
func WebhookToEntity(body []byte, signature string) entity.Webhook {
	return entity.Webhook{Body: body, Signature: signature}
}

// bought are the statuses of a subscription in Stripe; any other is
// StatusUnknown.
var bought = map[service.Status]entity.Status{
	service.StatusNotBegun: entity.StatusNone,
	service.StatusTrialing: entity.StatusTrial,
	service.StatusActive:   entity.StatusActive,
	service.StatusPastDue:  entity.StatusPastDue,
	service.StatusUnpaid:   entity.StatusUnpaid,
	service.StatusEnded:    entity.StatusEnded,
}

// BoughtToEntity are a customer's subscriptions, as Stripe has them.
func BoughtToEntity(subs []service.Subscription) []entity.Bought {
	out := make([]entity.Bought, len(subs))
	for i, s := range subs {
		out[i] = entity.Bought{ID: s.ID, Status: bought[s.Status], Items: make([]entity.Paid, len(s.Items)), Trial: s.Trial, EndedAt: s.EndedAt}
		for j, item := range s.Items {
			out[i].Items[j] = entity.Paid{PriceID: item.PriceID, Quantity: item.Quantity}
		}
	}
	return out
}

var items = map[model.Item]entity.Item{model.ItemSeat: entity.ItemSeat, model.ItemAgent: entity.ItemAgent}

// PricesToEntity are stored prices, by Stripe's id.
func PricesToEntity(prices []model.Price) map[string]entity.Price {
	out := make(map[string]entity.Price, len(prices))
	for _, p := range prices {
		out[p.ID] = entity.Price{ID: p.ID, PlanID: p.PlanID, Item: items[p.Item]}
	}
	return out
}

// NewToModel are new rows for the organizations ids, which stand at status
// with plan, made at the time at.
func NewToModel(ids []int64, status entity.Status, plan int16, at time.Time) []model.Subscription {
	out := make([]model.Subscription, len(ids))
	for i, id := range ids {
		out[i] = model.Subscription{OrganizationID: id, CreatedAt: at, UpdatedAt: at, Status: StatusToModel(status), PlanID: plan}
	}
	return out
}

var (
	planKinds  = map[entity.PlanKind]model.PlanKind{entity.PlanGiven: model.PlanGiven, entity.PlanSold: model.PlanSold}
	planStates = map[entity.PlanState]model.PlanState{entity.PlanDraft: model.PlanDraft, entity.PlanOnSale: model.PlanOnSale, entity.PlanOffSale: model.PlanOffSale}
)

// PlanToModel is a new plan, made at the time at.
func PlanToModel(p entity.Plan, at time.Time) model.Plan {
	return model.Plan{
		ID: p.ID, CreatedAt: at, UpdatedAt: at, Name: p.Name, Description: p.Description, Kind: planKinds[p.Kind], State: planStates[p.State],
		Position: p.Position, TrialDays: p.TrialDays, AgentsIncluded: p.AgentsIncluded, AgentsMost: p.AgentsMost,
		SeatMonth: p.SeatMonth, SeatYear: p.SeatYear, AgentMonth: p.AgentMonth, AgentYear: p.AgentYear,
	}
}
