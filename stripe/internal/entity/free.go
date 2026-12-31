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
	// EndsAt is when; zero takes a date back. DeletesAt is when the data of who
	// has no plan by then is deleted; zero for never.
	EndsAt, DeletesAt time.Time
	// OrganizationID is the one it is for; 0 for all, or, with Was, for those
	// that end then and have their data deleted at WasDeletes.
	OrganizationID  int64
	Was, WasDeletes time.Time
}

// DeleteFree has the data be deleted at DeletesAt, zero for never, of the
// organizations whose Free plan has ended and that have Was as the date for it,
// zero for none.
type DeleteFree struct{ DeletesAt, Was time.Time }

// KeepFree exempts an organization from the end of the Free plan and from the
// deletion after it, and gives it the plan if it has none. Without Keep it is
// exempt no more.
type KeepFree struct {
	OrganizationID int64
	Keep           bool
}

// FreePlan is what an admin sees of the end of the Free plan.
type FreePlan struct {
	// Organizations is how many have it and are not exempt, and Kept how many
	// are.
	Organizations, Kept int64
	// Endings are the dates that are set, the first one first.
	Endings []FreeEnding
	// Ended are those whose plan has ended, by the date on which their data is
	// deleted, and Deleted is how many had it deleted.
	Ended   []FreeEnding
	Deleted int64
	// Mail is whether the server sends email, and Selling whether anybody could
	// choose a plan: without either nothing is deleted.
	Mail, Selling bool
}

// FreeEnding is how many organizations have their Free plan end at EndsAt, zero
// for those where it has, and their data deleted at DeletesAt, zero for never.
// Untold is how many of them no email told so far.
type FreeEnding struct {
	EndsAt, DeletesAt     time.Time
	Organizations, Untold int64
}

// FreeOrganization is one that has the Free plan, had it or can get it. EndsAt
// and DeletesAt are zero for never, and DeletedAt while its data is there.
// Admins are the email addresses of its admins.
type FreeOrganization struct {
	ID                           int64
	Name                         string
	Admins                       []string
	Status                       Status
	Kept                         bool
	EndsAt, DeletesAt, DeletedAt time.Time
}

// FreeOrganizations are some of those that have the Free plan or had it, whose
// data is deleted first, and Count is how many there are in all.
type FreeOrganizations struct {
	Organizations []FreeOrganization
	Count         int64
}

// ErrNoAddress is somebody who has no email address.
var ErrNoAddress = errors.New("no email address")

// ErrNobody is an email address of no account.
var ErrNobody = errors.New("nobody here has this email address")
