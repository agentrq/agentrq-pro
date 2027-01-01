// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"fmt"
	"time"
)

// Unsubscribing is how somebody was taken off the admins' emails.
type Unsubscribing uint8

const (
	// ByLink is with the link in an email, BySettings in the person's own
	// settings, and ByAdmin by an admin, as when somebody asked for it.
	ByLink Unsubscribing = iota
	BySettings
	ByAdmin
)

// Preference is whether a person gets the admins' emails, as their settings show
// it. Offered is whether there is anything to show: there is not while nobody can
// be written to.
type Preference struct{ Offered, On bool }

// MailPerson is what is kept of a person beside that they are unsubscribed.
// BeganAt is from when on they could be written to. OffAt is when the emails were
// last turned off before OnAt, when the person turned them on again, and OffHow
// how. ContactedAt is when an admin last wrote to one without an organization.
// Zero is never.
type MailPerson struct {
	BeganAt, OffAt, OnAt time.Time
	OffHow               Unsubscribing
	ContactedAt          time.Time
}

const (
	// LeadTermsMost is how many a search looks for at once, LeadSearchMost how long
	// it is, and LeadFoundMost how many it answers.
	LeadTermsMost, LeadSearchMost, LeadFoundMost = 100, 10000, 100
)

// LeadTerm is one that a search is for, whatever of it is set: ID is an
// organization's, an account's or a person's, Email a whole address, and Text a
// part of a name or an address. Said is how it was typed.
type LeadTerm struct {
	Said, Email, Text string
	ID                int64
}

// LeadSearch is what an admin looks for.
type LeadSearch struct{ Terms []LeadTerm }

// Check is why it cannot be looked for, a WrongError.
func (s LeadSearch) Check() error {
	switch {
	case len(s.Terms) == 0:
		return WrongError{Field: "search", Text: "Type an email address, a name or an id."}
	case len(s.Terms) > LeadTermsMost:
		return WrongError{Field: "search", Text: fmt.Sprintf("That is too many at once: at most %d.", LeadTermsMost)}
	}
	return nil
}

// LeadsFound is who a search found, More when there are more than it answers.
// Missing are the ids that nobody has, as they were typed, and Addresses the
// addresses that no account here has.
type LeadsFound struct {
	Leads     []Lead
	More      bool
	Missing   []string
	Addresses []LeadAddress
}

// LeadAddress is an address that no account here has.
type LeadAddress struct {
	Email        string
	Unsubscribed bool
}

// LeadOff is whom an admin takes off the emails: the one of ID, as a Lead has it,
// or an address, whether an account has it or not.
type LeadOff struct {
	ID    int64
	Email string
}

// Check is why an address is none, a WrongError.
func (o LeadOff) Check() error {
	if o.ID == 0 && !isAddress(o.Email) {
		return WrongError{Field: "email", Text: "Type a whole email address."}
	}
	return nil
}
