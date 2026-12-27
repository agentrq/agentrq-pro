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

func TestNewPersonal(t *testing.T) {
	at := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	want := Organization{ID: 70, Name: "Personal", Plan: PlanFree, CreatedAt: at, Members: []Member{{Account: Account{ID: 7}, Role: RoleAdmin}}}
	if got := NewPersonal(70, 7, at); !reflect.DeepEqual(got, want) {
		t.Errorf("made %+v, want %+v", got, want)
	}
}
