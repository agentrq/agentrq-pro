// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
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

// IdentityToEntity is who is signed in, on the account with the id accountID.
// The identity's own organization is always the person's: it is not used.
func IdentityToEntity(i addon.Identity, accountID string) entity.Buyer {
	b := entity.Buyer{UserID: i.UserID, AccountID: monoflake.IDFromBase62(accountID).Int64(), Email: i.Email}
	if b.UserID == addon.RootAccountID {
		b.Email = "" // root's is no address
	}
	return b
}

// OrderRequestToEntity is the body of a request for a checkout, and false for
// one that is no JSON. A period that is none is 0, which no plan has.
func OrderRequestToEntity(body []byte) (entity.Order, bool) {
	var v view.Order
	if json.Unmarshal(body, &v) != nil {
		return entity.Order{}, false
	}
	var terms entity.Terms
	if v.Terms != nil {
		terms = entity.Terms{URL: v.Terms.URL, Version: v.Terms.Version}
	}
	return entity.Order{PlanID: v.PlanID, Period: keyOf(periodNames, v.Period), Seats: v.Seats, SeatAmount: v.SeatAmount, AgentAmount: v.AgentAmount, TrialDays: v.TrialDays, PlanName: v.PlanName, Refunds: v.Refunds, AddsTax: v.AddsTax, Terms: terms, AgreesToRenew: v.AgreesToRenew, Renewal: v.Renewal, KnowsDeleted: v.KnowsDeleted, Promises: entity.Promises{NewPrice: v.NewPrice, Reminders: v.Reminders}, RemindersShown: v.RemindersShown}, true
}

// BillingToView is what an organization has and can buy, as shown.
func BillingToView(b entity.Billing) view.Billing {
	out := view.Billing{
		Status: statusNames[b.Status], OrganizationID: monoflake.ID(b.OrganizationID).String(), Period: periodNames[b.Period], Seats: b.Seats, ExtraAgents: b.ExtraAgents, People: b.People, Invited: b.Invited, SeatsMost: max(entity.SeatsMost, b.People),
		TrialElsewhere: b.TrialElsewhere,
		TrialUsed:      b.TrialUsed, CanSubscribe: b.CanSubscribe(), HasCustomer: b.CustomerID != "", Billed: !b.BeganAt.IsZero(), Changing: b.Changing, SeatsUnknown: b.SeatsUnknown, Ordered: b.Ordered, Closed: b.Closed, UnknownPrice: b.UnknownPrice,
		PaidUntil: timeToModel(b.PaidUntil), EndsAt: timeToModel(b.EndsAt), EndedAt: timeToModel(b.EndedAt), DeletesAt: timeToModel(b.DeletesAt()), DeletedAt: timeToModel(b.DataDeletedAt()), FreeEndsAt: timeToModel(b.FreeEndsAt), PendingUntil: timeToModel(b.PendingUntil),
		Offers: make([]view.Offer, len(b.Offers)), Renewals: map[string]string{},
	}
	for period, name := range periodNames {
		out.Renewals[name] = entity.Renewal(period)
	}
	if b.Terms != (entity.Terms{}) {
		out.Terms, out.Refunds = &view.Terms{URL: b.Terms.URL, Version: b.Terms.Version}, entity.ToldWith(b.Terms)
	}
	out.British, out.PromotionCodes = b.British, b.PromotionCodes
	if b.ActiveAgents >= 0 {
		out.ActiveAgents = &b.ActiveAgents
	}
	if b.Plan.ID != entity.PlanNone {
		plan := offerToView(b.Plan, b.Allowed)
		out.Plan = &plan
	}
	if out.SeatAmount, out.AgentAmount, out.AddsTax = b.SeatAmount, b.AgentAmount, b.AddsTax; !b.Next.From.IsZero() {
		out.Next = &view.Next{From: b.Next.From, PriceID: b.Next.PriceID, Period: periodNames[b.NextPeriod], Seats: b.Next.Seats, ExtraAgents: b.Next.ExtraAgents}
		if b.NextPlan.ID != entity.PlanNone {
			plan := offerToView(b.NextPlan, b.Allowed)
			out.Next.Plan = &plan
		}
	}
	for i, p := range b.Offers {
		out.Offers[i] = offerToView(p, b.Allowed)
		out.Offers[i].Promises = map[string]view.OfferPromises{}
		for period, name := range periodNames {
			ways := entity.RemindersOf(period, b.Trial(p), b.Reminds)
			out.Offers[i].Promises[name] = view.OfferPromises{Promises: view.Promises(entity.PromisesOf(period, b.Trial(p), b.Reminds)), RemindersBritish: ways.British, RemindersElsewhere: ways.Elsewhere}
		}
	}
	return out
}

func offerToView(p entity.Plan, allowed map[int16]map[string]int64) view.Offer {
	out := view.Offer{
		ID: p.ID, Name: p.Name, Description: p.Description, TrialDays: p.TrialDays, AgentsIncluded: p.AgentsIncluded, AgentsMost: p.AgentsMost,
		SeatMonth: p.SeatMonth, SeatYear: p.SeatYear, AgentMonth: p.AgentMonth, AgentYear: p.AgentYear, Limits: map[string]string{},
	}
	for kind, n := range allowed[p.ID] {
		if out.Limits[kind] = strconv.FormatInt(n, 10); n < 0 {
			out.Limits[kind] = "unlimited"
		}
	}
	return out
}

// CustomerToModel are the columns that say whom Stripe knows s as, saved at
// the time at. It is due to be read at once.
func CustomerToModel(s entity.Subscription, at time.Time) model.Subscription {
	return model.Subscription{
		OrganizationID: s.OrganizationID, UpdatedAt: at, StripeAccount: s.StripeAccount, CustomerID: &s.CustomerID, NextSyncAt: at.Unix(), Readings: s.Readings,
	}
}

// ChangeRequestToEntity is the body of a request about a change, with the quote
// it was shown with, and false for one that is no JSON.
func ChangeRequestToEntity(body []byte) (entity.Change, entity.Quote, bool) {
	var v view.Change
	if json.Unmarshal(body, &v) != nil {
		return entity.Change{}, entity.Quote{}, false
	}
	return entity.Change{PlanID: v.PlanID, Period: keyOf(periodNames, v.Period), Seats: v.Seats, ExtraAgents: v.ExtraAgents},
		entity.Quote{
			AtOnce: v.Quote.AtOnce, Due: entity.Amount{Cents: v.Quote.Due, Taxed: v.Quote.DueTaxed, Total: v.Quote.DueTotal}, At: v.Quote.At,
			Recurring: entity.Amount{Cents: v.Quote.Recurring, Taxed: v.Quote.RecurringTaxed, Total: v.Quote.RecurringTotal}, From: v.Quote.From, Seats: v.Quote.Seats, AgentAmount: v.Quote.AgentAmount, Revision: v.Quote.Revision,
		}, true
}

// WaitingRequestToEntity is the body of a request to take a change back, and
// false for one that is no JSON.
func WaitingRequestToEntity(body []byte) (entity.Waiting, bool) {
	var v view.Waiting
	if json.Unmarshal(body, &v) != nil {
		return entity.Waiting{}, false
	}
	return entity.Waiting{
		PendingUntil: v.PendingUntil,
		Next:         entity.Next{From: v.From, PriceID: v.PriceID, Seats: v.Seats, ExtraAgents: v.ExtraAgents},
	}, true
}

// QuoteToView is what a change costs, as shown.
func QuoteToView(q entity.Quote) view.Quote {
	return view.Quote{
		AtOnce: q.AtOnce, Due: q.Due.Cents, DueTaxed: q.Due.Taxed, DueTotal: q.Due.Total, At: q.At,
		Recurring: q.Recurring.Cents, RecurringTaxed: q.Recurring.Taxed, RecurringTotal: q.Recurring.Total, From: q.From, Seats: q.Seats, People: q.People, Invited: q.Invited, AgentAmount: q.AgentAmount, Revision: q.Revision, Discounted: q.Discounted,
	}
}

// AmountToEntity is an amount of Stripe's as it is worked on.
func AmountToEntity(a service.Amount) entity.Amount { return entity.Amount(a) }

// PayerToEntity is who pays, as Stripe says it, as it is worked on.
func PayerToEntity(p service.Payer) entity.Payer { return entity.Payer(p) }

// PaymentToView is what is paid next, as shown.
func PaymentToView(p entity.Payment) view.Payment {
	return view.Payment{Amount: p.Cents, Taxed: p.Taxed, Currency: p.Currency, OnItsWay: p.OnItsWay, Discounted: p.Discounted}
}

var standingNames = map[entity.Standing]string{
	entity.StandingRuns: "runs", entity.StandingCanceled: "canceled", entity.StandingLate: "late", entity.StandingByHand: "byHand", entity.StandingElsewhere: "elsewhere",
}

// FoundedToView are the subscriptions of what a person founded, as shown.
func FoundedToView(in []entity.Founded) view.Founded {
	out := view.Founded{Subscriptions: make([]view.FoundedSubscription, len(in))}
	for i, f := range in {
		out.Subscriptions[i] = view.FoundedSubscription{
			OrganizationID: monoflake.ID(f.OrganizationID).String(), Name: f.Name, Standing: standingNames[f.Standing],
			Trial: f.Trial, Until: timeToModel(f.Until), Waits: f.Waits, DataDays: f.DataDays,
		}
	}
	return out
}

// CancelFoundedRequestToEntity is the end that was shown, and false for a body
// that is no JSON.
func CancelFoundedRequestToEntity(body []byte) (time.Time, bool) {
	var v view.CancelFounded
	if json.Unmarshal(body, &v) != nil {
		return time.Time{}, false
	}
	return v.Until, true
}

// CanceledFoundedToView is when one ends, as shown.
func CanceledFoundedToView(until time.Time) view.CanceledFounded {
	return view.CanceledFounded{Until: timeToModel(until)}
}
