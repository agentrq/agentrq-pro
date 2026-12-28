// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
)

// InvitationToModel is how an invitation is stored.
func InvitationToModel(i entity.Invitation) model.Invitation {
	return model.Invitation{ID: i.ID, CreatedAt: i.CreatedAt, OrganizationID: i.OrganizationID, Email: i.Email, Role: RoleToModel(i.Role), InvitedBy: i.InvitedBy, ExpiresAt: i.ExpiresAt}
}

// InvitationsToEntity are the invitations rows hold.
func InvitationsToEntity(rows []model.Invitation) []entity.Invitation {
	out := make([]entity.Invitation, len(rows))
	for i, r := range rows {
		out[i] = entity.Invitation{ID: r.ID, CreatedAt: r.CreatedAt, OrganizationID: r.OrganizationID, Email: r.Email, Role: RoleToEntity(r.Role), InvitedBy: r.InvitedBy, ExpiresAt: r.ExpiresAt}
	}
	return out
}

// InvitationToView is an invitation as the API answers it.
func InvitationToView(i entity.Invitation) view.Invitation {
	return view.Invitation{
		ID: monoflake.ID(i.ID).String(), Email: i.Email, Role: i.Role.String(),
		InvitedBy: monoflake.ID(i.InvitedBy).String(), CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt,
	}
}

// InvitationsToView are an organization's invitations as the API answers
// them.
func InvitationsToView(is entity.Invitations) view.InvitationsResponse {
	out := view.InvitationsResponse{InvitePeople: is.On, People: is.People, Seats: is.Seats, Invitations: make([]view.Invitation, len(is.Open))}
	for i, inv := range is.Open {
		out.Invitations[i] = InvitationToView(inv)
	}
	return out
}
