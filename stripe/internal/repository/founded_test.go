// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"slices"
	"testing"

	"gorm.io/gorm"
)

// The founder of an organization that is not their Personal one has an account
// of its own there, which is the organization's last to go; names are asked for
// by the person.
func TestAFoundedOrganization(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 1, 2)
		for _, m := range [][4]int64{{10, 1, 10, 0}, {210, 2, 10, 1}, {311, 2, 11, 0}} {
			must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (?, ?, ?, ?, 1, ?)", m[0], now, m[1], m[2], m[3] == 1).Error)
		}
		if id, err := r.AccountOf(ctx, 2); err != nil || id != 210 {
			t.Errorf("the founder's account is %d, %v", id, err)
		}
		if ids, err := r.ListAccountsIn(ctx, 2); err != nil || !slices.Equal(ids, []int64{311, 210}) {
			t.Errorf("the accounts are %v, %v", ids, err)
		}
		if got, err := r.ListAccountsOf(ctx, []int64{1, 2}); err != nil || len(got) != 2 || got[0].ID != 10 || got[1].ID != 10 || got[1].OrganizationID != 2 {
			t.Errorf("the founders are %+v, %v", got, err)
		}
		if org, person, err := r.OrganizationOf(ctx, 210); err != nil || org != 2 || person != 10 {
			t.Errorf("the account is of %d, %d, %v", org, person, err)
		}
	})
}
