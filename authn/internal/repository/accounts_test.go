// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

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

func TestAccountsNotRead(t *testing.T) {
	s := newSQLite(t)
	defer s.fail("query", 1)()
	_, one := Accounts{}.Get(s.db, 7)
	_, many := Accounts{}.List(s.db, []int64{7})
	for _, err := range []error{one, many, CheckNew(s.db, 7)} {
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

// A sign-up beside the add-on's accounts is refused; root's never.
func TestCheckNew(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		check := func(when string, id int64, want error) {
			t.Helper()
			if err := s.db.Transaction(func(tx *gorm.DB) error { return CheckNew(tx, id) }); !errors.Is(err, want) || want == nil && err != nil {
				t.Errorf("%s: %v, want %v", when, err, want)
			}
		}
		check("nobody moved", 9, nil)
		s.addAccount(7, "a", &at)
		check("one that is there", 7, nil)
		check("one that is not", 9, ErrAccountsElsewhere)
		check("root", 1, nil)
		stop := s.fail("query", 2)
		check("others not read", 9, errDown)
		stop()
	})
}

func TestAccountTables(t *testing.T) {
	if (model.Account{}).TableName() != "addon_authn_users" || (model.ServerAccount{}).TableName() != addon.AccountsTable {
		t.Error("the accounts' tables are not the ones the move names")
	}
}
