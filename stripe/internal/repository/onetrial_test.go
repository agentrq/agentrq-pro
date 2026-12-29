// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

// Only a page for another organization, made by the same person and still
// payable, takes their trial.
func TestHasTrialPage(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 1, 2, 3, 4)
		open, over := now.Add(time.Minute), now
		must(t, db.Create(&[]model.Subscription{
			{OrganizationID: 1, CheckoutUserID: 7, PayableUntil: &open},
			{OrganizationID: 2, CheckoutUserID: 8, PayableUntil: &over},
			{OrganizationID: 3, CheckoutUserID: 9},
			{OrganizationID: 4},
		}).Error)
		for _, c := range []struct {
			what         string
			user, except int64
			want         bool
		}{
			{"a page for another organization", 7, 2, true},
			{"the organization's own page", 7, 1, false},
			{"a page that just expired", 8, 1, false},
			{"no page", 9, 1, false},
			{"somebody else's page", 10, 2, false},
		} {
			if has, err := r.HasTrialPage(ctx, c.user, c.except, now); err != nil || has != c.want {
				t.Errorf("%s: %v, %v", c.what, has, err)
			}
		}
		must(t, db.Migrator().DropTable(&model.Subscription{}))
		if has, err := r.HasTrialPage(ctx, 7, 2, now); err == nil || has {
			t.Errorf("not read: %v, %v", has, err)
		}
	})
}

// Of two who hold one person the second waits for the first. Nobody is held
// where there is no such person.
func TestHoldingAPerson(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		must(t, db.Table("addon_authn_users").Create(map[string]any{"id": 7, "email": "ada@example.com", "created_at": now, "updated_at": now}).Error)
		for _, person := range []int64{7, 404} {
			must(t, r.Transaction(ctx, func(r Repository) error { return r.HoldPerson(ctx, person) }))
		}
		if db.Name() != "postgres" {
			return // SQLite has one writer at a time
		}
		first := db.Begin()
		defer first.Rollback()
		must(t, repo(first).HoldPerson(ctx, 7))
		second := make(chan error, 1)
		go func() {
			second <- r.Transaction(ctx, func(r Repository) error { return r.HoldPerson(ctx, 7) })
		}()
		select {
		case err := <-second:
			t.Fatalf("held by two at once: %v", err)
		case <-time.After(500 * time.Millisecond):
		}
		must(t, first.Commit().Error, <-second)
	})
}

// lockTimeout is Postgres' error for a row somebody else has for too long.
type lockTimeout struct{}

func (lockTimeout) Error() string    { return "lock not available" }
func (lockTimeout) SQLState() string { return "55P03" }

// Who waits too long for the organization stores and holds nothing, and is told
// of no failure; any other failure is one.
func TestAnOrganizationSomebodyElseHas(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 1)
		must(t, db.Create(&model.Subscription{OrganizationID: 1, Status: model.StatusActive}).Error)
		var fail error
		must(t, db.Callback().Update().Before("gorm:update").Register("test:taken", func(tx *gorm.DB) {
			if fail != nil && tx.Statement.Table == "addon_authn_organizations" {
				_ = tx.AddError(fail)
			}
		}))
		down := errors.New("down")
		for _, c := range []struct{ fail, want error }{{lockTimeout{}, nil}, {down, down}} {
			fail = c.fail
			if saved, err := r.SaveReading(ctx, model.Subscription{OrganizationID: 1, Status: model.StatusEnded}); saved || !errors.Is(err, c.want) {
				t.Errorf("a reading, %v: %v, %v", c.fail, saved, err)
			}
			if h, is, err := r.HoldChange(ctx, 1, time.Now, time.Minute); is || h != (Hold{}) || !errors.Is(err, c.want) {
				t.Errorf("a hold, %v: %+v, %v, %v", c.fail, h, is, err)
			}
		}
		fail = nil
		if row, err := r.GetByOrganization(ctx, 1); err != nil || row.Status != model.StatusActive || row.Readings != 0 || row.ChangingUntil != 0 {
			t.Errorf("stored all the same: %+v, %v", row, err)
		}
	})
}
