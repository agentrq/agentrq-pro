// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
)

func TestInvitations(t *testing.T) {
	inv := entity.Invitation{ID: 3, OrganizationID: 70, Email: "cy@example.com", Role: entity.RoleMember, InvitedBy: 7, CreatedAt: at, ExpiresAt: at.Add(entity.InvitationTTL)}
	row := InvitationToModel(inv)
	if row != (model.Invitation{ID: 3, OrganizationID: 70, Email: "cy@example.com", Role: model.RoleMember, InvitedBy: 7, CreatedAt: at, ExpiresAt: at.AddDate(0, 0, 7)}) {
		t.Errorf("stored %+v", row)
	}
	back := InvitationsToEntity([]model.Invitation{row})
	if len(back) != 1 || back[0] != inv {
		t.Errorf("read %+v", back)
	}
	for want, is := range map[string]entity.Invitations{
		`{"invitePeople":true,"people":2,"seats":5,"invitations":[{"id":"00000000003","email":"cy@example.com","role":"member","invitedBy":"00000000007","createdAt":"2026-12-25T09:00:00Z","expiresAt":"2027-01-01T09:00:00Z"}]}`: {On: true, People: 2, Seats: 5, Open: back},
		`{"invitePeople":false,"people":1,"seats":0,"invitations":[]}`: {People: 1},
	} {
		if got, _ := json.Marshal(InvitationsToView(is)); string(got) != want {
			t.Errorf("answers %s, want %s", got, want)
		}
	}
}
