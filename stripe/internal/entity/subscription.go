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
	// StatusEnded is a subscription that Stripe said has ended.
	StatusEnded
	// StatusFreeEnded is an organization whose Free plan an admin ended. It
	// is no subscription that ended: its data is never deleted for it.
	StatusFreeEnded
)

// Subscription is what an organization bought, as last read from Stripe.
type Subscription struct {
	OrganizationID int64
	// StripeAccount is the account in Stripe, sandbox or live, that the
	// customer is of; empty before a checkout.
	StripeAccount string
	// CustomerID and SubscriptionID are Stripe's; empty before a checkout.
	CustomerID     string
	SubscriptionID string
	Status         Status
	// PlanID is the plan they have, or had; PlanNone for none. PriceID is
	// Stripe's price for a person that it was bought at.
	PlanID  int16
	PriceID string
	// UnknownPrice is a subscription in Stripe that is of no plan here: all
	// else is what was known before.
	UnknownPrice bool
	// Seats are the people paid for, and ExtraAgents the agents on top.
	Seats       int64
	ExtraAgents int64
	// TrialUsed is whether the organization had its one trial.
	TrialUsed bool
	// EndedAt is when Stripe ended the subscription; zero while it runs.
	EndedAt time.Time
	// FreeEndsAt is when an admin has the Free plan end; zero for never.
	FreeEndsAt time.Time
	// SyncedAt is when Stripe was last asked; zero for never.
	SyncedAt time.Time
	// Readings counts what was saved: one that began before the last is
	// told by it.
	Readings int64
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
	// EndedAt is when it ended; zero for one that has not.
	EndedAt time.Time
}

// Paid is a price that is paid, and how often.
type Paid struct {
	PriceID  string
	Quantity int64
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
	// ErrRefused is Stripe refusing the key, or its right to do a thing.
	ErrRefused err = "Stripe refused the key: it needs write access to Products and Prices. Nothing was saved."
	// ErrNotSaved is a plan that Stripe gave no clear answer for.
	ErrNotSaved err = "Stripe did not answer. Nothing was saved; try again."
	// ErrNoPlan is a plan that is not there.
	ErrNoPlan err = "There is no such plan."
	// ErrChanged is a plan that somebody else saved since it was read.
	ErrChanged err = "Changed by someone else: reload to see it. Nothing was saved."
	// ErrInUse is a plan that cannot be deleted.
	ErrInUse err = "Organizations have or had this plan. Take it off sale instead."
	// ErrFreeStays is Free, which cannot be deleted.
	ErrFreeStays err = "Free cannot be deleted."
)
