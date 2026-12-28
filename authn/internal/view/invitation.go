// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package view

import "time"

type (
	// InviteRequest invites an address.
	InviteRequest struct {
		Email string `json:"email"`
		// Role is admin or member.
		Role string `json:"role"`
	}

	// RoleRequest gives a member a role: admin or member.
	RoleRequest struct {
		Role string `json:"role"`
	}

	// Invitation is a place an organization keeps for an address.
	Invitation struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Role  string `json:"role"`
		// InvitedBy is the user id of who invited.
		InvitedBy string    `json:"invitedBy"`
		CreatedAt time.Time `json:"createdAt"`
		ExpiresAt time.Time `json:"expiresAt"`
	}

	// InvitationResponse is one invitation.
	InvitationResponse struct {
		Invitation Invitation `json:"invitation"`
	}

	// InvitationsResponse are an organization's open invitations.
	InvitationsResponse struct {
		// InvitePeople is whether anybody can be invited on this server.
		InvitePeople bool `json:"invitePeople"`
		// People are those in the organization and those invited, and Seats how
		// many may be; 0 is no limit.
		People      int64        `json:"people"`
		Seats       int64        `json:"seats"`
		Invitations []Invitation `json:"invitations"`
	}
)
