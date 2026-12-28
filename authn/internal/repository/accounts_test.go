// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

func (s *store) addAccount(id int64, email string, deletedAt *time.Time) {
	s.t.Helper()
	s.must(Accounts{}.Create(s.db, addon.Account{ID: id, CreatedAt: at, UpdatedAt: at, Email: email, DeletedAt: deletedAt}))
}

// The add-on's store is what the server takes one to be.
func TestAccounts(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) { addontest.CheckAccounts(t, s.db, Accounts{}) })
}

// Addresses that differ in case alone are two accounts, and the older one is
// found by either.
func TestAccountsThatDifferInCase(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccount(8, "ada@example.com", nil)
		s.addAccount(7, "Ada@example.com", nil)
		if a, err := (Accounts{}).ByEmailFold(s.db, "ADA@example.com"); err != nil || a.ID != 7 {
			t.Errorf("found %d, %v", a.ID, err)
		}
		if a, err := (Accounts{}).ByEmail(s.db, "ada@example.com"); err != nil || a.ID != 8 {
			t.Errorf("found %d by its own, %v", a.ID, err)
		}
	})
}

// The ids come in pages, each account once and none that is deleted.
func TestAccountsIDs(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		for id, deletedAt := range map[int64]*time.Time{9: nil, 7: nil, 8: &at, 10: nil} {
			s.addAccount(id, string(rune('a'+id)), deletedAt)
		}
		for after, want := range map[int64][]int64{0: {7, 9}, 9: {10}, 10: nil} {
			if ids, err := (Accounts{}).IDs(s.db, after, 2); !slices.Equal(ids, want) || err != nil {
				t.Errorf("after %d: %v, %v, want %v", after, ids, err, want)
			}
		}
	})
}

func TestAccountsNotRead(t *testing.T) {
	s := newSQLite(t)
	defer s.fail("query", 1)()
	_, one := Accounts{}.Get(s.db, 7)
	_, many := Accounts{}.List(s.db, []int64{7})
	for _, err := range []error{one, many} {
		if !errors.Is(err, errDown) {
			t.Errorf("not read: %v", err)
		}
	}
}

// Everybody has an organization but the deleted, and root, who has no row.
func TestAccountIDs(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccount(7, "a", nil)
		s.addAccount(8, "b", &at)
		var ids []int64
		s.must(s.db.Table("(?) AS a", AccountIDs(s.db)).Where("a.id > ?", 0).Order("a.id").Pluck("a.id", &ids).Error)
		if !slices.Equal(ids, []int64{1, 7}) {
			t.Errorf("the accounts are %v", ids)
		}
	})
}

func TestAccountTables(t *testing.T) {
	if (model.Account{}).TableName() != "addon_authn_users" || (model.ServerAccount{}).TableName() != addon.AccountsTable {
		t.Error("the accounts' tables are not the ones the move names")
	}
}
