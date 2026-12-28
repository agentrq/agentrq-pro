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

	// RemoveRequest is what may come with a removal: the machines that may
	// renew themselves. Every other one waits to be confirmed.
	RemoveRequest struct {
		RenewMachines []ShownMachine `json:"renewMachines"`
	}

	// ShownMachine is a machine as the one who removes saw it: its id and the
	// connectedSince GET /api/v1/machines gave.
	ShownMachine struct {
		ID             string    `json:"id"`
		ConnectedSince time.Time `json:"connectedSince"`
	}

	// RenameRequest names an organization.
	RenameRequest struct {
		Name string `json:"name"`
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
		// Link is there when no email was sent: the admin passes it on.
		Link string `json:"link,omitempty"`
	}

	// TokenRequest names an invitation by its link's token.
	TokenRequest struct {
		Token string `json:"token"`
	}

	// Invited is an invitation as the person it is to sees it.
	Invited struct {
		// ID is there for whom it is to alone.
		ID               string `json:"id,omitempty"`
		OrganizationName string `json:"organizationName"`
		InvitedByName    string `json:"invitedByName"`
		Role             string `json:"role"`
		// Email is masked.
		Email     string    `json:"email"`
		ExpiresAt time.Time `json:"expiresAt"`
	}

	// InvitedResponse is the invitation of a link. EmailMatches is there for a
	// person who is signed in: whether it is to them.
	InvitedResponse struct {
		Invitation   Invited `json:"invitation"`
		EmailMatches *bool   `json:"emailMatches,omitempty"`
	}

	// InvitedListResponse are the open invitations to a person.
	InvitedListResponse struct {
		Invitations []Invited `json:"invitations"`
	}

	// AcceptedResponse is the account whose organization a person joined.
	AcceptedResponse struct {
		AccountID string `json:"accountId"`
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
