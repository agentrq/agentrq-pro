// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// A person's own organizations are their Personal one and those they founded
// since, each with an account of its own that nothing of theirs in another
// takes with it.
func TestOwnOrganizations(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccount(7, "ada@example.com", nil)
		s.addAccount(8, "bob@example.com", nil)
		// 7 has 70 and 71, and works in 8's 80; 8 works in 71.
		for _, o := range []int64{70, 71, 80} {
			s.must(s.db.Create(&model.Organization{ID: o, CreatedAt: at, UpdatedAt: at, Name: map[int64]string{70: "Personal", 71: "Acme", 80: "Bo's"}[o], Plan: model.PlanFree}).Error)
		}
		s.must(s.db.Create(&[]model.Member{
			{ID: 7, CreatedAt: at, OrganizationID: 70, UserID: 7, Role: model.RoleAdmin},
			{ID: 710, CreatedAt: at, OrganizationID: 71, UserID: 7, Role: model.RoleAdmin, Founded: true},
			{ID: 8, CreatedAt: at, OrganizationID: 80, UserID: 8, Role: model.RoleAdmin},
			{ID: 810, CreatedAt: at, OrganizationID: 71, UserID: 8, Role: model.RoleMember},
			{ID: 730, CreatedAt: at, OrganizationID: 80, UserID: 7, Role: model.RoleMember},
		}).Error)

		own := func(want ...model.Own) {
			t.Helper()
			if got, err := s.ListOwn(ctx, 7); err != nil || !slices.Equal(got, want) {
				t.Errorf("own %+v, %v, want %+v", got, err, want)
			}
		}
		own(model.Own{OrganizationID: 70, AccountID: 7}, model.Own{OrganizationID: 71, AccountID: 710})
		joined, err := s.ListJoined(ctx, 8)
		if err != nil || len(joined) != 2 || joined[1].AccountID != 810 || joined[1].OwnerID != 7 || joined[1].Name != "Acme" {
			t.Errorf("8 works on %+v, %v", joined, err)
		}
		var founders []int64
		s.must(Founders(s.db).Order("organization_id").Pluck("id", &founders).Error)
		if !slices.Equal(founders, []int64{7, 710, 8}) {
			t.Errorf("the founders are %v", founders)
		}
		s.must(s.db.Create(&model.Invitation{ID: 3, CreatedAt: at, ExpiresAt: at.AddDate(10, 0, 0), OrganizationID: 71, Email: "c@example.com", TokenHash: "h", Role: model.RoleMember, InvitedBy: 7}).Error)
		if offer, err := s.GetOffer(ctx, "h"); err != nil || offer.AccountID != 710 || offer.OwnerID != 7 {
			t.Errorf("offered %+v, %v", offer, err)
		}

		// Theirs stay when their memberships are frozen and deleted.
		s.must(s.FreezeMemberships(ctx, 7))
		s.must(s.DeleteMemberships(ctx, 7))
		own(model.Own{OrganizationID: 71, AccountID: 710})
		var frozen []int64
		s.must(s.db.Model(&model.Frozen{}).Pluck("id", &frozen).Error)
		slices.Sort(frozen)
		if !slices.Equal(frozen, []int64{7, 730}) {
			t.Errorf("frozen %v", frozen)
		}

		for _, want := range []bool{true, false} {
			if saved, err := s.SaveDeleted(ctx, 71, at); saved != want || err != nil {
				t.Errorf("deleted: %v, %v", saved, err)
			}
		}
		own(model.Own{OrganizationID: 71, AccountID: 710, Deleted: true})
		s.must(s.TellClosed(ctx, 710))
		if got, err := s.ListToEmpty(ctx); err != nil || !slices.Equal(got, []model.Deleted{{OrganizationID: 71, AccountID: 710}}) {
			t.Errorf("to empty %+v, %v", got, err)
		}
		if got, err := s.ListDeletedAccounts(ctx); err != nil || !slices.Equal(got, []int64{710}) {
			t.Errorf("closed %v, %v", got, err)
		}
		s.must(s.DeleteOthers(ctx, 71, 710))
		var left []int64
		s.must(s.db.Model(&model.Member{}).Where("organization_id = ?", 71).Pluck("id", &left).Error)
		if !slices.Equal(left, []int64{710}) {
			t.Errorf("in it %v", left)
		}

		// Once the person is deleted too, the account is still there to empty.
		s.must(s.db.Model(&model.Account{}).Where("id = ?", 7).Update("deleted_at", at).Error)
		if a, err := (Accounts{}).Get(s.db, 710); err != nil || a.ID != 710 || a.DeletedAt != nil {
			t.Errorf("the account is %+v, %v", a, err)
		}
		if err := (Accounts{}).Lock(s.db, 710); err != nil {
			t.Errorf("not held: %v", err)
		}
		// So is that in another's organization, which goes with its data. Not
		// their own.
		if a, err := (Accounts{}).Get(s.db, 730); err != nil || a.ID != 730 || a.DeletedAt != nil {
			t.Errorf("of who was in another's: %+v, %v", a, err)
		}
		if err := (Accounts{}).Lock(s.db, 730); err != nil {
			t.Errorf("not held: %v", err)
		}
		if _, err := (Accounts{}).Get(s.db, 7); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("their own: %v", err)
		}
		unread := s.fail("query", 4)
		if _, err := (Accounts{}).Get(s.db, 730); !errors.Is(err, errDown) {
			t.Errorf("not read whether they were in another's: %v", err)
		}
		unread()
		// Nor one of an organization that was not deleted.
		s.must(s.db.Model(&model.Organization{}).Where("id = ?", 71).Update("deleted_at", nil).Error)
		if _, err := (Accounts{}).Get(s.db, 710); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("of a live one: %v", err)
		}
		stop := s.fail("query", 3)
		defer stop()
		s.must(s.db.Model(&model.Organization{}).Where("id = ?", 71).Update("deleted_at", at).Error)
		if _, err := (Accounts{}).Get(s.db, 710); !errors.Is(err, errDown) {
			t.Errorf("not read: %v", err)
		}
	})
}

// Of two who hold one person the second waits for the first. Nobody is held
// where there is no such person, and a failure is one.
func TestHoldPerson(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccount(7, "ada@example.com", nil)
		hold := func(id int64) error {
			return s.Transaction(ctx, func(r Repository) error { return r.HoldPerson(ctx, id) })
		}
		s.must(hold(7))
		s.must(hold(404))
		stop := s.fail("update", 1)
		if err := hold(7); !errors.Is(err, errDown) {
			t.Errorf("not held: %v", err)
		}
		stop()
		if s.db.Name() != "postgres" {
			return // SQLite has one writer at a time
		}
		first := s.db.Begin()
		defer first.Rollback()
		s.must(HoldPerson(first, 7))
		second := make(chan error, 1)
		go func() { second <- hold(7) }()
		select {
		case err := <-second:
			t.Fatalf("held by two at once: %v", err)
		case <-time.After(500 * time.Millisecond):
		}
		s.must(first.Commit().Error)
		s.must(<-second)
	})
}

// lockTimeout is Postgres' error for a row somebody else has for too long.
type lockTimeout struct{}

func (lockTimeout) Error() string    { return "lock not available" }
func (lockTimeout) SQLState() string { return "55P03" }

// A transaction that waited too long says that somebody else is busy, and
// keeps the reason.
func TestATransactionThatWaitedTooLong(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		err := s.Transaction(ctx, func(Repository) error { return lockTimeout{} })
		if !errors.Is(err, ErrBusy) || !errors.Is(err, lockTimeout{}) {
			t.Errorf("%v", err)
		}
	})
}

// Who has no subscription is asked of another add-on, in the transaction that
// runs; with none to ask, nobody is without one.
func TestIsUnsubscribed(t *testing.T) {
	s := newSQLite(t)
	if none, err := s.IsUnsubscribed(ctx, 7); none || err != nil {
		t.Errorf("nobody to ask: %v, %v", none, err)
	}
	asking := New(Params{
		DB: func(context.Context) *gorm.DB { return s.db },
		Unsubscribed: func(tx *gorm.DB, account int64) (bool, error) {
			var n int64
			return account == 7, tx.Model(&model.Member{}).Count(&n).Error
		},
	})
	s.must(asking.Transaction(ctx, func(tx Repository) error {
		for account, want := range map[int64]bool{7: true, 8: false} {
			if none, err := tx.IsUnsubscribed(ctx, account); none != want || err != nil {
				t.Errorf("%d: %v, %v", account, none, err)
			}
		}
		return nil
	}))
}
