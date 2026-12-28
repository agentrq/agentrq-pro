// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package view

import "time"

type (
	// CanceledOrganization is one whose subscription ended. DeletesAt is when
	// its data is deleted, null until an admin of it was told, and Admins the
	// email addresses of its admins.
	CanceledOrganization struct {
		ID        string     `json:"id"`
		Name      string     `json:"name"`
		Admins    []string   `json:"admins"`
		EndedAt   time.Time  `json:"endedAt"`
		DeletesAt *time.Time `json:"deletesAt"`
		// WouldDeleteAt is, while nothing is deleted, the date it would have
		// been, and Confirmed whether Stripe said then that it is over.
		WouldDeleteAt *time.Time `json:"wouldDeleteAt"`
		Confirmed     bool       `json:"confirmed"`
	}

	// CanceledResponse is those whose data is deleted first, how many there are
	// in all, and whether any data is deleted.
	CanceledResponse struct {
		Organizations []CanceledOrganization `json:"organizations"`
		Count         int64                  `json:"count"`
		Deletes       bool                   `json:"deletes"`
	}
)
