// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package entity is what the Stripe add-on works on.
package entity

import "time"

// Status is where an organization stands.
type Status uint8

const (
	// StatusUnknown is an organization no admin has decided on: it was there
	// before the add-on was turned on. It is never closed.
	StatusUnknown Status = iota
	// StatusNone has bought nothing yet.
	StatusNone
	// StatusFree is an organization an admin gave the Free plan.
	StatusFree
	StatusTrial
	StatusActive
	// StatusPastDue is a payment that failed and that Stripe tries again.
	StatusPastDue
	// StatusUnpaid is a subscription that Stripe no longer collects for, and
	// has not ended either.
	StatusUnpaid
	// StatusEnded is a subscription that Stripe said has ended: the
	// organization is canceled.
	StatusEnded
	// StatusFreeEnded is an organization whose Free plan an admin ended. It is
	// no subscription that ended: its data is deleted only on a date that an
	// admin set for it.
	StatusFreeEnded
)

// Subscription is what an organization bought, as last read from Stripe.
type Subscription struct {
	OrganizationID int64
	// StripeAccount is the account in Stripe, sandbox or live, that the
	// customer is of; empty before a checkout.
	StripeAccount string
	// British is whether whoever paid lives in the United Kingdom; nil while
	// Stripe did not say.
	British *bool
	// CustomerID and SubscriptionID are Stripe's; empty before a checkout.
	CustomerID     string
	SubscriptionID string
	Status         Status
	// PlanID is the plan they have, or had; PlanNone for none. PriceID is
	// Stripe's price for a person that it was bought at.
	PlanID  int16
	PriceID string
	// PlanSince is from when on they have the plan; zero for none.
	PlanSince time.Time
	// AgentPriceID is the same for an extra agent; "" for none.
	AgentPriceID string
	// UnknownPrice is a subscription in Stripe that is of no plan here: all
	// else is what was known before.
	UnknownPrice bool
	// Seats are the people paid for, and ExtraAgents the agents on top.
	Seats       int64
	ExtraAgents int64
	// TrialUsed is whether the organization had its one trial.
	TrialUsed bool
	// BeganAt is when the subscription began, with its trial if it had one, and
	// EndedAt when Stripe ended it; zero while it runs.
	BeganAt, EndedAt time.Time
	// PaidUntil is when the next payment is due, or the trial ends, and EndsAt
	// when it ends as somebody cancelled it; zero for never.
	PaidUntil, EndsAt time.Time
	// RenewedAt is when the last payment was due that a buyer can take back for
	// some days by the law of some countries: the first after a trial, and each
	// for another year. Zero for none so far.
	RenewedAt time.Time
	// Next is what it becomes once the paid period is over; Next.From is zero
	// when it stays as it is.
	Next Next
	// ChangingUntil is until when a change that is being made has the
	// subscription to itself; it may be over.
	ChangingUntil time.Time
	// PendingUntil is until when a change waits for its payment on Stripe's
	// page, after which it is not made; zero for none.
	PendingUntil time.Time
	// FreeEndsAt is when an admin has the Free plan end; zero for never.
	FreeEndsAt time.Time
	// FreeTold is the last email that the admins got about it, and FreeToldAt
	// when the first went; zero for none.
	FreeTold   Told
	FreeToldAt time.Time
	// FreeDeletesAt is when an admin has the data be deleted after the end of
	// the Free plan, zero for never, and FreeDeletesTold the date that the
	// organization's admins were told while they had the plan.
	FreeDeletesAt, FreeDeletesTold time.Time
	// FreeKept is one that an admin exempted from the end of the Free plan. Its
	// data is never deleted.
	FreeKept bool
	// Canceled is what becomes of its data once the subscription, or the Free
	// plan, ended.
	Canceled Canceled
	// PayableUntil is until when the last checkout made can be paid: Stripe is
	// asked again right after. Zero for none.
	PayableUntil time.Time
	// CheckoutPlanID is the plan that checkout is for, until Stripe was asked
	// after it: somebody may have paid that nobody here knows of. PlanNone from
	// then on.
	CheckoutPlanID int16
	// CheckoutSeats are the seats that checkout is for.
	CheckoutSeats int64
	// CheckoutUserID is who has a trial if that checkout is paid; 0 for nobody.
	CheckoutUserID int64
	// Unfinished is a subscription to a plan of ours whose first payment did
	// not go through and still can. It is not stored.
	Unfinished Unfinished
	// SyncedAt is when Stripe was last asked; zero for never.
	SyncedAt time.Time
	// Readings counts what was saved: one that began before the last is
	// told by it.
	Readings int64
	// Reopened is one without a plan that could work while the add-on was off.
	// It goes on until an admin decides on it.
	Reopened bool
}

// Unfinished is a subscription to so many Seats of a plan that begins once the
// invoice InvoiceID is paid; empty for none.
type Unfinished struct {
	SubscriptionID, InvoiceID string
	PlanID                    int16
	Seats                     int64
}

// Payer is who pays a subscription: the countries that they gave an address in,
// two letters each, or that of their card; none for unknown. Paid is what they
// paid at PaidAt for the period that runs, with the tax; PaidAt is zero if they
// have not.
type Payer struct {
	Countries []string
	Paid      int64
	Taxed     bool
	PaidAt    time.Time
}

// Bought is one of a customer's subscriptions, as Stripe has it.
type Bought struct {
	ID string
	// Status is StatusNone for one whose first payment never came, and
	// StatusUnknown for one that Stripe says something new of.
	Status Status
	Items  []Paid
	// Trial is whether it began with one.
	Trial bool
	// BeganAt is when it began, and EndedAt when it ended; zero for one that
	// has not.
	BeganAt, EndedAt time.Time
	// PaidUntil and EndsAt are as a Subscription has them, and PaidFrom is
	// when the period that ends at PaidUntil began.
	PaidFrom, PaidUntil, EndsAt time.Time
	// Managed is whether Stripe is its seller, whatever the setting is now.
	Managed bool
	// Discounted is whether there is a discount on it now.
	Discounted bool
	// Currency is another one than US dollars, such as "GBP", that Stripe turns
	// each payment into at the rate of that day; "" for none.
	Currency string
	// OnItsWay is whether its newest payment has not arrived, and can still
	// fail.
	OnItsWay bool
	// TrialEnded is when its trial ends, or ended; zero without one.
	TrialEnded time.Time
	// Over is whether it can never run again, and OthersOpen whether another
	// one of the same customer still can, at whatever price.
	Over, OthersOpen bool
	// ScheduleID is Stripe's of its changes to come, made at ScheduleMade, and
	// Next what is paid from NextFrom on; NextFrom is zero for no change. Ours
	// is whether nothing that was set up in Stripe by hand is lost with the
	// schedule.
	ScheduleID   string
	ScheduleMade time.Time
	Ours         bool
	Next         []Paid
	NextFrom     time.Time
	// PendingUntil is as a Subscription has it, and InvoiceID what is to be
	// paid for that change, or for the subscription to begin.
	PendingUntil time.Time
	InvoiceID    string
}

// Record is what stays of a subscription once nobody can ask for it any more:
// of whose customer in which account of Stripe it was, and what for. The plan
// is PlanNone and Period 0 where that is not known.
type Record struct {
	Bought         Bought
	OrganizationID int64
	StripeAccount  string
	CustomerID     string
	Plan           Plan
	PriceID        string
	Period         Period
}

// Next is what a subscription becomes at a time to come. PlanID is PlanNone for
// one that was not planned here.
type Next struct {
	From               time.Time
	PlanID             int16
	PriceID            string
	Seats, ExtraAgents int64
}

// Paid is a price that is paid, and how often.
type Paid struct {
	// ItemID is Stripe's of the item in its subscription.
	ItemID   string
	PriceID  string
	Quantity int64
	// WasPriceID is the price that a change has it in the place of.
	WasPriceID string
}

// Webhook is a request that says it is Stripe's: its body as it was sent, and
// its signature.
type Webhook struct {
	Body      []byte
	Signature string
}

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrNotFound is an organization with no row, or a customer of nobody's.
	ErrNotFound err = "not found"
	// ErrForged is a webhook that Stripe did not sign, or not for this server.
	ErrForged err = "not a webhook from Stripe"
	// ErrNoAnswer is Stripe not answering, or not clearly: nothing changes.
	ErrNoAnswer err = "no clear answer from Stripe"
	// ErrBusy is a subscription that others keep saving.
	ErrBusy err = "the subscription is being read by others"
	// ErrNotAdmin is somebody who may not buy for the organization; NotAdminError
	// says who may.
	ErrNotAdmin err = "Only an admin of the organization can see and change its plan."
	// ErrUndecided is an organization no admin has decided on: it needs no
	// plan yet.
	ErrUndecided err = "This organization needs no plan yet."
	// ErrHasPlan is one that subscribed already.
	ErrHasPlan err = "This organization already has a subscription. Reload to see it."
	// ErrNotOffered is a plan, or a period of it, that nobody can buy now.
	ErrNotOffered err = "This plan is not on sale any more. Reload to see the plans."
	// ErrNoSubscription is an organization with nothing to change.
	ErrNoSubscription err = "There is no subscription to change. Reload to see the plans."
	// ErrPayFirst is a change while a payment is open.
	ErrPayFirst err = "The last payment did not go through. Pay it first, under Manage subscription."
	// ErrUnclear is a change that Stripe may have made.
	ErrUnclear err = "Stripe did not answer in time, and the change may have been made. Look here again in a few minutes before you try again."
	// ErrNotTaken is a change that Stripe refused.
	ErrNotTaken err = "Stripe did not accept this change. Nothing changed, and nothing was charged."
	// ErrCancelUnclear is a subscription that Stripe may have cancelled.
	ErrCancelUnclear err = "Stripe did not answer in time, and the subscription may be cancelled. Look here again in a few minutes before you try again."
	// ErrOnlyTakenBack is one that goes on, maybe without the change that waited.
	ErrOnlyTakenBack err = "Stripe did not answer, so the subscription is not cancelled. The change that was planned may be taken back already. Try again."
	// ErrOtherDate is one that would not end when the person was told.
	ErrOtherDate err = "The subscription was renewed or changed meanwhile, so it would end on another day. Nothing was cancelled; look at the date and try again."
	// ErrNotFounded is an organization that is not theirs.
	ErrNotFounded err = "There is no such organization of yours."
	// ErrChanging is a change while another one is being made.
	ErrChanging err = "This subscription is still being changed. Look at it again in a few minutes."
	// ErrEnding is a change of a subscription that was cancelled.
	ErrEnding err = "The subscription is cancelled. Renew it first, under Manage subscription."
	// ErrPlanned is a change while another waits.
	ErrPlanned err = "A change is planned already. Take it back first."
	// ErrNothingWaits is no change that could be taken back.
	ErrNothingWaits err = "No change is waiting any more: it was made, or taken back already."
	// ErrNotShown is another change to take back than the one that was shown.
	ErrNotShown err = "Another change is waiting by now. Look at it before you take it back."
	// ErrNotOurs is a subscription that was made or changed in Stripe.
	ErrNotOurs err = "This subscription was changed in Stripe and cannot be changed here."
	// ErrSame is a change that changes nothing.
	ErrSame err = "This is what you have."
	// ErrAmount is an order or a change that costs something else than what was shown.
	ErrAmount err = "The plan or its price changed meanwhile. Nothing was charged; look at it again."
	// ErrOldPage is an order from a page of an earlier release.
	ErrOldPage err = "This page is from before an update. Load it again. Nothing was charged."
	// ErrDeleted is an order of somebody who was not shown that the data of
	// their organization is gone.
	ErrDeleted err = "The data of this organization was deleted. Load this page again to see it. Nothing was charged."
	// ErrDeleting is an order while the data of an organization with several
	// accounts is being deleted, one after the other.
	ErrDeleting err = "The data of this organization is being deleted. Try again later. Nothing was charged."
	// ErrEmptying is an organization that cannot get Free any more, as a part of
	// its data is deleted already.
	ErrEmptying err = "The data of this organization is being deleted right now. Try again in an hour."
	// ErrNotAgreed is an order without the consent that it needs.
	ErrNotAgreed err = "Agree to the terms and to the renewal first. If you see no boxes for them, load this page again. Nothing was charged."
	// ErrElsewhere is one that may have paid in another Stripe account.
	ErrElsewhere err = "It is not certain whether a payment that was begun earlier went through. Ask the admin of this server to look at it in Stripe, so that you do not pay twice."
	// ErrNoCustomer is an organization that never bought anything.
	ErrNoCustomer err = "There is no subscription to manage yet."
	// ErrRefused is Stripe refusing the key, or its right to do a thing.
	ErrRefused err = "Stripe refused the key: it needs write access to Products and Prices. Nothing was saved."
	// ErrNotSaved is a plan that Stripe gave no clear answer for.
	ErrNotSaved err = "Stripe did not answer. Nothing was saved; try again."
	// ErrNoPlan is a plan that is not there.
	ErrNoPlan err = "There is no such plan."
	// ErrOtherwise is a decision whose consequence is no longer what the admin
	// was told, and ErrStops a plan that stops more than they were told.
	ErrOtherwise err = "Someone else changed what is on sale meanwhile, so this has another effect now. Nothing was changed."
	ErrStops     err = "More organizations would stop working with this plan on sale than this page said. Reload to see how many. Nothing was saved."
	// ErrChanged is a plan that somebody else saved since it was read.
	ErrChanged err = "Changed by someone else: reload to see it. Nothing was saved."
	// ErrInUse is a plan that cannot be deleted.
	ErrInUse err = "Organizations have, had or are about to buy this plan. Take it off sale instead."
	// ErrFreeStays is Free, which cannot be deleted.
	ErrFreeStays err = "Free cannot be deleted."
)
