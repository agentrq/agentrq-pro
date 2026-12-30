// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "time"

// Standing is what whoever founded an organization can do about its
// subscription before they delete it.
type Standing uint8

const (
	// StandingRuns can be cancelled, and goes on until then.
	StandingRuns Standing = iota + 1
	// StandingCanceled is cancelled already, and still works.
	StandingCanceled
	// StandingLate has a payment that did not go through: there is no paid time.
	StandingLate
	// StandingByHand was set up in Stripe itself.
	StandingByHand
	// StandingElsewhere is in another Stripe account than the one that is asked,
	// so the deletion does not end it either.
	StandingElsewhere
)

// Founded is a subscription of an organization that a person founded, which
// ends with it, except for one that is elsewhere.
type Founded struct {
	OrganizationID int64
	Name           string
	Standing       Standing
	// Trial is whether nothing was paid yet.
	Trial bool
	// Until is when it ends if it is cancelled, or was; zero for the others.
	Until time.Time
	// Waits is whether a change waits, which goes when it is cancelled.
	Waits bool
	// DataDays is how many days after an email about the end the data is
	// deleted; 0 for never.
	DataDays int
}
