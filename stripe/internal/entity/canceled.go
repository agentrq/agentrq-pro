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
	// CanceledDeleted is no email: their data was deleted as they were told.
	CanceledDeleted
)

// Canceled is what the admins of an organization were told since its
// subscription, or its Free plan, ended.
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
	// DueAt is when a server last saw that the data is to be deleted, which can
	// take days where many are; DeletingAt when one set out to, zero once that
	// is over, and DeletedAt when it was deleted. EmptiedAt is when the first
	// of several accounts was emptied, zero once all are.
	DueAt, DeletingAt, DeletedAt, EmptiedAt time.Time
}

// IsCanceled is whether the subscription ended, and nothing else is known to
// run. One that an admin has yet to decide on goes on working, and is not.
func (s Subscription) IsCanceled() bool {
	return s.Status == StatusEnded && !s.UnknownPrice && !s.Reopened && !s.EndedAt.IsZero()
}

// IsFreeOver is whether an admin ended the Free plan, and nothing else is known
// to run.
func (s Subscription) IsFreeOver() bool {
	return s.Status == StatusFreeEnded && !s.UnknownPrice && !s.Reopened && !s.EndedAt.IsZero()
}

// IsOver is whether either ended.
func (s Subscription) IsOver() bool { return s.IsCanceled() || s.IsFreeOver() }

// DeletesAt is when the data is deleted, as the admins were told; zero for
// never.
func (s Subscription) DeletesAt() time.Time {
	switch {
	case s.Status == StatusFree && !s.FreeEndsAt.IsZero() && s.FreeDeletesTold.Equal(s.FreeDeletesAt):
		return s.FreeDeletesAt
	case s.IsOver() && s.Canceled.EndedAt.Equal(s.EndedAt):
		return s.Canceled.DeletesAt
	}
	return time.Time{}
}

// DataDeletedAt is when the data was deleted after this end; zero if it was not.
// It is so too for one that an admin has yet to decide on.
func (s Subscription) DataDeletedAt() time.Time {
	if s.Status != StatusEnded && s.Status != StatusFreeEnded || s.UnknownPrice || s.EndedAt.IsZero() || !s.Canceled.EndedAt.Equal(s.EndedAt) {
		return time.Time{}
	}
	return s.Canceled.DeletedAt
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
	// DeletedAt is when its data was deleted; zero if it was not.
	DeletedAt time.Time
}

// Contents is how much an account has that would be deleted: Others are all the
// other records. What add-ons keep for it is not among them.
type Contents struct{ Workspaces, Tasks, Files, Others int64 }
