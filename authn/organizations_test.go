// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn_test

import (
	"errors"
	"net/http"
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
