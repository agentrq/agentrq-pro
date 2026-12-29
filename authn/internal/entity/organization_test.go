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
		name   string
		theirs bool
		owner  Account
		want   string
	}{
		{PersonalName, true, ada, PersonalName},
		{PersonalName, false, ada, "Ada"},
		{PersonalName, false, Account{ID: 7, Email: ada.Email}, ada.Email},
		{"Acme", false, ada, "Acme"},
		{"Acme", true, ada, "Acme"},
	} {
		want := Workplace{AccountID: 90, Name: c.want, Role: RoleMember}
		if got := (Workplace{AccountID: 90, Name: c.name, Role: RoleMember}).NamedFor(c.theirs, c.owner); got != want {
			t.Errorf("%s of %+v, theirs %v, is shown as %+v, want %+v", c.name, c.owner, c.theirs, got, want)
		}
	}
}

func TestNewPersonal(t *testing.T) {
	at := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	want := Organization{ID: 70, Name: "Personal", Plan: PlanFree, CreatedAt: at, Members: []Member{{Account: Account{ID: 7}, Role: RoleAdmin, Founder: true}}}
	if got := NewPersonal(70, 7, at); !reflect.DeepEqual(got, want) {
		t.Errorf("made %+v, want %+v", got, want)
	}
}

func TestOrganizationNamedFor(t *testing.T) {
	ada := Member{Account: Account{ID: 7, Name: "Ada"}, Role: RoleAdmin, Founder: true}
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
		if got := personal.NamedFor(c.person).Name; got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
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
