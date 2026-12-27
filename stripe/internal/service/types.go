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
	// ErrNoAccount is no id of the account the key is of.
	ErrNoAccount err = "there is no id of the account"
	// ErrNotAKey is a text that is no secret key of Stripe's.
	ErrNotAKey err = "it is not a secret key"
)
