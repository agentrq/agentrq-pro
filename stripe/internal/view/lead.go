// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package view

import "time"

// Leads is a page of the organizations without a subscription that an admin may
// want to follow up on. Reasons is how many there are for each, and Count for the
// reason asked for. Lacks is why nobody can be written to.
type Leads struct {
	Organizations []Lead      `json:"organizations"`
	Count         int         `json:"count"`
	Page          int         `json:"page"`
	PageSize      int         `json:"pageSize"`
	Reasons       []LeadCount `json:"reasons"`
	Free          int64       `json:"free"`
	FreeName      string      `json:"freeName"`
	Lacks         string      `json:"lacks"`
}

// LeadCount is how many are on the list for a reason.
type LeadCount struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// LeadReason is a reason, and since when.
type LeadReason struct {
	Reason string    `json:"reason"`
	Since  time.Time `json:"since"`
}

// Lead is one of them. ContactedBy and DoneBy are the ids of admins. Standing is
// where one stands that was searched for and is on no list, "" for any other.
type Lead struct {
	Standing     string       `json:"standing"`
	ID           string       `json:"id"`
	Organization string       `json:"organization"`
	Name         string       `json:"name"`
	Email        string       `json:"email"`
	Since        time.Time    `json:"since"`
	Reasons      []LeadReason `json:"reasons"`
	TrialEndsAt  *time.Time   `json:"trialEndsAt"`
	Note         string       `json:"note"`
	ContactedAt  *time.Time   `json:"contactedAt"`
	ContactedBy  string       `json:"contactedBy"`
	Done         bool         `json:"done"`
	DoneAt       *time.Time   `json:"doneAt"`
	DoneBy       string       `json:"doneBy"`
	Unsubscribed bool         `json:"unsubscribed"`
	Revision     int64        `json:"revision"`
}

// LeadChange is what an admin writes down; what is left out stays.
type LeadChange struct {
	Note      *string `json:"note"`
	Done      *bool   `json:"done"`
	Contacted bool    `json:"contacted"`
	Revision  int64   `json:"revision"`
	// Found is that the admin saw it on no list.
	Found bool `json:"found"`
}

// LeadSearch is what an admin looks for: ids, addresses and names.
type LeadSearch struct {
	Text string `json:"text"`
}

// LeadsFound is who it found. Missing are the ids nobody has, and Addresses the
// addresses that no account has.
type LeadsFound struct {
	Organizations []Lead        `json:"organizations"`
	More          bool          `json:"more"`
	Missing       []string      `json:"missing"`
	Addresses     []LeadAddress `json:"addresses"`
}

// LeadAddress is an address that no account has.
type LeadAddress struct {
	Email        string `json:"email"`
	Unsubscribed bool   `json:"unsubscribed"`
}

// LeadOff is whom an admin takes off the emails: a Lead by its id, or an address.
type LeadOff struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

// Preference is whether a person gets the admins' emails, where there is anything
// to choose.
type Preference struct {
	Offered bool `json:"offered"`
	On      bool `json:"on"`
}

// PreferenceChange is what they chose.
type PreferenceChange struct {
	On *bool `json:"on"`
}

// Offered is whether whoever signs up may get such emails.
type Offered struct {
	Offered bool `json:"offered"`
}

// Letter is an email to whose organization it is, or to a person. Bcc is who gets a
// copy, with commas between them; what is left out is the setting.
type Letter struct {
	Bcc          *string    `json:"bcc"`
	Found        bool       `json:"found,omitempty"`
	Organization string     `json:"organization"`
	Name         string     `json:"name"`
	Email        string     `json:"email"`
	Subject      string     `json:"subject"`
	Body         string     `json:"body"`
	ContactedAt  *time.Time `json:"contactedAt"`
	ContactedBy  string     `json:"contactedBy"`
	Unsubscribed bool       `json:"unsubscribed"`
}

// Sent is the one that was written to. NoCopy are the addresses that should have
// had a copy and did not get it.
type Sent struct {
	Lead
	NoCopy []string `json:"noCopy"`
}

// LetterPreview is how it looks to whoever gets it, as an HTML page.
type LetterPreview struct {
	HTML string `json:"html"`
}

// LeadExport is the section of the export of an account's data.
type LeadExport struct {
	FollowUps      []LeadExported      `json:"followUps"`
	UnsubscribedAt *time.Time          `json:"unsubscribedAt,omitempty"`
	UnsubscribedBy string              `json:"unsubscribedBy,omitempty"`
	Emails         *MailPersonExported `json:"emails,omitempty"`
}

// MailPersonExported is since when they could get emails from the team, and when
// those were last turned off and on again.
type MailPersonExported struct {
	Since       time.Time  `json:"since"`
	TurnedOffAt *time.Time `json:"turnedOffAt,omitempty"`
	TurnedOffBy string     `json:"turnedOffBy,omitempty"`
	TurnedOnAt  *time.Time `json:"turnedOnAt,omitempty"`
}

// LeadExported is what the admins wrote down about one organization.
type LeadExported struct {
	OrganizationID string     `json:"organizationId,omitempty"`
	Note           string     `json:"note,omitempty"`
	ContactedAt    *time.Time `json:"contactedAt,omitempty"`
	DoneAt         *time.Time `json:"doneAt,omitempty"`
}
