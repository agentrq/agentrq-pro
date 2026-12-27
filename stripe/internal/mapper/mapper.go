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
		OrganizationID: m.OrganizationID, SubscriptionID: m.SubscriptionID, Status: StatusToEntity(m.Status),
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

// PriceIDs are the prices that a is paid at.
func PriceIDs(a service.Subscription) []string {
	out := make([]string, len(a.Items))
	for i, item := range a.Items {
		out[i] = item.PriceID
	}
	return out
}

// answered are the statuses of a subscription in Stripe that began.
var answered = map[service.Status]entity.Status{
	service.StatusTrialing: entity.StatusTrial,
	service.StatusActive:   entity.StatusActive,
	service.StatusPastDue:  entity.StatusPastDue,
	service.StatusUnpaid:   entity.StatusUnpaid,
	service.StatusEnded:    entity.StatusEnded,
}

// AnswerToEntity is s after Stripe's answer a at the time at, prices being
// those of a that were made here. A customer who never had a subscription that
// began stays what they are, and so does one whose subscription is not wholly
// at the prices of one plan: there is no guess what they have.
func AnswerToEntity(s entity.Subscription, a service.Subscription, prices []model.Price, at time.Time) entity.Subscription {
	s.SyncedAt, s.TrialUsed, s.UnknownPrice = at, s.TrialUsed || a.TrialUsed, false
	status, began := answered[a.Status]
	if !began {
		return s
	}
	known := make(map[string]model.Price, len(prices))
	for _, p := range prices {
		known[p.ID] = p
	}
	is := s
	is.SubscriptionID, is.Status, is.EndedAt = a.ID, status, a.EndedAt
	is.PlanID, is.PriceID, is.Seats, is.ExtraAgents = entity.PlanNone, "", 0, 0
	for _, item := range a.Items {
		p, ok := known[item.PriceID]
		if !ok || is.PlanID != entity.PlanNone && is.PlanID != p.PlanID {
			s.UnknownPrice = true
			return s
		}
		is.PlanID = p.PlanID
		if p.Item == model.ItemSeat {
			is.PriceID, is.Seats = p.ID, is.Seats+item.Quantity
		} else {
			is.ExtraAgents += item.Quantity
		}
	}
	if is.Seats < 1 {
		s.UnknownPrice = true
		return s
	}
	return is
}

var (
	planKinds  = map[entity.PlanKind]model.PlanKind{entity.PlanGiven: model.PlanGiven, entity.PlanSold: model.PlanSold}
	planStates = map[entity.PlanState]model.PlanState{entity.PlanDraft: model.PlanDraft, entity.PlanOnSale: model.PlanOnSale, entity.PlanOffSale: model.PlanOffSale}
)

// PlansToModel are new plans, made at the time at.
func PlansToModel(plans []entity.Plan, at time.Time) []model.Plan {
	out := make([]model.Plan, len(plans))
	for i, p := range plans {
		out[i] = model.Plan{
			ID: p.ID, CreatedAt: at, UpdatedAt: at, Name: p.Name, Description: p.Description, Kind: planKinds[p.Kind], State: planStates[p.State],
			Position: p.Position, TrialDays: p.TrialDays, AgentsIncluded: p.AgentsIncluded, AgentsMost: p.AgentsMost,
			SeatMonth: p.SeatMonth, SeatYear: p.SeatYear, AgentMonth: p.AgentMonth, AgentYear: p.AgentYear,
		}
	}
	return out
}
