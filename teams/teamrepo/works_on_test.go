// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/byperson"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// A person working in account 10 shares its things with a team they are not
// in, and none with one they are in themself; the refused share writes
// nothing.
func TestNothingIsSharedWithATeamThePersonIsIn(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		const person = int64(11)
		ctx := byperson.With(context.Background(), person, 10)
		db.Create(&PanoDoc{ID: 7, UserID: 10, Title: "plan", ExpiresAt: teamT0.Add(time.Hour)})
		db.Create(&teammodel.TeamMember{ID: 3, TeamID: 1, UserID: person})
		var was int64
		db.Model(&teammodel.TeamManagementActivity{}).Count(&was)

		var refused *addon.Refusal
		_, _, err := r.SetWorkspaceShare(ctx, teammodel.WorkspaceShare{ID: 1, TeamID: 1, WorkspaceID: 100, UserID: 10, CreatedAt: teamT0}, sharedIn(), testIDs, 1, act())
		if !errors.As(err, &refused) || refused.Status != http.StatusUnprocessableEntity {
			t.Errorf("sharing a workspace: %v", err)
		}
		if _, _, err := r.SetPanoDocShare(ctx, teammodel.PanoDocShare{ID: 2, TeamID: 1, DocID: 7, UserID: 10, CreatedAt: teamT0}, 1, act()); !errors.As(err, &refused) {
			t.Errorf("sharing a doc: %v", err)
		}
		var shares, docs, logged int64
		db.Model(&teammodel.WorkspaceShare{}).Count(&shares)
		db.Model(&teammodel.PanoDocShare{}).Count(&docs)
		db.Model(&teammodel.TeamManagementActivity{}).Count(&logged)
		if shares != 0 || docs != 0 || logged != was {
			t.Errorf("a refused share wrote %d shares, %d docs, %d activities", shares, docs, logged-was)
		}

		db.Delete(&teammodel.TeamMember{}, 3)
		if _, _, err := r.SetPanoDocShare(ctx, teammodel.PanoDocShare{ID: 2, TeamID: 1, DocID: 7, UserID: 10, CreatedAt: teamT0}, 1, act()); err != nil {
			t.Errorf("sharing a doc with a team they are not in: %v", err)
		}
	})
}
