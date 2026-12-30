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
	// BeganAt is when it began, with its trial if it had one, and EndedAt when
	// it ended; zero where Stripe names no time.
	BeganAt, EndedAt time.Time
	// Over is whether it can never run again.
	Over bool
	// Owes is whether its newest invoice is still open, also once it is over.
	Owes bool
	// Refused is one that was cancelled here as never to have been.
	Refused bool
	// PaidUntil is when the next payment is due, or the trial ends, PaidFrom
	// when that period or the trial began, and EndsAt when it ends because
	// somebody cancelled it; zero for never.
	PaidFrom, PaidUntil, EndsAt time.Time
	// Managed is whether Stripe is its seller, which stays so for all time.
	Managed bool
	// Discounted is whether there is a discount on it now.
	Discounted bool
	// Currency is another one than the prices are in, such as "GBP", that Stripe
	// turns each payment into; "" for none.
	Currency string
	// OnItsWay is whether it runs and its newest invoice is not paid yet: a
	// payment from a bank account takes days, and can still fail.
	OnItsWay bool
	// TrialEnded is when the trial ends, or ended; zero without one.
	TrialEnded time.Time
	// ScheduleID is the plan that Stripe has for its changes to come; "" for
	// none, and ScheduleMade when it was made. Next are the items from
	// NextFrom on; NextFrom is zero for none. Ours is whether nothing of
	// anybody else's is lost with the schedule: it was made here, or has
	// nothing to come.
	ScheduleID   string
	ScheduleMade time.Time
	Ours         bool
	Next         []Item
	NextFrom     time.Time
	// PendingUntil is until when a change waits for its payment; zero for none
	// that waits. InvoiceID is what has to be paid for it, or for the
	// subscription to begin; "" for neither.
	PendingUntil time.Time
	InvoiceID    string
}

// Item is a price that is paid, and how often. PriceID is empty for one that
// Stripe names no price for.
type Item struct {
	// ID is Stripe's of an item that is there; "" for one to add.
	ID       string
	PriceID  string
	Quantity int64
	// WasPriceID is the price that a change has it in the place of; "" for
	// none.
	WasPriceID string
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

// Amount is what is paid, in cents of a US dollar, without the tax, and whether
// Stripe adds one to it.
type Amount struct {
	Cents int64
	Taxed bool
	// Total is what is charged, with the tax: to tell one amount from another,
	// and shown only where the law asks for it.
	Total int64
	// Until is when the time ends that a next payment is for; zero for any
	// other amount.
	Until time.Time
}

// Ordered is the page that a subscription was bought on: its id, and whether all
// is done there. It is not while the first payment is still on its way. Discounted
// is whether a discount was given on it, which may be used up since.
type Ordered struct {
	CheckoutID string
	Discounted bool
	Done       bool
}

// Payer is who pays a subscription: the countries, two letters each, that they
// gave an address in, that of their newest invoice, of what they pay with and
// their own, or else that of their card and of an older invoice; none for unknown. Paid is what they paid
// at PaidAt for the period that runs, with the tax, and Taxed whether there was
// any; PaidAt is zero if they have not paid.
type Payer struct {
	Countries []string
	Paid      int64
	Taxed     bool
	PaidAt    time.Time
}

// Price is what one of a product costs, for a month or a year.
type Price struct {
	ProductID string
	Yearly    bool
	// Amount is in cents of a US dollar.
	Amount int64
	// AgentAmount is what an extra agent costs who buys at this price; 0 for
	// none. It makes this another price, and nobody pays it.
	AgentAmount int64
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
	// PromotionCodes has the page take a code that was made in Stripe.
	PromotionCodes bool
	// Managed is whether Stripe is the seller, with Managed Payments.
	Managed bool
	// DoneURL is where they come back to after it, and BackURL without it.
	DoneURL, BackURL string
	ExpiresAt        time.Time
}

// Change is what a subscription becomes: all its items as they are to be. One
// that is there and has none any more goes.
type Change struct {
	SubscriptionID string
	Items          []Item
	// At is the moment that the rest of the paid period is reckoned from. The
	// same At costs the same.
	At time.Time
	// From is when the paid period ends, which a change for later counts from.
	From time.Time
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
	// ErrUnsure is beside an ErrNoAnswer where what was asked for may have been
	// done all the same.
	ErrUnsure err = "it may have been done"
	// ErrMoved is a change for later, once the paid period ends at another time
	// than was thought, and ErrEnds one of a subscription that ends then.
	ErrMoved err = "the paid period ends at another time"
	ErrEnds  err = "the subscription ends with the paid period"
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
