// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package model is how the Stripe add-on's tables hold its rows.
package model

import "time"

// Status is where an organization stands, as stored: appended, never
// renumbered.
type Status int16

const (
	StatusNone    Status = 1
	StatusFree    Status = 2
	StatusTrial   Status = 3
	StatusActive  Status = 4
	StatusPastDue Status = 5
	StatusUnpaid  Status = 6
	StatusEnded   Status = 7
	// StatusFreeEnded has no plan because an admin ended Free.
	StatusFreeEnded Status = 8
	// StatusLast is the last of them that this release knows.
	StatusLast = StatusFreeEnded
)

// Told is the last email about the end of the Free plan, as stored: appended,
// never renumbered.
type Told int16

const (
	ToldNothing Told = 0
	ToldFirst   Told = 1
	ToldWeek    Told = 2
	ToldDay     Told = 3
	ToldEarlier Told = 4
	ToldNobody  Told = 5
)

// CanceledTold is the last email to the admins of an organization whose
// subscription ended, as stored: appended, never renumbered.
type CanceledTold int16

const (
	CanceledUntold   CanceledTold = 0
	CanceledToldEnd  CanceledTold = 1
	CanceledToldDate CanceledTold = 2
	CanceledWarned   CanceledTold = 3
	CanceledDeleted  CanceledTold = 4
	// CanceledLast is the last of them that this release knows.
	CanceledLast = CanceledDeleted
)

// CanceledOrganization is one of those with its name. DeletesAt is what its
// admins were told of the end ToldOf, and the other two are as in Subscription.
type CanceledOrganization struct {
	ID        int64
	Name      string
	EndedAt   time.Time
	ToldOf    *time.Time
	DeletesAt *time.Time

	WouldDeleteAt, ConfirmedAt *time.Time
	DeletedAt                  *time.Time
}

// Deletions are those of the last while: how many are done where a
// subscription ended, and AfterFree where the Free plan did, and how many a
// server is at now.
type Deletions struct{ Done, AfterFree, Running int64 }

// Admin is one who is an admin of an organization.
type Admin struct{ OrganizationID, UserID int64 }

// Account is the one that people work on in an organization.
type Account struct{ OrganizationID, ID int64 }

// Place is the organization that an account is in, and whose the account is.
type Place struct{ OrganizationID, UserID int64 }

// FreeDates are when the Free plan ends and when the data is deleted after it,
// null for never.
type FreeDates struct{ EndsAt, DeletesAt *time.Time }

// FreeEnding is how many organizations have their Free plan end at EndsAt,
// null for those that keep it, and their data deleted at DeletesAt, null for
// never. Untold is how many of them no email told so far, and Kept whether they
// are exempt.
type FreeEnding struct {
	EndsAt, DeletesAt *time.Time
	Kept              bool
	Organizations     int64
	Untold            int64
}

// FreeDeletion is how many organizations whose Free plan has ended have these
// dates for their data: SetAt is the one that an admin of the server set, and
// ToldAt the one that the organization's admins were told, each null for none.
// Deleted is whether it was deleted.
type FreeDeletion struct {
	SetAt, ToldAt *time.Time
	Deleted       bool
	Organizations int64
}

// FreeWhich names organizations on the Free plan: one, those that have these
// dates, or, with neither an organization nor an end, all.
type FreeWhich struct {
	OrganizationID int64
	FreeDates
}

// FreeOrganization is one that has, had or can get the Free plan, with its name
// and those of its columns that tell what becomes of it.
type FreeOrganization struct {
	ID                int64
	Name              string
	Status            Status
	FreeKept          bool
	FreeEndsAt        *time.Time
	FreeDeletesAt     *time.Time
	CanceledTold      CanceledTold
	CanceledDeletesAt *time.Time
	CanceledDeletedAt *time.Time
}

// Subscription is an organization with what it bought. One with no row was
// there before the add-on was turned on, and no admin has decided on it.
type Subscription struct {
	OrganizationID int64     `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt      time.Time `gorm:"not null"`
	UpdatedAt      time.Time `gorm:"not null"`
	// StripeAccount is the account in Stripe, sandbox or live, that the
	// customer is of: another one does not know it.
	StripeAccount string `gorm:"type:varchar(255);not null"`
	// CustomerID is Stripe's, kept after the end; null before a checkout.
	CustomerID     *string `gorm:"type:varchar(255);uniqueIndex:uk_addon_stripe_subscriptions_customer_id"`
	SubscriptionID string  `gorm:"type:varchar(255);not null"`
	Status         Status  `gorm:"not null"`
	// PlanID is the plan they have, or had; 0 for none. PriceID is Stripe's
	// price for a person that it was bought at.
	PlanID  int16  `gorm:"not null;index:idx_addon_stripe_subscriptions_plan_id"`
	PriceID string `gorm:"type:varchar(255);not null"`
	// PlanSince is from when on they have it; null for none.
	PlanSince *time.Time
	// AgentPriceID is the same for an extra agent; '' for none.
	AgentPriceID string `gorm:"type:varchar(255);not null;default:''"`
	// British is whether whoever paid lives in the United Kingdom, as far as
	// Stripe said for an email to them; null while it did not, and again for a
	// new customer. A reading must not touch it.
	British *bool
	// UnknownPrice is a subscription in Stripe that is of no plan here: the
	// rest of the row is what was known before.
	UnknownPrice bool  `gorm:"not null"`
	Seats        int64 `gorm:"not null"`
	ExtraAgents  int64 `gorm:"not null"`
	TrialUsed    bool  `gorm:"not null"`
	// BeganAt is when the subscription began; null for none, or while nobody
	// read it since this column is there.
	BeganAt *time.Time
	EndedAt *time.Time
	// PaidUntil is when the next payment is due, or the trial ends, and
	// EndsAt when a cancelled one ends.
	PaidUntil *time.Time
	// RenewedAt is when the first payment after a trial was due, or the last
	// one for another year; null for none.
	RenewedAt *time.Time
	EndsAt    *time.Time
	// NextFrom is when what was bought changes to the plan, the price, the
	// people and the agents beside it; null when it stays.
	NextFrom        *time.Time
	NextPlanID      int16  `gorm:"not null;default:0"`
	NextPriceID     string `gorm:"type:varchar(255);not null;default:''"`
	NextSeats       int64  `gorm:"not null;default:0"`
	NextExtraAgents int64  `gorm:"not null;default:0"`
	// PendingUntil is until when a change waits for its payment.
	PendingUntil *time.Time
	// FreeEndsAt is when an admin has the Free plan end.
	FreeEndsAt *time.Time
	// FreeTold is which of the emails about it the admins got last, 0 for
	// none, and FreeToldAt when they got the first one ever about an end of the
	// plan they have or had; null for none.
	FreeTold   Told `gorm:"not null;default:0"`
	FreeToldAt *time.Time
	// FreeNoticeAt is from when on, in seconds, the next email or the end is
	// due; 0 for never. It is also the claim of whoever sees to it.
	FreeNoticeAt int64 `gorm:"not null;default:0;index:idx_addon_stripe_subscriptions_free_notice_at"`
	// FreeDeletesAt is when an admin has the data be deleted after the end of the
	// Free plan, null for never, and FreeDeletesTold the date for it that the
	// organization's admins were told last, while they had the plan.
	FreeDeletesAt   *time.Time
	FreeDeletesTold *time.Time
	// FreeKept is one that an admin exempted: no date for all is for it, and
	// its data is never deleted.
	FreeKept bool `gorm:"not null;default:false"`
	// CanceledEndedAt is the end of a subscription, or of the Free plan, that
	// the next two are about, null for none: CanceledTold is what the admins were told last, and
	// CanceledDeletesAt the date they were told that the data is deleted.
	CanceledEndedAt   *time.Time
	CanceledTold      CanceledTold `gorm:"not null;default:0"`
	CanceledDeletesAt *time.Time
	// CanceledWouldDeleteAt is, while nothing is deleted, the date it would
	// have been, and CanceledConfirmedAt when Stripe said then that it is over.
	CanceledWouldDeleteAt *time.Time
	CanceledConfirmedAt   *time.Time
	CanceledWouldWarn     bool
	// CanceledDueAt is when a server last saw that the data is to be deleted,
	// CanceledDeletingAt when one set out to, null once it is over, and
	// CanceledDeletedAt when it was deleted.
	CanceledDueAt      *time.Time
	CanceledDeletingAt *time.Time
	CanceledDeletedAt  *time.Time
	// CanceledEmptiedAt is when the first of several accounts was emptied, null
	// once all are. From then on the deletion is finished, whoever reads the
	// row meanwhile, and no plan is sold.
	CanceledEmptiedAt *time.Time
	// CanceledNoticeAt is from when on, in seconds, the next email is due; 0
	// for never. It is also the claim of whoever sees to it.
	CanceledNoticeAt int64 `gorm:"not null;default:0;index:idx_addon_stripe_subscriptions_canceled_notice_at"`
	// PayableUntil is until when the last checkout made can be paid.
	PayableUntil *time.Time
	// CheckoutPlanID is the plan it is for, until Stripe was read after it; 0
	// from then on.
	CheckoutPlanID int16 `gorm:"not null"`
	// CheckoutSeats are the seats it is for; 0 where they were not written down.
	CheckoutSeats int64 `gorm:"not null;default:0"`
	// CheckoutUserID is who has a trial if it is paid; 0 for nobody, as when it
	// comes with none.
	CheckoutUserID int64 `gorm:"not null;default:0"`
	SyncedAt       *time.Time
	// NextSyncAt is from when on, in seconds, Stripe is asked again. It is
	// also the claim of whoever asks: one server changes it.
	NextSyncAt int64 `gorm:"not null;index:idx_addon_stripe_subscriptions_next_sync_at"`
	// ChangingUntil is until when, in seconds, whoever changes the subscription
	// holds it: nobody else changes it before.
	ChangingUntil int64 `gorm:"not null"`
	// Readings goes up with each save.
	Readings int64 `gorm:"not null"`
	// Reopened is one without a plan that could work while the add-on was off:
	// it goes on until an admin decides on it.
	Reopened bool `gorm:"not null;default:false"`
}

// TableName is the subscriptions' table.
func (Subscription) TableName() string { return "addon_stripe_subscriptions" }
