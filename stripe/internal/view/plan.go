// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package view is the Stripe add-on's part of the API.
package view

import "time"

type (
	// Plan is a plan as an admin reads and writes it. Prices are in cents of
	// a US dollar, 0 for one that is not offered.
	Plan struct {
		ID          int16  `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		// State is "draft", "onSale" or "offSale", and "given" for Free.
		State     string `json:"state"`
		Position  int    `json:"position"`
		TrialDays int    `json:"trialDays"`
		// AgentsIncluded are those each person brings, and AgentsMost how many
		// each may have with the extra ones.
		AgentsIncluded int64 `json:"agentsIncluded"`
		AgentsMost     int64 `json:"agentsMost"`
		SeatMonth      int64 `json:"seatMonth"`
		SeatYear       int64 `json:"seatYear"`
		AgentMonth     int64 `json:"agentMonth"`
		AgentYear      int64 `json:"agentYear"`
		// Revision is sent back with a change, so it is made to what was read.
		Revision int64 `json:"revision"`
		// Warned is how many organizations the admin was told stop working with
		// it, as the first plan on sale. It is only read.
		Warned int64 `json:"warned,omitempty"`
		// Organizations is how many are on it. It is not read.
		Organizations int64 `json:"organizations"`
		// Missing is a plan on sale that has to be saved once more before it
		// can be bought, as after a change of the Stripe account. It is not
		// read.
		Missing bool `json:"missing"`
	}

	// PlansResponse is every plan, how many organizations no admin has decided
	// on, and how many pay a price that was made in Stripe, of no plan here.
	// Reopened are those of the undecided that worked without a plan while the
	// add-on was off, and Waiting those that stop working with the first plan
	// on sale. Canceled is how many have a subscription that ended, and Deletes
	// whether their data is deleted some time after.
	// FreeEndsAt is the first date on which Free ends, for FreeEnding of them
	// or for all.
	PlansResponse struct {
		Plans []Plan `json:"plans"`
		// Lacks is why nobody can subscribe; missing where they can.
		Lacks          string     `json:"lacks,omitempty"`
		Undecided      int64      `json:"undecided"`
		Reopened       int64      `json:"reopened"`
		Waiting        int64      `json:"waiting"`
		UnknownPrice   int64      `json:"unknownPrice"`
		Canceled       int64      `json:"canceled"`
		Deletes        bool       `json:"deletes"`
		FreeEndsAt     *time.Time `json:"freeEndsAt,omitempty"`
		FreeEnding     int64      `json:"freeEnding,omitempty"`
		FreeEndsForAll bool       `json:"freeEndsForAll,omitempty"`
		// FollowUp is whether the admins follow up on those without a subscription.
		FollowUp bool `json:"followUp,omitempty"`
	}

	// DecideResponse is the plans after a decision, and how many organizations
	// it was made on: none where another admin's came first.
	DecideResponse struct {
		PlansResponse
		Decided int `json:"decided"`
	}

	// DecideRequest is what those that no admin has decided on get: Free, or
	// no plan. It has to say which, and for no plan whether a plan was on sale
	// when the admin was asked: only then they stop working at once.
	DecideRequest struct {
		Free    *bool `json:"free"`
		Selling *bool `json:"selling"`
	}

	// Error is why a request was not done.
	Error struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	}

	// ErrorResponse is the answer to one that was not done. Field is the
	// plan's field that is wrong, if one is.
	ErrorResponse struct {
		Error Error  `json:"error"`
		Field string `json:"field,omitempty"`
	}
)
