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

// unixToEntity is a time stored in seconds, 0 for none.
func unixToEntity(s int64) time.Time {
	if s == 0 {
		return time.Time{}
	}
	return time.Unix(s, 0)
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
		OrganizationID: m.OrganizationID, StripeAccount: m.StripeAccount, SubscriptionID: m.SubscriptionID, Status: StatusToEntity(m.Status), British: m.British,
		Seats: m.Seats, ExtraAgents: m.ExtraAgents, TrialUsed: m.TrialUsed,
		PlanID: m.PlanID, PlanSince: timeToEntity(m.PlanSince), PriceID: m.PriceID, AgentPriceID: m.AgentPriceID, UnknownPrice: m.UnknownPrice,
		BeganAt: timeToEntity(m.BeganAt), EndedAt: timeToEntity(m.EndedAt), PaidUntil: timeToEntity(m.PaidUntil), RenewedAt: timeToEntity(m.RenewedAt), EndsAt: timeToEntity(m.EndsAt),
		Next:       entity.Next{From: timeToEntity(m.NextFrom), PlanID: m.NextPlanID, PriceID: m.NextPriceID, Seats: m.NextSeats, ExtraAgents: m.NextExtraAgents},
		FreeEndsAt: timeToEntity(m.FreeEndsAt), FreeTold: toldToEntity[m.FreeTold], FreeToldAt: timeToEntity(m.FreeToldAt), FreeDeletesAt: timeToEntity(m.FreeDeletesAt), FreeDeletesTold: timeToEntity(m.FreeDeletesTold), FreeKept: m.FreeKept, PayableUntil: timeToEntity(m.PayableUntil), CheckoutPlanID: m.CheckoutPlanID, CheckoutSeats: m.CheckoutSeats, CheckoutUserID: m.CheckoutUserID,
		Canceled:     entity.Canceled{EndedAt: timeToEntity(m.CanceledEndedAt), Told: canceledToEntity[m.CanceledTold], DeletesAt: timeToEntity(m.CanceledDeletesAt), WouldDeleteAt: timeToEntity(m.CanceledWouldDeleteAt), ConfirmedAt: timeToEntity(m.CanceledConfirmedAt), WouldWarn: m.CanceledWouldWarn, DueAt: timeToEntity(m.CanceledDueAt), DeletingAt: timeToEntity(m.CanceledDeletingAt), DeletedAt: timeToEntity(m.CanceledDeletedAt), EmptiedAt: timeToEntity(m.CanceledEmptiedAt)},
		PendingUntil: timeToEntity(m.PendingUntil), ChangingUntil: unixToEntity(m.ChangingUntil), SyncedAt: timeToEntity(m.SyncedAt), Readings: m.Readings, Reopened: m.Reopened,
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
		PlanID: s.PlanID, PlanSince: timeToModel(s.PlanSince), PriceID: s.PriceID, AgentPriceID: s.AgentPriceID, UnknownPrice: s.UnknownPrice,
		BeganAt: timeToModel(s.BeganAt), EndedAt: timeToModel(s.EndedAt), PaidUntil: timeToModel(s.PaidUntil), RenewedAt: timeToModel(s.RenewedAt), EndsAt: timeToModel(s.EndsAt),
		NextFrom: timeToModel(s.Next.From), NextPlanID: s.Next.PlanID, NextPriceID: s.Next.PriceID, NextSeats: s.Next.Seats, NextExtraAgents: s.Next.ExtraAgents,
		PayableUntil: timeToModel(s.PayableUntil), CheckoutPlanID: s.CheckoutPlanID, CheckoutSeats: s.CheckoutSeats, CheckoutUserID: s.CheckoutUserID, PendingUntil: timeToModel(s.PendingUntil), SyncedAt: timeToModel(s.SyncedAt), NextSyncAt: next.Unix(), Readings: s.Readings, Reopened: s.Reopened,
	}
}

// RecordToModel is r, made at the time at, which is its end where nobody knows
// of one.
func RecordToModel(r entity.Record, at time.Time) model.Record {
	ended := r.Bought.EndedAt
	if ended.IsZero() {
		ended = at
	}
	return model.Record{
		// In UTC, as SQLite compares times by their text.
		SubscriptionID: r.Bought.ID, CreatedAt: at.UTC(), OrganizationID: r.OrganizationID, StripeAccount: r.StripeAccount, CustomerID: r.CustomerID,
		PlanID: r.Plan.ID, PlanName: r.Plan.Name, PriceID: r.PriceID, Period: periods[r.Period], BeganAt: timeToModel(r.Bought.BeganAt), EndedAt: ended.UTC(), Trial: r.Bought.Trial,
	}
}

// ConsentToModel is what somebody agreed to at the time at.
func ConsentToModel(c entity.Consent, at time.Time) model.Consent {
	return model.Consent{
		CheckoutID: c.CheckoutID, CreatedAt: at, OrganizationID: c.OrganizationID, UserID: c.UserID, TermsURL: c.Terms.URL, TermsVersion: c.Terms.Version, Refunds: c.Refunds, AgreedToRenew: c.AgreesToRenew, Renewal: c.Renewal, NewPrice: c.NewPrice, Reminders: c.Reminders, RemindersShown: c.RemindersShown,
		PlanID: c.PlanID, PlanName: c.PlanName, Period: periods[c.Period], Seats: c.Seats, SeatAmount: c.SeatAmount, AgentAmount: c.AgentAmount, TrialDays: c.TrialDays, AddsTax: c.AddsTax,
	}
}

// ConsentToEntity is who agreed to what.
func ConsentToEntity(m model.Consent) entity.Consent {
	return entity.Consent{CheckoutID: m.CheckoutID, Buyer: entity.Buyer{UserID: m.UserID, OrganizationID: m.OrganizationID}, Order: entity.Order{
		PlanID: m.PlanID, Period: keyOf(periods, m.Period), Seats: m.Seats, SeatAmount: m.SeatAmount, AgentAmount: m.AgentAmount, TrialDays: m.TrialDays, PlanName: m.PlanName, AddsTax: m.AddsTax,
		Terms: entity.Terms{URL: m.TermsURL, Version: m.TermsVersion}, Refunds: m.Refunds, AgreesToRenew: m.AgreedToRenew, Renewal: m.Renewal, Promises: entity.Promises{NewPrice: m.NewPrice, Reminders: m.Reminders}, RemindersShown: m.RemindersShown,
	}}
}

var noticeKinds = map[entity.NoticeKind]model.NoticeKind{entity.NoticeTrialEnds: model.NoticeTrialEnds, entity.NoticeRenews: model.NoticeRenews, entity.NoticeCanceled: model.NoticeCanceled,
	entity.NoticeCoolingOff: model.NoticeCoolingOff, entity.NoticeReminds: model.NoticeReminds, entity.NoticeBegun: model.NoticeBegun}

// NoticeKindToModel is k as it is stored.
func NoticeKindToModel(k entity.NoticeKind) model.NoticeKind { return noticeKinds[k] }

// NoticeToModel is the claim of an email of the kind k about the time about.
func NoticeToModel(organizationID int64, k entity.NoticeKind, about, claimed time.Time) model.Notice {
	return model.Notice{OrganizationID: organizationID, Kind: noticeKinds[k], About: about.UTC(), ClaimedUntil: claimed.Unix()}
}

// TrialToModel is the trial that userID had, as of the time at.
func TrialToModel(userID int64, at time.Time) model.Trial {
	return model.Trial{UserID: userID, CreatedAt: at}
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
		out[i] = entity.Bought{
			ID: s.ID, Status: bought[s.Status], Items: paidToEntity(s.Items), Trial: s.Trial,
			BeganAt: s.BeganAt, EndedAt: s.EndedAt, PaidFrom: s.PaidFrom, PaidUntil: s.PaidUntil, EndsAt: s.EndsAt, TrialEnded: s.TrialEnded, Managed: s.Managed, Discounted: s.Discounted, Currency: s.Currency, OnItsWay: s.OnItsWay, Over: s.Over, Owes: s.Owes,
			ScheduleID: s.ScheduleID, ScheduleMade: s.ScheduleMade, Ours: s.Ours, Next: paidToEntity(s.Next), NextFrom: s.NextFrom,
			PendingUntil: s.PendingUntil, InvoiceID: s.InvoiceID,
		}
		if s.Refused {
			// As one that was never paid for: only that it was a trial counts.
			out[i].Status, out[i].Over = entity.StatusNone, true
		}
	}
	return out
}

func paidToEntity(items []service.Item) []entity.Paid {
	out := make([]entity.Paid, len(items))
	for i, item := range items {
		out[i] = entity.Paid{ItemID: item.ID, PriceID: item.PriceID, Quantity: item.Quantity}
	}
	return out
}

// PaidToService are the items that a subscription is to have.
func PaidToService(paid []entity.Paid) []service.Item {
	out := make([]service.Item, len(paid))
	for i, p := range paid {
		out[i] = service.Item{ID: p.ItemID, PriceID: p.PriceID, Quantity: p.Quantity, WasPriceID: p.WasPriceID}
	}
	return out
}

// PricesToEntity are stored prices, by Stripe's id.
func PricesToEntity(prices []model.Price) map[string]entity.Price {
	out := make(map[string]entity.Price, len(prices))
	for _, p := range prices {
		out[p.ID] = PriceToEntity(p)
	}
	return out
}

// NewToModel are new rows for the organizations ids, which stand at status
// with plan, made at the time at.
func NewToModel(ids []int64, status entity.Status, plan int16, at time.Time) []model.Subscription {
	out := make([]model.Subscription, len(ids))
	for i, id := range ids {
		out[i] = model.Subscription{OrganizationID: id, CreatedAt: at, UpdatedAt: at, Status: StatusToModel(status), PlanID: plan}
		if plan != entity.PlanNone {
			out[i].PlanSince = &at
		}
	}
	return out
}
