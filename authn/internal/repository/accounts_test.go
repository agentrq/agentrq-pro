// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"fmt"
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

// Everybody with an account, and nobody whose account is deleted.
func TestPeople(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccount(7, "ada@example.com", nil)
		s.addAccount(8, "gone@example.com", &at)
		var people []struct {
			ID    int64
			Email string
		}
		if s.must(People(s.db).Scan(&people).Error); len(people) != 1 || people[0].ID != 7 || people[0].Email != "ada@example.com" {
			t.Errorf("the people are %+v", people)
		}
	})
}

// An account in an organization is the person's under its own id, before and
// after they are out. What counts or finds people leaves it out.
func TestAccountsInOrganizations(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccount(7, "ada@example.com", nil)
		s.addAccount(8, "bob@example.com", nil)
		s.addAccount(9, "gone@example.com", &at)
		s.must(s.db.Create(&[]model.Member{
			{ID: 7, OrganizationID: 70, UserID: 7},
			{ID: 90, OrganizationID: 70, UserID: 8},
			{ID: 93, OrganizationID: 70, UserID: 9},
		}).Error)
		s.must(s.db.Create(&model.Frozen{ID: 91, OrganizationID: 80, UserID: 8}).Error)
		for id, email := range map[int64]string{7: "ada@example.com", 8: "bob@example.com", 90: "bob@example.com", 91: "bob@example.com"} {
			if a, err := (Accounts{}).Get(s.db, id); err != nil || a.ID != id || a.Email != email {
				t.Errorf("account %d is %d %q, %v", id, a.ID, a.Email, err)
			}
			if err := (Accounts{}).Lock(s.db, id); err != nil {
				t.Errorf("account %d not held: %v", id, err)
			}
		}
		// A deleted person has none, and there is none nobody has.
		for _, id := range []int64{9, 93, 5} {
			if _, err := (Accounts{}).Get(s.db, id); !errors.Is(err, addon.ErrNotFound) {
				t.Errorf("account %d: %v", id, err)
			}
		}
		if err := (Accounts{}).Lock(s.db, 5); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("account 5 held: %v", err)
		}
		// Theirs is held by their row, as the person's own is.
		if err := (Accounts{}).Lock(s.db, 93); err != nil {
			t.Errorf("account 93 not held: %v", err)
		}
		listed := func(ids []int64, want ...string) {
			t.Helper()
			as, err := (Accounts{}).List(s.db, ids)
			var got []string
			for _, a := range as {
				got = append(got, fmt.Sprint(a.ID, " ", a.Email))
			}
			slices.Sort(got)
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("%v listed as %q, %v, want %q", ids, got, err, want)
			}
		}
		listed([]int64{7, 90, 91, 90, 9, 93, 5}, "7 ada@example.com", "90 bob@example.com", "91 bob@example.com")
		listed([]int64{90, 91}, "90 bob@example.com", "91 bob@example.com")
		listed([]int64{7}, "7 ada@example.com")
		listed([]int64{5}, []string(nil)...)
		// More than one read of whose they are.
		many := make([]int64, inOrganizations+1)
		for i := range many {
			many[i] = int64(1_000_000 + i)
		}
		listed(append(many, 90), "90 bob@example.com")

		if n, err := (Accounts{}).Count(s.db); n != 2 || err != nil {
			t.Errorf("%d people, %v", n, err)
		}
		if ids, err := (Accounts{}).IDs(s.db, 0, 10); !slices.Equal(ids, []int64{7, 8}) || err != nil {
			t.Errorf("the people are %v, %v", ids, err)
		}
	})
}

// A read that failed is no answer, wherever it fails.
func TestAccountsInOrganizationsNotRead(t *testing.T) {
	s := newSQLite(t)
	s.addAccount(8, "bob@example.com", nil)
	s.must(s.db.Create(&model.Member{ID: 90, OrganizationID: 70, UserID: 8}).Error)
	for _, c := range []struct {
		name, op string
		nth      int
		read     func() error
	}{
		{"whose it is, got", "row", 1, func() error { _, err := Accounts{}.Get(s.db, 90); return err }},
		{"whose it is, listed", "row", 1, func() error { _, err := Accounts{}.List(s.db, []int64{90}); return err }},
		{"its person, listed", "query", 2, func() error { _, err := Accounts{}.List(s.db, []int64{90}); return err }},
		{"held", "update", 1, func() error { return Accounts{}.Lock(s.db, 90) }},
		{"whose it is, to hold", "row", 1, func() error { return Accounts{}.Lock(s.db, 90) }},
	} {
		stop := s.fail(c.op, c.nth)
		if err := c.read(); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", c.name, err)
		}
		stop()
	}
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
