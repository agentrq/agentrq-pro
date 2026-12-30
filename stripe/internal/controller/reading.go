// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"fmt"
	"math"
	"slices"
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
// where they stand: the newest of those that weigh most, and of two that weigh
// the same, one at our prices. So another product's never hides ours while it
// runs. Beside ours that ended it counts, and is no clear answer: it may have
// been made by hand in Stripe to go on with. A customer with none has bought
// nothing.
func counts(bought []entity.Bought, prices map[string]entity.Price) entity.Bought {
	best, most := entity.Bought{Status: entity.StatusNone}, 1
	for _, b := range bought {
		w := 2 * weight[b.Status]
		if _, ours := whatFor(b.Items, prices); ours {
			w++
		}
		if w > most {
			best, most = b, w
		}
	}
	return best
}

// runs is whether a subscription at status gives its plan.
func runs(status entity.Status) bool {
	return status == entity.StatusTrial || status == entity.StatusActive || status == entity.StatusPastDue
}

// apply is s after Stripe's answer at the time at, prices being those that
// were made here, and the one of bought that counts. ErrNoAnswer when it is not clear, and then nothing is known
// better than before.
func apply(s entity.Subscription, bought []entity.Bought, prices map[string]entity.Price, at time.Time) (entity.Subscription, entity.Bought, error) {
	b := counts(bought, prices)
	b.OthersOpen = slices.ContainsFunc(bought, func(one entity.Bought) bool { return !one.Over && one.ID != b.ID })
	b.Owes = slices.ContainsFunc(bought, func(one entity.Bought) bool { return one.Owes })
	if b.Status == entity.StatusUnknown {
		return s, b, fmt.Errorf("%w: a subscription with a status that this release does not know", entity.ErrNoAnswer)
	}
	if b.Status == entity.StatusEnded && b.EndedAt.IsZero() {
		return s, b, fmt.Errorf("%w: a subscription that ended at no time", entity.ErrNoAnswer)
	}
	if s.UnknownPrice {
		// Nothing of theirs was deleted for its age so far: if their plan is
		// known from now on, they have a day, as with a new one.
		s.PlanSince = at
	}
	s.SyncedAt, s.UnknownPrice = at, false
	for _, one := range bought {
		// Ours is one for all time, whatever became of it. Another product's
		// takes it from nobody.
		has, ours := whatFor(one.Items, prices)
		s.TrialUsed = s.TrialUsed || one.Trial && ours
		if ours && one.Status == entity.StatusNone && !one.Over {
			s.Unfinished = entity.Unfinished{SubscriptionID: one.ID, InvoiceID: one.InvoiceID, PlanID: has.PlanID, Seats: has.Seats}
		}
	}
	if b.Status == entity.StatusNone {
		// Nothing bought yet: a Free organization stays Free.
		return s, b, nil
	}
	has, known := whatFor(b.Items, prices)
	if !known && b.Over && b.ID == s.SubscriptionID {
		// The one they had, which somebody moved to another price in Stripe.
		has, known = s, true
	}
	if !known {
		// One that is over keeps nobody from buying a plan. It is no clear end
		// of the one they have either.
		s.UnknownPrice = !b.Over || runs(s.Status)
		return s, b, nil
	}
	if byAdmin := s.Status == entity.StatusFree || s.Status == entity.StatusFreeEnded; byAdmin && b.ID == s.SubscriptionID && !runs(b.Status) {
		// An admin decided after this subscription was over.
		return s, b, nil
	}
	if b.ID != s.SubscriptionID && slices.Contains(planless, s.Status) {
		// They took another plan since, though it may be over by now.
		s.Reopened = false
	}
	if has.PlanID != s.PlanID || runs(b.Status) != runs(s.Status) {
		s.PlanSince = at
	}
	if at := renewedAt(s, b, prices[s.PriceID].Period, prices[has.PriceID].Period); !at.IsZero() || b.ID != s.SubscriptionID {
		s.RenewedAt = at
	}
	s.SubscriptionID, s.Status, s.BeganAt, s.EndedAt = b.ID, b.Status, b.BeganAt, b.EndedAt
	s.PaidUntil, s.EndsAt, s.PendingUntil, s.Next = b.PaidUntil, b.EndsAt, b.PendingUntil, entity.Next{}
	if !b.NextFrom.IsZero() {
		// One at a price that was not made here is of no plan.
		next, _ := whatFor(b.Next, prices)
		s.Next = entity.Next{From: b.NextFrom, PlanID: next.PlanID, PriceID: next.PriceID, Seats: next.Seats, ExtraAgents: next.ExtraAgents}
	}
	s.Reopened = s.Reopened && slices.Contains(planless, s.Status)
	s.PlanID, s.PriceID, s.AgentPriceID, s.Seats, s.ExtraAgents = has.PlanID, has.PriceID, has.AgentPriceID, has.Seats, has.ExtraAgents
	return s, b, nil
}

// renewedAt is when b was paid for, if that was the first payment after its trial
// or one for another year, s being what was known before; zero for nothing new. A
// change to the year begins one too, but renews nothing: a renewal begins when the
// last period ended, or whole years later if nobody read it since and it was paid
// by the year already. It counts before it is paid too: by then s has the new
// period. The end of a trial counts however long ago nobody read it, and so does
// that of a second one; Stripe's times of the same are a second apart.
func renewedAt(s entity.Subscription, b entity.Bought, was, is entity.Period) time.Time {
	if b.Status == entity.StatusTrial {
		return time.Time{}
	}
	same := b.ID == s.SubscriptionID
	if is == entity.PeriodYear && same && (b.PaidFrom.Sub(s.PaidUntil).Abs() <= time.Minute || was == entity.PeriodYear && yearsLater(s.PaidUntil, b.PaidFrom)) {
		return b.PaidFrom
	}
	if !same || b.TrialEnded.After(s.RenewedAt.Add(time.Minute)) {
		return b.TrialEnded
	}
	return time.Time{}
}

// anotherPrice is whether a subscription that ran on has another price for the
// same: a change made here keeps the price for as long as the plan and the period
// stay.
func anotherPrice(was, is entity.Subscription, prices map[string]entity.Price) bool {
	other := func(from, to entity.Price) bool {
		return (from.Amount != to.Amount || from.AgentAmount != to.AgentAmount) && from.PlanID == to.PlanID && from.Period == to.Period
	}
	return runs(was.Status) && runs(is.Status) && was.SubscriptionID == is.SubscriptionID &&
		(other(prices[was.PriceID], prices[is.PriceID]) || other(prices[was.AgentPriceID], prices[is.AgentPriceID]))
}

// leap is how far apart two renewals can be from whole years: what began on
// February 29 is renewed on the 28th.
const leap = 25 * time.Hour

// yearsLater is whether at is one or more whole years after from.
func yearsLater(from, at time.Time) bool {
	years := int(math.Round(at.Sub(from).Hours() / (365.2425 * 24)))
	return years > 0 && at.Sub(from.AddDate(years, 0, 0)).Abs() <= leap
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
			has.AgentPriceID, has.ExtraAgents = p.ID, has.ExtraAgents+item.Quantity
		}
	}
	return has, has.Seats > 0
}

// priceIDs are the prices that any of bought is paid at.
func priceIDs(bought []entity.Bought) []string {
	var out []string
	for _, b := range bought {
		for _, item := range slices.Concat(b.Items, b.Next) {
			out = append(out, item.PriceID)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
