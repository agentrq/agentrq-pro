// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

// NoticeKind is what an email about a subscription tells of.
type NoticeKind uint8

// The kinds of notices: a trial that ends, a subscription by the year that is
// about to renew, one that somebody cancelled, one that was paid for and can be
// taken back for some days, a renewal that the law has a reminder of, and one
// that has just begun.
const (
	NoticeTrialEnds NoticeKind = iota + 1
	NoticeRenews
	NoticeCanceled
	NoticeCoolingOff
	NoticeReminds
	NoticeBegun
)
