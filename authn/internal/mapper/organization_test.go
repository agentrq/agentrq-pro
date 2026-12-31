// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
)

var at = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

// What is stored for a plan or a role never changes.
func TestPlansAndRolesAreStored(t *testing.T) {
	for p, want := range map[entity.Plan]model.Plan{entity.PlanFree: 1, entity.PlanUnknown: 0} {
		if got := PlanToModel(p); got != want || PlanToEntity(got) != p {
			t.Errorf("plan %s is stored as %d and read as %s", p, got, PlanToEntity(got))
		}
	}
	if got := PlanToModel(entity.PlanLicensed); got != 0 {
		t.Errorf("the server's license is stored as plan %d", got)
	}
	for r, want := range map[entity.Role]model.Role{entity.RoleAdmin: 1, entity.RoleMember: 2, entity.RoleUnknown: 0} {
		if got := RoleToModel(r); got != want || RoleToEntity(got) != r {
			t.Errorf("role %s is stored as %d and read as %s", r, got, RoleToEntity(got))
		}
	}
}

func TestLicenseTypeToEntity(t *testing.T) {
	for typ, want := range map[string]entity.LicenseType{
		"commercial": entity.LicenseCommercial, "polyform-noncommercial": entity.LicenseNoncommercial, "": entity.LicenseUnknown, "another": entity.LicenseUnknown,
	} {
		if got := LicenseTypeToEntity(typ); got != want {
			t.Errorf("a %q key is %q, want %q", typ, got, want)
		}
	}
}

// The default membership has the account's id for its own.
func TestPersonalToModel(t *testing.T) {
	want := model.Personal{
		Organization: model.Organization{ID: 70, CreatedAt: at, UpdatedAt: at, Name: "Personal", Plan: 1},
		Member:       model.Member{ID: 7, CreatedAt: at, OrganizationID: 70, UserID: 7, Role: 1},
	}
	if got := PersonalToModel(entity.NewPersonal(70, 7, at)); got != want {
		t.Errorf("stored as %+v, want %+v", got, want)
	}
}

// The founder of an organization made beside their Personal one has an account
// of its own in it.
func TestFoundedToModel(t *testing.T) {
	want := model.Personal{
		Organization: model.Organization{ID: 71, CreatedAt: at, UpdatedAt: at, Name: "Personal", Plan: 1},
		Member:       model.Member{ID: 710, CreatedAt: at, OrganizationID: 71, UserID: 7, Role: 1, Founded: true},
	}
	if got := FoundedToModel(entity.NewPersonal(71, 7, at), 710); got != want {
		t.Errorf("stored as %+v, want %+v", got, want)
	}
}

func TestUnsubscribedToView(t *testing.T) {
	if got := UnsubscribedToView(entity.Workplace{}, "/billing"); got != nil {
		t.Errorf("none is %+v", got)
	}
	got := UnsubscribedToView(entity.Workplace{AccountID: 8, Name: "Acme"}, "/billing")
	if got == nil || *got != (view.Unsubscribed{AccountID: "00000000008", Name: "Acme", URL: "/billing"}) {
		t.Errorf("%+v", got)
	}
}

func TestOrganizationToEntity(t *testing.T) {
	ada := entity.Account{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}
	got := OrganizationToEntity(model.Organization{ID: 70, Name: "Personal", Plan: 1, CreatedAt: at},
		[]model.Member{{ID: 7, UserID: 7, Role: 1, CreatedAt: at}, {ID: 71, UserID: 8, Role: 2}}, map[int64]entity.Account{7: ada})
	want := entity.Organization{ID: 70, Name: "Personal", Plan: entity.PlanFree, CreatedAt: at, Members: []entity.Member{
		{Account: ada, Role: entity.RoleAdmin, JoinedAt: at, Founder: true}, {Account: entity.Account{ID: 8}, Role: entity.RoleMember},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read as %+v, want %+v", got, want)
	}
}

func TestJoinedToEntity(t *testing.T) {
	want := entity.Workplace{AccountID: 90, Name: "Acme", Role: entity.RoleMember}
	if got := JoinedToEntity(model.Joined{AccountID: 90, OwnerID: 7, Name: "Acme", Role: 2}); got != want {
		t.Errorf("read as %+v, want %+v", got, want)
	}
}

func TestWorkplacesToView(t *testing.T) {
	for want, ws := range map[string][]entity.Workplace{
		`{"accounts":[{"accountId":"00000000007","name":"Personal","role":"admin","founder":true},{"accountId":"00000000008","name":"Bob","role":"member"}],"canCreate":false}`: {
			{AccountID: 7, Name: "Personal", Role: entity.RoleAdmin, Founder: true}, {AccountID: 8, Name: "Bob", Role: entity.RoleMember},
		},
		`{"accounts":[],"canCreate":false}`: nil,
	} {
		if got, _ := json.Marshal(WorkplacesToView(ws)); string(got) != want {
			t.Errorf("answered %s, want %s", got, want)
		}
	}
}

func TestOrganizationToView(t *testing.T) {
	for want, o := range map[string]entity.Organization{
		`{"organization":{"id":"00000000018","name":"Personal","plan":"licensed","invitePeople":true,"people":2,"invited":1,"seats":5,"seatsUnknown":true,"ordered":4,"members":[{"userId":"00000000007","name":"Ada","email":"ada@example.com","picture":"/p","role":"admin","founder":true,"joinedAt":"2027-01-02T03:04:05Z"}]}}`: {
			ID: 70, Name: "Personal", Plan: entity.PlanLicensed, Inviting: true, Places: entity.Places{In: 1, Invited: 1, Seats: 5, SeatsUnknown: true, Ordered: 4},
			Members: []entity.Member{{Account: entity.Account{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}, Role: entity.RoleAdmin, Founder: true, JoinedAt: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)}},
		},
		`{"organization":{"id":"00000000001","name":"","plan":"licensed","licenseType":"noncommercial","invitePeople":false,"people":0,"invited":0,"seats":0,"members":[]}}`: {ID: 1, Plan: entity.PlanLicensed, LicenseType: entity.LicenseNoncommercial},
		`{"organization":{"id":"00000000001","name":"","plan":"unknown","invitePeople":false,"people":0,"invited":0,"seats":0,"members":[]}}`:                                {ID: 1},
	} {
		if got, _ := json.Marshal(OrganizationToView(o)); string(got) != want {
			t.Errorf("answered %s, want %s", got, want)
		}
	}
}
