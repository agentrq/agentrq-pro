// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package service

import "time"

// Status is what Stripe says of a subscription.
type Status uint8

const (
	// StatusNothing is a customer who never had a subscription that began.
	StatusNothing Status = iota
	StatusTrialing
	StatusActive
	StatusPastDue
	// StatusUnpaid is one Stripe no longer collects for, unpaid or paused.
	StatusUnpaid
	StatusEnded
)

// Subscription is the one of a customer's subscriptions that counts.
type Subscription struct {
	ID     string
	Status Status
	// Items are what is paid for.
	Items []Item
	// TrialUsed is whether any of the customer's began with a trial.
	TrialUsed bool
	// EndedAt is when it ended; zero for one that has not.
	EndedAt time.Time
}

// Item is a price that is paid, and how often. PriceID is empty for one that
// Stripe names no price for.
type Item struct {
	PriceID  string
	Quantity int64
}

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrForged is a webhook that Stripe did not sign, or not for this key.
	ErrForged err = "not a webhook of this Stripe account"
	// ErrNoAnswer is Stripe not answering, or not clearly. Never take it for
	// "ended".
	ErrNoAnswer err = "no clear answer from Stripe"
	// ErrNoKey is no secret key.
	ErrNoKey err = "there is no key"
	// ErrLiveKey is a live key where only a sandbox's is allowed.
	ErrLiveKey err = "it is a live key, which charges real money"
	// ErrNotAKey is a text that is no secret key of Stripe's.
	ErrNotAKey err = "it is not a secret key"
)
