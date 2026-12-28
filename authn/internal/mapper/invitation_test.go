// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestInvitations(t *testing.T) {
	inv := entity.Invitation{ID: 3, OrganizationID: 70, Email: "cy@example.com", Role: entity.RoleMember, InvitedBy: 7, CreatedAt: at, ExpiresAt: at.Add(entity.InvitationTTL), TokenHash: "h", Unreserved: true}
	row := InvitationToModel(inv)
	if row != (model.Invitation{ID: 3, OrganizationID: 70, Email: "cy@example.com", Role: model.RoleMember, InvitedBy: 7, CreatedAt: at, ExpiresAt: at.AddDate(0, 0, 7), TokenHash: "h", Unreserved: true}) {
		t.Errorf("stored %+v", row)
	}
	back := InvitationsToEntity([]model.Invitation{row})
	inv.TokenHash = "" // which nobody reads
	if len(back) != 1 || back[0] != inv {
		t.Errorf("read %+v", back)
	}
	for want, is := range map[string]entity.Invitations{
		`{"invitePeople":true,"people":2,"seats":5,"invitations":[{"id":"00000000003","email":"cy@example.com","role":"member","invitedBy":"00000000007","createdAt":"2026-12-25T09:00:00Z","expiresAt":"2027-01-01T09:00:00Z"}]}`: {On: true, Places: entity.Places{In: 1, Invited: 1, Seats: 5}, Open: back},
		`{"invitePeople":false,"people":1,"seats":0,"invitations":[]}`: {Places: entity.Places{In: 1}},
	} {
		if got, _ := json.Marshal(InvitationsToView(is)); string(got) != want {
			t.Errorf("answers %s, want %s", got, want)
		}
	}
}

func TestSentToView(t *testing.T) {
	sent := entity.Sent{Invitation: entity.Invitation{ID: 3, Email: "cy@example.com", Role: entity.RoleMember, TokenHash: "secret"}}
	const row = `{"invitation":{"id":"00000000003","email":"cy@example.com","role":"member","invitedBy":"00000000000","createdAt":"0001-01-01T00:00:00Z","expiresAt":"0001-01-01T00:00:00Z"}`
	for link, want := range map[string]string{"": row + "}", "https://app/x#t": row + `,"link":"https://app/x#t"}`} {
		sent.Link = link
		if got, _ := json.Marshal(SentToView(sent)); string(got) != want {
			t.Errorf("answers %s, want %s", got, want)
		}
	}
}

// Whom an invitation is to sees its founder's name for Personal, and no whole
// address of anybody.
func TestOffers(t *testing.T) {
	o := model.Offer{AccountID: 7, Name: "Personal", Invitation: model.Invitation{ID: 3, OrganizationID: 70, Email: "cy@example.com", Role: model.RoleMember, InvitedBy: 8, ExpiresAt: at}}
	people := map[int64]entity.Account{7: {ID: 7, Name: "Ada", Email: "ada@example.com"}, 8: {ID: 8, Name: "Bob"}}
	got := OfferToEntity(o, people)
	if want := (entity.Invited{ID: 3, AccountID: 7, OrganizationName: "Ada", InvitedByName: "Bob", Role: entity.RoleMember, Email: "c•••@example.com", ExpiresAt: at}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	people[7] = entity.Account{ID: 7, Email: "ada@example.com"}
	if name := OfferToEntity(o, people).OrganizationName; name != "a•••@example.com" {
		t.Errorf("a founder with no name: %s", name)
	}
	// A provider that tells no name leaves the address for one.
	people[7] = entity.Account{ID: 7, Name: "Ada@example.com"}
	people[8] = people[7]
	if got := OfferToEntity(o, people); got.OrganizationName != "a•••@example.com" || got.InvitedByName != "a•••@example.com" {
		t.Errorf("a name that is an address: %+v", got)
	}
	o.Name = "Acme"
	if name := OfferToEntity(o, people).OrganizationName; name != "Acme" {
		t.Errorf("one with a name of its own: %s", name)
	}
	const rest = `"organizationName":"Ada","invitedByName":"Bob","role":"member","email":"c•••@example.com","expiresAt":"2026-12-25T09:00:00Z"}`
	if body, _ := json.Marshal(InvitedToView(got, false)); string(body) != "{"+rest {
		t.Errorf("for anybody: %s", body)
	}
	if body, _ := json.Marshal(InvitedListToView([]entity.Invited{got})); string(body) != `{"invitations":[{"id":"00000000003",`+rest+"]}" {
		t.Errorf("theirs: %s", body)
	}
	if body, _ := json.Marshal(InvitedListToView(nil)); string(body) != `{"invitations":[]}` {
		t.Errorf("none: %s", body)
	}
}

func TestRemoveRequestToConnections(t *testing.T) {
	since := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	got, ok := RemoveRequestToConnections(view.RemoveRequest{RenewMachines: []view.ShownMachine{{ID: "00000000005", ConnectedSince: since}, {ID: "00000000006"}}})
	if !ok || !slices.Equal(got, []addon.Connection{{MachineID: 5, Since: since}, {MachineID: 6}}) {
		t.Errorf("%v, %v", got, ok)
	}
	if got, ok := RemoveRequestToConnections(view.RemoveRequest{}); !ok || len(got) != 0 {
		t.Errorf("none named: %v, %v", got, ok)
	}
	// An id is as the server lists it.
	for _, id := range []string{"", "old-mac", "00000000005!", "5", "00000000000"} {
		if got, ok := RemoveRequestToConnections(view.RemoveRequest{RenewMachines: []view.ShownMachine{{ID: "00000000005"}, {ID: id}}}); ok || got != nil {
			t.Errorf("%q: %v, %v", id, got, ok)
		}
	}
}
