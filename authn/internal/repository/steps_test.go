// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

func organizationRow(id int64) model.Organization {
	return model.Organization{ID: id, CreatedAt: at, UpdatedAt: at, Name: "Personal", Plan: model.PlanFree}
}

func memberRow(id, organization, user int64, role model.Role) model.Member {
	return model.Member{ID: id, CreatedAt: at, OrganizationID: organization, UserID: user, Role: role}
}

// count is how many memberships and organizations there are.
func count(s *store) string {
	s.t.Helper()
	var members, organizations int64
	s.must(s.db.Model(&model.Member{}).Count(&members).Error)
	s.must(s.db.Model(&model.Organization{}).Count(&organizations).Error)
	return fmt.Sprint(members, " ", organizations)
}

// A transaction does all of its steps or none; one of the server's takes what
// runs in it for its own.
func TestTransaction(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		undone := errors.New("undone")
		add := func(id int64) func(Repository) error {
			return func(r Repository) error {
				s.must(r.HoldWrites(ctx))
				s.must(r.CreateOrganization(ctx, organizationRow(id)))
				return undone
			}
		}
		for _, run := range []func(context.Context, func(Repository) error) error{s.Transaction, s.SnapshotTransaction} {
			if err := run(ctx, add(1)); !errors.Is(err, undone) || count(s) != "0 0" {
				t.Errorf("%v, %s", err, count(s))
			}
		}
		s.must(s.db.Transaction(func(tx *gorm.DB) error {
			if ContextOf(tx) != tx.Statement.Context {
				t.Error("not the transaction's context")
			}
			if err := Within(tx).Transaction(ctx, add(2)); !errors.Is(err, undone) {
				t.Errorf("%v", err)
			}
			// Not said to be the server's, it takes back its own steps.
			r := New(Params{DB: func(context.Context) *gorm.DB { return tx }, Accounts: AccountIDs})
			if err := r.Transaction(ctx, add(3)); !errors.Is(err, undone) {
				t.Errorf("%v", err)
			}
			return nil
		}))
		var ids []int64
		s.must(Organizations(s.db).Order("id").Pluck("id", &ids).Error)
		if !slices.Equal(ids, []int64{2}) {
			t.Errorf("stored %v", ids)
		}
	})
}

func TestOrganizationSteps(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(7, 8)
		if missing, err := s.ListAccountsWithoutPersonal(ctx); !slices.Equal(missing, []int64{7, 8}) || err != nil {
			t.Errorf("%v, %v", missing, err)
		}
		// A guest is none of them, unless they have their own all the same.
		if _, err := s.GetGuest(ctx, 8); !errors.Is(err, ErrNotFound) {
			t.Errorf("no guest: %v", err)
		}
		saved := func(when string, invitation, want int64) {
			t.Helper()
			s.must(s.SaveGuest(ctx, model.Guest{ID: 8, CreatedAt: at, InvitationID: invitation}))
			if g, err := s.GetGuest(ctx, 8); g.InvitationID != want || g.ID != 8 || err != nil {
				t.Errorf("%s: %+v, %v", when, g, err)
			}
		}
		saved("a guest", 5, 5)
		saved("with another invitation", 6, 6)
		if gone, err := s.DeleteUndecided(ctx, 8); !gone || err != nil {
			t.Errorf("undecided: %v, %v", gone, err)
		}
		saved("again", 5, 5)
		is := func(when string, id int64, want bool) {
			t.Helper()
			if none, err := s.HasNone(ctx, id); none != want || err != nil {
				t.Errorf("%s: %v, %v", when, none, err)
			}
		}
		is("a guest", 8, true)
		is("no guest", 7, false)
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(8, 88, 8, model.RoleAdmin)}))
		is("with their own beside the row", 8, false)
		s.must(s.DeleteMemberships(ctx, 8))
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(600, 88, 8, model.RoleMember)}))
		is("in another", 8, true)
		s.must(s.DeleteMemberships(ctx, 8))
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(8, 89, 8, model.RoleAdmin)}))
		s.must(s.CreateOrganizations(ctx, []model.Organization{organizationRow(89)}))
		is("with their own", 8, false)
		if _, err := s.SaveDeleted(ctx, 89, at); err != nil {
			t.Error(err)
		}
		is("with their own deleted", 8, true)
		s.must(s.DeleteGuest(ctx, 8))
		is("with their own deleted and no row", 8, true)
		s.must(s.SaveGuest(ctx, model.Guest{ID: 8, CreatedAt: at, InvitationID: 6}))
		s.must(s.DeleteOrganization(ctx, 89))
		s.must(s.DeleteMemberships(ctx, 8))
		s.must(s.SaveDecided(ctx, 8))
		saved("decided", 6, 0)
		if gone, err := s.DeleteUndecided(ctx, 8); gone || err != nil {
			t.Errorf("decided: %v, %v", gone, err)
		}
		if missing, err := s.ListAccountsWithoutPersonal(ctx); !slices.Equal(missing, []int64{7}) || err != nil {
			t.Errorf("beside a guest: %v, %v", missing, err)
		}
		if c, err := s.CountPersonal(ctx); c.Accounts != 1 || err != nil {
			t.Errorf("beside a guest: %+v, %v", c, err)
		}
		if made, err := s.CreateMember(ctx, memberRow(7, 70, 7, model.RoleAdmin)); !made || err != nil {
			t.Errorf("%v, %v", made, err)
		}
		if made, err := s.CreateMember(ctx, memberRow(7, 71, 7, model.RoleAdmin)); made || err != nil {
			t.Errorf("again: %v, %v", made, err)
		}
		s.must(s.CreateOrganization(ctx, organizationRow(70)))
		s.must(s.CreateMembers(ctx, []model.Member{memberRow(7, 72, 7, model.RoleAdmin), memberRow(8, 80, 8, model.RoleAdmin)}))
		s.must(s.CreateOrganizations(ctx, []model.Organization{organizationRow(80)}))
		if c, err := s.CountPersonal(ctx); c != (model.Counts{Accounts: 2, Members: 2, Organizations: 2}) || err != nil {
			t.Errorf("%+v, %v", c, err)
		}
		s.must(s.DeleteGuest(ctx, 8))
		if _, err := s.GetGuest(ctx, 8); !errors.Is(err, ErrNotFound) {
			t.Errorf("a guest no longer: %v", err)
		}
		for id, want := range map[int64]int64{7: 1, 9: 0} {
			if n, err := s.CountAccounts(ctx, id); n != want || err != nil {
				t.Errorf("accounts %d: %d, %v", id, n, err)
			}
			if n, err := s.CountMembers(ctx, id); n != want || err != nil {
				t.Errorf("members %d: %d, %v", id, n, err)
			}
		}
		s.must(s.SaveMemberID(ctx, 8, 9))
		s.must(s.SaveMemberUser(ctx, 8, 9))
		if id, err := s.GetPersonalID(ctx, 9); id != 80 || err != nil {
			t.Errorf("%d, %v", id, err)
		}
		if _, err := s.GetPersonalID(ctx, 8); !errors.Is(err, ErrNotFound) {
			t.Errorf("%v", err)
		}
		s.must(s.DeleteMembersOf(ctx, 80))
		s.must(s.DeleteOrganization(ctx, 80))
		if got := count(s); got != "1 1" {
			t.Errorf("%s", got)
		}
		s.must(s.DeleteMemberships(ctx, 7))
		if got := count(s); got != "0 1" {
			t.Errorf("%s", got)
		}
		for _, want := range []bool{false, true} {
			one, err := s.HasAccount(ctx, 5)
			any_, err2 := s.HasAccounts(ctx)
			if one != want || any_ != want || err != nil || err2 != nil {
				t.Errorf("%v, %v, %v, %v", one, any_, err, err2)
			}
			if !want {
				s.addAccount(5, "a@b", nil)
			}
		}
	})
}

func TestTablesSteps(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		tables := NewTables(s.db, func(tx *gorm.DB) error { return nil })
		must := s.must
		has := func(of func(context.Context, string) (bool, error), name string, want bool) {
			t.Helper()
			if got, err := of(ctx, name); got != want || err != nil {
				t.Errorf("%s: %v, %v", name, got, err)
			}
		}
		has(tables.HasTable, addon.AccountsTable, true)
		has(tables.HasView, addon.AccountsTable, false)
		must(s.db.Table("users").Create(map[string]any{"id": 1, "email": RootEmail}).Error)
		must(s.db.Table("users").Create(map[string]any{"id": 20, "email": "ada@b", "name": "Ada"}).Error)
		must(s.db.Table("users").Create(map[string]any{"id": 21, "email": "bob@b", "deleted_at": at}).Error)
		must(tables.Transaction(ctx, func(tx Tables) error {
			must(tx.Lock(ctx))
			must(tx.HoldTables(ctx, true))
			return nil
		}))
		if n, err := tables.CountPeople(ctx); n != 2 || err != nil {
			t.Errorf("%d, %v", n, err)
		}
		if n, err := tables.CountOtherPeople(ctx, "ada@b"); n != 1 || err != nil {
			t.Errorf("%d, %v", n, err)
		}
		if ids, err := tables.ListPeople(ctx, 1); !slices.Equal(ids, []int64{20}) || err != nil {
			t.Errorf("%v, %v", ids, err)
		}
		if n, err := tables.CountRoot(ctx); n != 1 || err != nil {
			t.Errorf("%d, %v", n, err)
		}
		if columns, err := tables.ListColumns(ctx); !slices.Contains(columns, "email") || err != nil {
			t.Errorf("%v, %v", columns, err)
		}
		if made, err := tables.GetRootMade(ctx); !made.IsZero() || err != nil {
			t.Errorf("%v, %v", made, err)
		}
		must(s.db.Exec("INSERT INTO root_accounts VALUES (1, ?)", at).Error)
		if made, err := tables.GetRootMade(ctx); !made.Equal(at) || err != nil {
			t.Errorf("%v, %v", made, err)
		}
		must(tables.CopyAccounts(ctx, addon.AccountsTable, model.AccountsTable))
		if c, err := tables.CountCopied(ctx, model.AccountsTable); c != (model.Copied{Accounts: 2, Deleted: 1}) || err != nil {
			t.Errorf("%+v, %v", c, err)
		}
		if n, err := tables.CountAccounts(ctx); n != 2 || err != nil {
			t.Errorf("%d, %v", n, err)
		}
		if any_, err := tables.HasAccounts(ctx); !any_ || err != nil {
			t.Errorf("%v, %v", any_, err)
		}
		differ := func(want ...int64) {
			t.Helper()
			if ids, err := tables.ListDiffering(ctx, addon.AccountsTable, model.AccountsTable, 5); !slices.Equal(ids, want) || err != nil {
				t.Errorf("%v, %v, want %v", ids, err, want)
			}
		}
		differ()
		must(s.db.Exec("UPDATE addon_authn_users SET name = 'Eve' WHERE id = 20").Error)
		differ(20)

		// What uses a table, and what is only near it.
		must(s.db.Exec("CREATE VIEW people AS SELECT id FROM users").Error)
		must(s.db.Exec("CREATE VIEW elsewhere AS SELECT 1 AS n").Error)
		views, breaks, err := tables.ListViews(ctx, addon.AccountsTable)
		must(err)
		uses, err := tables.ListUses(ctx, addon.AccountsTable)
		must(err)
		if s.db.Name() == "sqlite" {
			if !breaks || !slices.Equal(views, []model.View{{Name: "elsewhere"}, {Name: "people", Uses: true}}) || len(uses) != 0 {
				t.Errorf("%v, %v", views, uses)
			}
			must(s.db.Exec("CREATE TRIGGER audit AFTER UPDATE ON users BEGIN SELECT 1; END").Error)
			must(s.db.Exec("CREATE TRIGGER other AFTER UPDATE ON addon_authn_members BEGIN SELECT 1; END").Error)
			if uses, err := tables.ListUses(ctx, addon.AccountsTable); !slices.Equal(uses, []string{"trigger audit"}) || err != nil {
				t.Errorf("%v, %v", uses, err)
			}
			must(s.db.Exec("DROP TRIGGER audit").Error)
		} else if breaks || len(views) != 0 || !slices.Equal(uses, []string{"view people"}) {
			t.Errorf("%v, %v", views, uses)
		}
		has(tables.HasView, "people", true)
		if !tables.ViewReadable(ctx, "people") || tables.ViewReadable(ctx, "nobody") {
			t.Error("readable")
		}
		must(s.db.Exec("DROP VIEW people").Error)
		if err := tables.DropTable(ctx, "nothing_of_that_name"); err == nil {
			t.Error("dropped what is not there")
		}
		must(tables.DropTable(ctx, addon.AccountsTable))
		has(tables.HasTable, addon.AccountsTable, false)
		must(tables.CreateServerTable(ctx))
		made := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		must(tables.CreateServerAccount(ctx, model.ServerAccount{ID: 1, CreatedAt: made, UpdatedAt: made, Email: RootEmail, Name: RootName}))
		if n, err := tables.CountRoot(ctx); n != 1 || err != nil {
			t.Errorf("%d, %v", n, err)
		}
		tables.Close()
		if _, err := tables.CountRoot(ctx); err == nil {
			t.Error("left open")
		}
	})
}

// A step that cannot read says so.
func TestStepsNotRead(t *testing.T) {
	s := newSQLite(t)
	tables := NewTables(s.db, nil)
	for name, step := range map[string]struct {
		op string
		do func() error
	}{
		"the views": {"row", func() error { _, _, err := tables.ListViews(ctx, "users"); return err }},
		"the uses":  {"row", func() error { _, err := tables.ListUses(ctx, "users"); return err }},
		"has none":  {"row", func() error { _, err := s.HasNone(ctx, 7); return err }},
		"deleted":   {"row", func() error { _, err := s.GetDeleted(ctx, 7); return err }},
		"a guest":   {"query", func() error { _, err := s.GetGuest(ctx, 7); return err }},
	} {
		stop := s.fail(step.op, 1)
		if err := step.do(); !errors.Is(err, errDown) {
			t.Errorf("%s: %v", name, err)
		}
		stop()
	}
	if _, err := s.GetOrganization(ctx, 5); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
}
