// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package view

import "time"

type (
	// FreePlanResponse is the end of the Free plan: how many organizations
	// have it, the dates that are set, and whether the server sends the emails
	// that tell of them.
	FreePlanResponse struct {
		Organizations int64        `json:"organizations"`
		Endings       []FreeEnding `json:"endings"`
		Mail          bool         `json:"mail"`
	}

	// FreeEnding is how many have it end at EndsAt. Untold are those of them
	// that no email went to so far.
	FreeEnding struct {
		EndsAt        time.Time `json:"endsAt"`
		Organizations int64     `json:"organizations"`
		Untold        int64     `json:"untold"`
	}

	// EndFreeRequest sets EndsAt, or takes a date back without it, for the
	// organization, for those whose date Was is, or else for all.
	EndFreeRequest struct {
		EndsAt         *time.Time `json:"endsAt"`
		OrganizationID string     `json:"organizationId"`
		Was            *time.Time `json:"was"`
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

	// FindResponse are the organizations on the Free plan that they are an
	// admin of.
	FindResponse struct {
		Organizations []FreeOrganization `json:"organizations"`
	}

	// FreeOrganization is one of them; EndsAt is not there while it keeps the
	// plan.
	FreeOrganization struct {
		ID     string     `json:"id"`
		Name   string     `json:"name"`
		EndsAt *time.Time `json:"endsAt,omitempty"`
	}
)
