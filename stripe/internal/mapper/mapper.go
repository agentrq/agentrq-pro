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
		EndedAt: timeToModel(s.EndedAt), SyncedAt: timeToModel(s.SyncedAt), NextSyncAt: next.Unix(), Readings: s.Readings,
	}
}

// AnswerToEntity is s after Stripe's answer a at the time at. A customer who
// never had a subscription that began stays what they are.
func AnswerToEntity(s entity.Subscription, a service.Subscription, at time.Time) entity.Subscription {
	s.SyncedAt, s.TrialUsed = at, s.TrialUsed || a.TrialUsed
	switch a.Status {
	case service.StatusTrialing:
		s.Status = entity.StatusTrial
	case service.StatusActive:
		s.Status = entity.StatusActive
	case service.StatusPastDue:
		s.Status = entity.StatusPastDue
	case service.StatusUnpaid:
		s.Status = entity.StatusUnpaid
	case service.StatusEnded:
		s.Status = entity.StatusEnded
	default:
		return s
	}
	s.SubscriptionID, s.Seats, s.ExtraAgents, s.EndedAt = a.ID, a.Seats, a.ExtraAgents, a.EndedAt
	return s
}
