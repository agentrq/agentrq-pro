// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

// Of the organizations a person is in, those that they founded, their Personal
// one and any other, that are not deleted.
func TestListFounded(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 1, 2, 3, 4)
		for _, m := range [][4]int64{{10, 1, 10, 0}, {210, 2, 10, 1}, {11, 3, 11, 0}, {310, 3, 10, 0}, {410, 4, 10, 1}} {
			must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (?, ?, ?, ?, 1, ?)", m[0], now, m[1], m[2], m[3] == 1).Error)
		}
		for id := range int64(4) {
			must(t, db.Create(&model.Subscription{OrganizationID: id + 1}).Error)
		}
		must(t, db.Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE id = 4", now).Error)
		got, err := r.ListFounded(ctx, 10)
		if err != nil || len(got) != 2 || got[0].OrganizationID != 1 || got[1].OrganizationID != 2 {
			t.Errorf("%+v, %v", got, err)
		}
		if got, err := r.ListFounded(ctx, 12); err != nil || len(got) != 0 {
			t.Errorf("nobody's: %+v, %v", got, err)
		}
	})
}
