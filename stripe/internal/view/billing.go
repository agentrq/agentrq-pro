// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package view

import "time"

// Order is the request for a checkout. Period is "month" or "year". SeatAmount,
// in cents of a US dollar for a person, and TrialDays are as they were shown:
// nothing is sold for anything else.
type Order struct {
	PlanID     int16  `json:"planId"`
	Period     string `json:"period"`
	Seats      int64  `json:"seats"`
	SeatAmount int64  `json:"seatAmount"`
	TrialDays  int    `json:"trialDays"`
}

// Page is the address of a page of Stripe's.
type Page struct {
	URL string `json:"url"`
}

// Billing is what an organization has and can buy. Status is "undecided",
// "none", "free", "freeEnded", "trial", "active", "pastDue", "unpaid" or
// "ended". Amounts are in cents of a US dollar.
type Billing struct {
	Status       string     `json:"status"`
	Plan         *Offer     `json:"plan"`
	Period       string     `json:"period,omitempty"`
	Seats        int64      `json:"seats"`
	ExtraAgents  int64      `json:"extraAgents"`
	People       int64      `json:"people"`
	TrialUsed    bool       `json:"trialUsed"`
	CanSubscribe bool       `json:"canSubscribe"`
	HasCustomer  bool       `json:"hasCustomer"`
	PaidUntil    *time.Time `json:"paidUntil,omitempty"`
	EndsAt       *time.Time `json:"endsAt,omitempty"`
	EndedAt      *time.Time `json:"endedAt,omitempty"`
	FreeEndsAt   *time.Time `json:"freeEndsAt,omitempty"`
	Offers       []Offer    `json:"offers"`
}

// Offer is a plan as whoever buys it sees it.
type Offer struct {
	ID             int16  `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	TrialDays      int    `json:"trialDays"`
	AgentsIncluded int64  `json:"agentsIncluded"`
	AgentsMost     int64  `json:"agentsMost"`
	SeatMonth      int64  `json:"seatMonth"`
	SeatYear       int64  `json:"seatYear"`
	AgentMonth     int64  `json:"agentMonth"`
	AgentYear      int64  `json:"agentYear"`
}
