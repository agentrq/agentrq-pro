// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// Another add-on tells a wait that took too long from a failure.
func TestLockedOut(t *testing.T) {
	for err, want := range map[error]bool{pgError("55P03"): true, pgError("23505"): false, nil: false} {
		if got := authn.LockedOut(err); got != want {
			t.Errorf("%v: %v", err, got)
		}
	}
}

// Who deletes their account while others have a row of theirs for long is told
// to try again, and nothing is deleted.
func TestDeletingWaitsForNobodyForLong(t *testing.T) {
	before := repository.HoldWait
	t.Cleanup(func() { repository.HoldWait = before })
	repository.HoldWait = 200 * time.Millisecond
	onEach(t, func(t *testing.T, s *store) {
		if s.db.Name() != "postgres" {
			t.Skip("SQLite has its own time for it")
		}
		now := time.Now().UTC()
		s.must(s.db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (70, ?, ?, 'Personal', 1)", now, now).Error)
		s.must(s.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (7, ?, 70, 7, 1)", now).Error)
		hooks := authn.AddOn.Hooks
		for name, theirs := range map[string]string{
			"the organization": "UPDATE addon_authn_organizations SET plan = plan WHERE id = 70",
			"a membership":     "UPDATE addon_authn_members SET role = role WHERE id = 7",
		} {
			tx := s.db.Begin()
			s.must(tx.Exec(theirs).Error)
			err := s.db.Transaction(func(tx *gorm.DB) error {
				if err := hooks.AccountDeleting(tx, 7, "ada@example.com", now); err != nil {
					return err
				}
				return hooks.AccountDeleted(tx, 7, now)
			})
			var refusal *addon.Refusal
			if !errors.As(err, &refusal) || refusal.Status != http.StatusConflict || refusal.Message != "somebody else is changing this organization: try again in a moment" {
				t.Errorf("%s: %v", name, err)
			}
			s.must(tx.Rollback().Error)
		}
	})
}

// Holding a person holds nobody where there is none, and is no failure.
func TestHoldPerson(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.must(s.db.Transaction(func(tx *gorm.DB) error { return authn.HoldPerson(tx, 404) }))
	})
}

// Who waited too long when an account is deleted is told to try again, on any
// database that says so.
func TestDeletingSaysToTryAgain(t *testing.T) {
	s := newSQLite(t)
	s.addAccounts(7)
	now := time.Now().UTC()
	s.must(s.db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (70, ?, ?, 'Personal', 1)", now, now).Error)
	s.must(s.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (7, ?, 70, 7, 1)", now).Error)
	taken := func(tx *gorm.DB) { _ = tx.AddError(pgError("55P03")) }
	s.must(s.db.Callback().Query().Before("gorm:query").Register("test:taken", taken))
	s.must(s.db.Callback().Update().Before("gorm:update").Register("test:taken", taken))
	for name, deleting := range map[string]func(*gorm.DB) error{
		"before": func(tx *gorm.DB) error { return authn.AddOn.Hooks.AccountDeleting(tx, 7, "ada@example.com", now) },
		"after":  func(tx *gorm.DB) error { return authn.AddOn.Hooks.AccountDeleted(tx, 7, now) },
	} {
		var refusal *addon.Refusal
		if err := s.db.Transaction(deleting); !errors.As(err, &refusal) || refusal.Status != http.StatusConflict || refusal.Message != "somebody else is changing this organization: try again in a moment" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// What another add-on asks about an organization: whose it is, and what it is
// called by itself.
func TestFoundersAndWhatItIsCalled(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		now := time.Now().UTC()
		s.must(s.db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (70, ?, ?, 'Acme', 1)", now, now).Error)
		s.must(s.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (700, ?, 70, 7, 1, ?), (800, ?, 70, 8, 2, ?)", now, true, now, false).Error)
		var ids []int64
		s.must(s.db.Table("(?) AS f", authn.Founders(s.db)).Where("organization_id = ?", 70).Pluck("id", &ids).Error)
		if !slices.Equal(ids, []int64{700}) {
			t.Errorf("the founders are %v", ids)
		}
	})
	for name, want := range map[string]string{"Acme": "Acme", "Personal": "Ada’s organization"} {
		if got := authn.Called(name, "Ada"); got != want {
			t.Errorf("%s of Ada's is called %q", name, got)
		}
	}
}
