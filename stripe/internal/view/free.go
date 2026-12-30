// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package view

import "time"

type (
	// FreePlanResponse is the end of the Free plan: how many organizations
	// have it, without the Kept ones, which are exempt, and the dates that are
	// set. Ended are those whose plan has ended, by the date for their data, and
	// Deleted is how many had it deleted. Mail is whether the server sends the
	// emails that tell of it all, and Selling whether anybody could choose a
	// plan: only with both a date for a deletion can be set.
	FreePlanResponse struct {
		Organizations int64        `json:"organizations"`
		Kept          int64        `json:"kept"`
		Endings       []FreeEnding `json:"endings"`
		Ended         []FreeEnding `json:"ended"`
		Deleted       int64        `json:"deleted"`
		Mail          bool         `json:"mail"`
		Selling       bool         `json:"selling"`
	}

	// FreeEnding is how many have it end at EndsAt, which is not there where it
	// has ended, and their data deleted at DeletesAt, not there for never.
	// Untold are those of them that no email went to so far.
	FreeEnding struct {
		EndsAt        *time.Time `json:"endsAt,omitempty"`
		DeletesAt     *time.Time `json:"deletesAt,omitempty"`
		Organizations int64      `json:"organizations"`
		Untold        int64      `json:"untold"`
	}

	// EndFreeRequest sets EndsAt, and DeletesAt for the data, or takes both back
	// without them, for the organization, for those whose dates Was and
	// WasDeletes are, or else for all.
	EndFreeRequest struct {
		EndsAt         *time.Time `json:"endsAt"`
		DeletesAt      *time.Time `json:"deletesAt"`
		OrganizationID string     `json:"organizationId"`
		Was            *time.Time `json:"was"`
		WasDeletes     *time.Time `json:"wasDeletes"`
	}

	// DeleteFreeRequest sets DeletesAt, or takes the date back without it, for
	// those whose Free plan has ended and whose date Was is, without it for those
	// that have none.
	DeleteFreeRequest struct {
		DeletesAt *time.Time `json:"deletesAt"`
		Was       *time.Time `json:"was"`
	}

	// KeepFreeRequest exempts the organization, or does so no more.
	KeepFreeRequest struct {
		OrganizationID string `json:"organizationId"`
		Keep           *bool  `json:"keep"`
	}

	// EndFreeResponse is the end of the Free plan after a change, and how many
	// organizations it was made for.
	EndFreeResponse struct {
		FreePlanResponse
		Changed int64 `json:"changed"`
	}

	// FindRequest is the email address of an admin of an organization.
	FindRequest struct {
		Email string `json:"email"`
	}

	// FindResponse are the organizations that have the Free plan or can get it,
	// and that they are an admin of.
	FindResponse struct {
		Organizations []FreeOrganization `json:"organizations"`
	}

	// FreeListResponse are some of the organizations that have the plan or had
	// it, and how many there are in all.
	FreeListResponse struct {
		Organizations []FreeOrganization `json:"organizations"`
		Count         int64              `json:"count"`
	}

	// FreeOrganization is one of them. Status is "free", "freeEnded", "none" or
	// "ended", and Kept whether it is exempt. EndsAt is not there while it keeps
	// the plan, DeletesAt while its data stays, and DeletedAt until it was
	// deleted. Admins are email addresses, and only in a list.
	FreeOrganization struct {
		ID        string     `json:"id"`
		Name      string     `json:"name"`
		Admins    []string   `json:"admins"`
		Status    string     `json:"status"`
		Kept      bool       `json:"kept"`
		EndsAt    *time.Time `json:"endsAt,omitempty"`
		DeletesAt *time.Time `json:"deletesAt,omitempty"`
		DeletedAt *time.Time `json:"deletedAt,omitempty"`
	}
)
