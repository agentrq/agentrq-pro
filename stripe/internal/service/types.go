// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import "time"

// Status is what Stripe says of a subscription.
type Status uint8

const (
	// StatusOther is one that this release does not know.
	StatusOther Status = iota
	// StatusNotBegun is one whose first payment never came.
	StatusNotBegun
	StatusTrialing
	StatusActive
	StatusPastDue
	// StatusUnpaid is one Stripe no longer collects for, unpaid or paused.
	StatusUnpaid
	StatusEnded
)

// Subscription is one of a customer's.
type Subscription struct {
	ID     string
	Status Status
	// Items are what is paid for.
	Items []Item
	// Trial is whether it began with one.
	Trial bool
	// EndedAt is when it ended; zero where Stripe names no time.
	EndedAt time.Time
	// Over is whether it can never run again.
	Over bool
	// PaidUntil is when the next payment is due, or the trial ends, and EndsAt
	// when it ends because somebody cancelled it; zero for never.
	PaidUntil, EndsAt time.Time
	// InvoiceID is what has to be paid for one to begin; "" for any other.
	InvoiceID string
}

// Item is a price that is paid, and how often. PriceID is empty for one that
// Stripe names no price for.
type Item struct {
	PriceID  string
	Quantity int64
}

// Product is what prices are for.
type Product struct {
	// ID is chosen by who asks, so that a product is made once.
	ID string
	// Name and Description are on Stripe's pages and on the invoices.
	Name, Description string
	// Unit is what one of it is called there, as "agent".
	Unit string
}

// Price is what one of a product costs, for a month or a year.
type Price struct {
	ProductID string
	Yearly    bool
	// Amount is in cents of a US dollar.
	Amount int64
}

// Customer is an organization, as Stripe is told of it.
type Customer struct {
	OrganizationID int64
	// Email is where Stripe sends receipts.
	Email string
}

// Checkout is what is bought on a page of Stripe's.
type Checkout struct {
	CustomerID string
	Items      []Item
	// TrialDays is how long nothing is paid; 0 for no trial.
	TrialDays int
	// Managed is whether Stripe is the seller, with Managed Payments.
	Managed bool
	// DoneURL is where they come back to after it, and BackURL without it.
	DoneURL, BackURL string
	ExpiresAt        time.Time
}

// CheckoutPage is a page of Stripe's to subscribe on.
type CheckoutPage struct{ ID, URL string }

type err string

func (e err) Error() string { return string(e) }

// Is has ErrAway be an ErrNoAnswer too, and ErrOtherAccount both.
func (e err) Is(other error) bool {
	return e == ErrAway && other == ErrNoAnswer || e == ErrOtherAccount && (other == ErrAway || other == ErrNoAnswer)
}

const (
	// ErrForged is a webhook that Stripe did not sign, or not for this key.
	ErrForged err = "not a webhook of this Stripe account"
	// ErrNoAnswer is Stripe not answering, or not clearly. Never take it for
	// "ended".
	ErrNoAnswer err = "it is not clear"
	// ErrAway is the ErrNoAnswer that says nothing of who was asked about:
	// Stripe could not be asked, and the next one would fare the same.
	ErrAway err = "it could not be asked"
	// ErrOtherAccount is an ErrAway for a key of another account than the one
	// that is set: it knows none of the customers.
	ErrOtherAccount err = "the key is of another Stripe account than the one that is set"
	// ErrReplaced is a checkout that a newer one took the place of.
	ErrReplaced err = "a newer checkout was opened"
	// ErrNoKey is no secret key.
	ErrNoKey err = "there is no key"
	// ErrLiveKey is a live key where only a sandbox's is allowed.
	ErrLiveKey err = "it is a live key, which charges real money"
	// ErrNoAccount is no id of the account the key is of.
	ErrNoAccount err = "there is no id of the account"
	// ErrNotAKey is a text that is no secret key of Stripe's.
	ErrNotAKey err = "it is not a secret key"
	// ErrRefused is a key that Stripe does not take, or not for this.
	ErrRefused err = "Stripe refused the key"
	// ErrGone is a customer that Stripe does not know: nothing of it runs.
	ErrGone err = "Stripe knows no such customer"
)
