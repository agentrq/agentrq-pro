// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
	"github.com/agentrq/agentrq/backend/addon"
)

// InvitationToModel is how an invitation is stored.
func InvitationToModel(i entity.Invitation) model.Invitation {
	return model.Invitation{ID: i.ID, CreatedAt: i.CreatedAt, OrganizationID: i.OrganizationID, Email: i.Email, Role: RoleToModel(i.Role), InvitedBy: i.InvitedBy, ExpiresAt: i.ExpiresAt, TokenHash: i.TokenHash, Unreserved: i.Unreserved}
}

// InvitationsToEntity are the invitations rows hold.
func InvitationsToEntity(rows []model.Invitation) []entity.Invitation {
	out := make([]entity.Invitation, len(rows))
	for i, r := range rows {
		out[i] = entity.Invitation{ID: r.ID, CreatedAt: r.CreatedAt, OrganizationID: r.OrganizationID, Email: r.Email, Role: RoleToEntity(r.Role), InvitedBy: r.InvitedBy, ExpiresAt: r.ExpiresAt, Unreserved: r.Unreserved}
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
	out := view.InvitationsResponse{InvitePeople: is.On, People: is.In + is.Invited, Seats: is.Seats, Invitations: make([]view.Invitation, len(is.Open))}
	for i, inv := range is.Open {
		out.Invitations[i] = InvitationToView(inv)
	}
	return out
}

// SentToView is an invitation as the API answers it once sent.
func SentToView(s entity.Sent) view.InvitationResponse {
	return view.InvitationResponse{Invitation: InvitationToView(s.Invitation), Link: s.Link}
}

// shown is a person's name, masked when it is their address: that of somebody
// whose provider tells no name.
func shown(name string) string {
	if email, is := entity.CleanEmail(name); is {
		return entity.MaskEmail(email)
	}
	return name
}

// OfferToEntity is an invitation as the person it is to sees it, with the
// accounts of its inviter and its founder.
func OfferToEntity(o model.Offer, people map[int64]entity.Account) entity.Invited {
	// Personal is what only its founder calls it. Whoever has the link may read
	// it, so one with no name is not told by their address.
	founder := people[o.AccountID]
	founder.Name, founder.Email = shown(founder.Name), entity.MaskEmail(founder.Email)
	place := JoinedToEntity(model.Joined{AccountID: o.AccountID, Name: o.Name}).NamedFor(0, founder)
	return entity.Invited{
		ID: o.Invitation.ID, AccountID: o.AccountID, OrganizationName: place.Name, InvitedByName: shown(people[o.Invitation.InvitedBy].Name),
		Role: RoleToEntity(o.Invitation.Role), Email: entity.MaskEmail(o.Invitation.Email), ExpiresAt: o.Invitation.ExpiresAt,
	}
}

// InvitedToView is it as the API answers it, with its id for whom it is to.
func InvitedToView(i entity.Invited, theirs bool) view.Invited {
	out := view.Invited{OrganizationName: i.OrganizationName, InvitedByName: i.InvitedByName, Role: i.Role.String(), Email: i.Email, ExpiresAt: i.ExpiresAt}
	if theirs {
		out.ID = monoflake.ID(i.ID).String()
	}
	return out
}

// InvitedListToView are a person's.
func InvitedListToView(is []entity.Invited) view.InvitedListResponse {
	out := view.InvitedListResponse{Invitations: make([]view.Invited, len(is))}
	for i, inv := range is {
		out.Invitations[i] = InvitedToView(inv, true)
	}
	return out
}

// RemoveRequestToConnections are the connections rq names, and false when the
// id of one is not written as the server writes an id.
func RemoveRequestToConnections(rq view.RemoveRequest) ([]addon.Connection, bool) {
	out := make([]addon.Connection, len(rq.RenewMachines))
	for i, m := range rq.RenewMachines {
		id := monoflake.IDFromBase62(m.ID).Int64()
		if id <= 0 || monoflake.ID(id).String() != m.ID {
			return nil, false
		}
		out[i] = addon.Connection{MachineID: id, Since: m.ConnectedSince}
	}
	return out, true
}
