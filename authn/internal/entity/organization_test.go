// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"reflect"
	"testing"
	"time"
)

// The names are the API's: never change one.
func TestPlansAndRolesAreNamed(t *testing.T) {
	for got, want := range map[string]string{
		PlanFree.String(): "free", PlanLicensed.String(): "licensed", PlanUnknown.String(): "unknown",
		LicenseCommercial.String(): "commercial", LicenseNoncommercial.String(): "noncommercial", LicenseUnknown.String(): "",
		RoleAdmin.String(): "admin", RoleMember.String(): "member", Role(9).String(): "unknown",
	} {
		if got != want {
			t.Errorf("named %q, want %q", got, want)
		}
	}
}

// Another person's organization goes by its owner until it has a name.
func TestWorkplaceNamedFor(t *testing.T) {
	ada := Account{ID: 7, Name: "Ada", Email: "ada@example.com"}
	for _, c := range []struct {
		name  string
		user  int64
		owner Account
		want  string
	}{
		{PersonalName, 7, ada, PersonalName},
		{PersonalName, 8, ada, "Ada"},
		{PersonalName, 8, Account{ID: 7, Email: ada.Email}, ada.Email},
		{"Acme", 8, ada, "Acme"},
		{"Acme", 7, ada, "Acme"},
	} {
		want := Workplace{AccountID: 7, Name: c.want, Role: RoleMember}
		if got := (Workplace{AccountID: 7, Name: c.name, Role: RoleMember}).NamedFor(c.user, c.owner); got != want {
			t.Errorf("%s of %+v is shown to %d as %+v, want %+v", c.name, c.owner, c.user, got, want)
		}
	}
}

func TestNewPersonal(t *testing.T) {
	at := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	want := Organization{ID: 70, Name: "Personal", Plan: PlanFree, CreatedAt: at, Members: []Member{{Account: Account{ID: 7}, Role: RoleAdmin}}}
	if got := NewPersonal(70, 7, at); !reflect.DeepEqual(got, want) {
		t.Errorf("made %+v, want %+v", got, want)
	}
}

func TestOrganizationNamedFor(t *testing.T) {
	ada := Member{Account: Account{ID: 7, Name: "Ada"}, Role: RoleAdmin}
	bob := Member{Account: Account{ID: 8, Name: "Bob"}, Role: RoleMember}
	personal := Organization{ID: 70, Name: PersonalName, Members: []Member{bob, ada}}

	for _, c := range []struct {
		name   string
		person int64
		want   string
	}{
		{"one's own stays Personal", 7, PersonalName},
		{"another's goes by whose it is", 8, "Ada"},
	} {
		if got := personal.NamedFor(c.person, 7).Name; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// A member is no admin, and neither is somebody who is not in it.
func TestIsAdmin(t *testing.T) {
	o := Organization{Members: []Member{{Account: Account{ID: 7}, Role: RoleAdmin}, {Account: Account{ID: 8}, Role: RoleMember}}}
	for id, want := range map[int64]bool{7: true, 8: false, 9: false} {
		if got := o.IsAdmin(id); got != want {
			t.Errorf("%d is an admin: %v, want %v", id, got, want)
		}
	}
}

// By itself a Personal organization goes by whose it is.
func TestCalled(t *testing.T) {
	for _, c := range [][3]string{{"Acme", "Gail", "Acme"}, {PersonalName, "Gail", "Gail’s organization"}, {PersonalName, "", PersonalName}} {
		if got := Called(c[0], c[1]); got != c[2] {
			t.Errorf("%q of %q is called %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
