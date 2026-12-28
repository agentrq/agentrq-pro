// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import "time"

// CanceledTold is the last email that the admins of a canceled organization
// got about it.
type CanceledTold uint8

const (
	CanceledUntold CanceledTold = iota
	// CanceledToldEnd said that the subscription ended, and of no deletion.
	CanceledToldEnd
	// CanceledToldDate said when the data is deleted, and CanceledWarned did so
	// again shortly before.
	CanceledToldDate
	CanceledWarned
)

// Canceled is what the admins of an organization were told since its
// subscription ended.
type Canceled struct {
	// EndedAt is the end that all else is about: what was said of an earlier
	// one says nothing of this one. Zero while nobody saw to it.
	EndedAt time.Time
	Told    CanceledTold
	// DeletesAt is the date that they were told; zero for none.
	DeletesAt time.Time
	// WouldDeleteAt is, while nothing is deleted, the date it would have been:
	// the server's admins alone see it. ConfirmedAt is when Stripe said then
	// that the subscription is over; zero before. WouldWarn is whether the
	// second email would have gone out.
	WouldDeleteAt, ConfirmedAt time.Time
	WouldWarn                  bool
}

// IsCanceled is whether the subscription ended, and nothing else is known to
// run. One that an admin has yet to decide on goes on working, and is not.
func (s Subscription) IsCanceled() bool {
	return s.Status == StatusEnded && !s.UnknownPrice && !s.Reopened && !s.EndedAt.IsZero()
}

// DeletesAt is when the data is deleted, as the admins were told; zero for
// never.
func (s Subscription) DeletesAt() time.Time {
	if !s.IsCanceled() || !s.Canceled.EndedAt.Equal(s.EndedAt) {
		return time.Time{}
	}
	return s.Canceled.DeletesAt
}

// CanceledPlan is what an admin sees of the canceled organizations.
type CanceledPlan struct {
	// Organizations are those whose data is deleted first, and Count is how
	// many there are.
	Organizations []CanceledOrganization
	Count         int64
	// Deletes is whether their data is ever deleted.
	Deletes bool
}

// CanceledOrganization is one of them. DeletesAt is zero until an admin of it
// was told a date, and ToldOf the end that it is about. Admins are the email
// addresses of its admins.
type CanceledOrganization struct {
	ID                         int64
	Name                       string
	Admins                     []string
	EndedAt, ToldOf, DeletesAt time.Time
	WouldDeleteAt, ConfirmedAt time.Time
}

// Contents is how much an account has that would be deleted: Others are all the
// other records. What add-ons keep for it is not among them.
type Contents struct{ Workspaces, Tasks, Files, Others int64 }
