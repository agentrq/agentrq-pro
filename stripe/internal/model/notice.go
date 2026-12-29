// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "time"

// NoticeKind is what an email about a subscription tells of. The numbers are
// stored.
type NoticeKind int8

// The kinds: the first payment after a trial, the next one of a subscription
// that is paid by the year, a subscription that somebody cancelled, a payment
// that can be taken back for some days, a renewal that the law has a reminder of,
// and a subscription that has just begun.
const (
	NoticeTrialEnds  NoticeKind = 1
	NoticeRenews     NoticeKind = 2
	NoticeCanceled   NoticeKind = 3
	NoticeCoolingOff NoticeKind = 4
	NoticeReminds    NoticeKind = 5
	NoticeBegun      NoticeKind = 6
)

// Notice is an email about About, the time of the payment or of the end, to the
// admins of an organization. It goes once: another date is another notice.
type Notice struct {
	OrganizationID int64      `gorm:"primaryKey;autoIncrement:false"`
	Kind           NoticeKind `gorm:"primaryKey;autoIncrement:false"`
	About          time.Time  `gorm:"primaryKey"`
	// ClaimedUntil is until when, in seconds, one server sees to it, or nobody
	// needs to look again. SentAt is when it was sent, and SkippedAt when it was
	// clear that nobody is to be told; with neither it is still open.
	ClaimedUntil int64 `gorm:"not null"`
	SentAt       *time.Time
	SkippedAt    *time.Time
}

// TableName is the notices' table.
func (Notice) TableName() string { return "addon_stripe_notices" }

// NoticesDue asks for the subscriptions with a notice of Kind to send: about a
// payment after Now and not after Until, about an end after Now, or about a
// payment that came.
type NoticesDue struct {
	Kind          NoticeKind
	StripeAccount string
	Now, Until    time.Time
	Most          int
	// Law is how long before the first payment after a trial the reminder of the
	// law can go at the latest, and Apart how far two emails are from another.
	Law, Apart time.Duration
	// Since is after when whoever subscribed or was reminded is not again, for the
	// kind NoticeReminds, and after when a payment came or the subscription began,
	// for NoticeCoolingOff and NoticeBegun.
	Since time.Time
}
