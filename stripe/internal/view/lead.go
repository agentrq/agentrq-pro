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

// Lead is one of them. ContactedBy and DoneBy are the ids of admins.
type Lead struct {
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
}

// Letter is an email to whose organization it is.
type Letter struct {
	Organization string     `json:"organization"`
	Name         string     `json:"name"`
	Email        string     `json:"email"`
	Subject      string     `json:"subject"`
	Body         string     `json:"body"`
	ContactedAt  *time.Time `json:"contactedAt"`
	ContactedBy  string     `json:"contactedBy"`
	Unsubscribed bool       `json:"unsubscribed"`
}

// LetterPreview is how it looks to whoever gets it, as an HTML page.
type LetterPreview struct {
	HTML string `json:"html"`
}

// LeadExport is the section of the export of an account's data.
type LeadExport struct {
	FollowUps      []LeadExported `json:"followUps"`
	UnsubscribedAt *time.Time     `json:"unsubscribedAt,omitempty"`
}

// LeadExported is what the admins wrote down about one organization.
type LeadExported struct {
	OrganizationID string     `json:"organizationId"`
	Note           string     `json:"note,omitempty"`
	ContactedAt    *time.Time `json:"contactedAt,omitempty"`
	DoneAt         *time.Time `json:"doneAt,omitempty"`
}
