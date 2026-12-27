// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"fmt"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

// weight orders a customer's subscriptions by what they say of the customer:
// one whose first payment never came says nothing, one that runs more than one
// that ended. One that Stripe says something new of weighs most, as there is
// then no clear answer.
var weight = map[entity.Status]int{
	entity.StatusNone:    0,
	entity.StatusEnded:   1,
	entity.StatusUnpaid:  2,
	entity.StatusPastDue: 3,
	entity.StatusActive:  3,
	entity.StatusTrial:   3,
	entity.StatusUnknown: 3,
}

// counts is the one of a customer's subscriptions, the newest first, that says
// where they stand: the newest of those that weigh most. A customer with none
// has bought nothing.
func counts(bought []entity.Bought) entity.Bought {
	best := entity.Bought{Status: entity.StatusNone}
	for _, b := range bought {
		if weight[b.Status] > weight[best.Status] {
			best = b
		}
	}
	return best
}

// apply is s after Stripe's answer at the time at, prices being those that
// were made here. ErrNoAnswer when it is not clear, and then nothing is known
// better than before.
func apply(s entity.Subscription, bought []entity.Bought, prices map[string]entity.Price, at time.Time) (entity.Subscription, error) {
	b := counts(bought)
	if b.Status == entity.StatusUnknown {
		return s, fmt.Errorf("%w: a subscription with a status that this release does not know", entity.ErrNoAnswer)
	}
	if b.Status == entity.StatusEnded && b.EndedAt.IsZero() {
		return s, fmt.Errorf("%w: a subscription that ended at no time", entity.ErrNoAnswer)
	}
	s.SyncedAt, s.UnknownPrice = at, false
	for _, one := range bought {
		// The trial is one for all time, whatever became of it.
		s.TrialUsed = s.TrialUsed || one.Trial
	}
	if b.Status == entity.StatusNone {
		// Nothing bought yet: a Free organization stays Free.
		return s, nil
	}
	has, known := whatFor(b.Items, prices)
	if !known {
		s.UnknownPrice = true
		return s, nil
	}
	s.SubscriptionID, s.Status, s.EndedAt = b.ID, b.Status, b.EndedAt
	s.PlanID, s.PriceID, s.Seats, s.ExtraAgents = has.PlanID, has.PriceID, has.Seats, has.ExtraAgents
	return s, nil
}

// whatFor is what is paid for with items, and false unless it is people, with
// agents or not, of one plan, all at prices made here: there is no guess.
func whatFor(items []entity.Paid, prices map[string]entity.Price) (has entity.Subscription, known bool) {
	for i, item := range items {
		p, ok := prices[item.PriceID]
		if !ok || i > 0 && p.PlanID != has.PlanID {
			return entity.Subscription{}, false
		}
		has.PlanID = p.PlanID
		if p.Item == entity.ItemSeat {
			has.PriceID, has.Seats = p.ID, has.Seats+item.Quantity
		} else {
			has.ExtraAgents += item.Quantity
		}
	}
	return has, has.Seats > 0
}

// priceIDs are the prices that b is paid at.
func priceIDs(b entity.Bought) []string {
	out := make([]string, len(b.Items))
	for i, item := range b.Items {
		out[i] = item.PriceID
	}
	return out
}
