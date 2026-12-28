// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"errors"
	"time"
)

// Told is the last email that an organization's admins got about the end of
// their Free plan.
type Told uint8

const (
	ToldNothing Told = iota
	// ToldFirst went as soon as the date was set, and ToldWeek and ToldDay so
	// long before it.
	ToldFirst
	ToldWeek
	ToldDay
	// ToldEarlier is of another date than the one there is now, or of one
	// while there is none any more.
	ToldEarlier
	// ToldNobody is of a date that no admin could be told of so far.
	ToldNobody
)

// EndFree has the Free plan of organizations end.
type EndFree struct {
	// EndsAt is when; zero takes a date back.
	EndsAt time.Time
	// OrganizationID is the one it is for; 0 for all, or, with Was, for those
	// that end then.
	OrganizationID int64
	Was            time.Time
}

// FreePlan is what an admin sees of the end of the Free plan.
type FreePlan struct {
	// Organizations is how many have it.
	Organizations int64
	// Endings are the dates that are set, the first one first.
	Endings []FreeEnding
	// Mail is whether the server sends email.
	Mail bool
}

// FreeEnding is how many organizations have their Free plan end at EndsAt, and
// how many of them no email told so far.
type FreeEnding struct {
	EndsAt                time.Time
	Organizations, Untold int64
}

// FreeOrganization is one that has the Free plan; EndsAt is zero while it
// keeps it.
type FreeOrganization struct {
	ID     int64
	Name   string
	EndsAt time.Time
}

// ErrNoAddress is somebody who has no email address.
var ErrNoAddress = errors.New("no email address")

// ErrNobody is an email address of no account.
var ErrNobody = errors.New("nobody here has this email address")
