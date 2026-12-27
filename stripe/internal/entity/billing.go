// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

// Buyer is a signed-in person and the organization they work in.
type Buyer struct {
	OrganizationID, UserID int64
	// Email is where Stripe sends the receipts.
	Email string
}

// Order is what they want to subscribe to.
type Order struct {
	PlanID int16
	Period Period
	// Seats are the people to pay for. Never fewer than are in the
	// organization: 0 is as many.
	Seats int64
}

// Billing is what an organization has and can buy.
type Billing struct {
	Subscription
	// Plan is the plan they have, or had, and Period how often it is paid;
	// both zero for none.
	Plan   Plan
	Period Period
	// Offers are the plans they can subscribe to.
	Offers []Plan
}

// CanSubscribe is whether an organization that stands so can buy a plan: it
// has none that runs, or that waits for a payment.
func (s Subscription) CanSubscribe() bool {
	switch s.Status {
	case StatusNone, StatusFree, StatusFreeEnded, StatusEnded:
		return !s.UnknownPrice
	}
	return false
}
