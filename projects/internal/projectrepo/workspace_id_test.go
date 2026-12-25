// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// The resets a server without Projects made put each workspace back on its
// project by the id it has, though it was added again since; but not one
// whose tasks its team reads no more: held back, archived, unshared or
// deleted meanwhile. Teams runs it for Projects, off or on.
func TestMoveWorkspaceIDs(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r testRepo) {
		projectSeed(t, db, "ENG")
		p := newProject(t, r, "Launch", projectmodel.ProjectStatusOngoing)
		resets := []addon.WorkspaceIDReset{{OldID: 9001, NewID: pjBackend}}
		place := func(id, workspace int64, at time.Time) {
			t.Helper()
			if err := db.Create(&projectmodel.ProjectWorkspace{ID: id, TeamID: 1, ProjectID: p.ID, WorkspaceID: workspace, UserID: pjAlice, CreatedAt: at}).Error; err != nil {
				t.Fatal(err)
			}
		}
		place(1, 9001, teamT0)
		place(2, pjBackend, teamT0.Add(time.Hour)) // again, by its new id
		place(3, pjBobs, teamT0)                   // never reset
		for i, gone := range []int64{pjHidden, pjArchived, pjPrivate, 9999} {
			old := int64(9002 + i)
			place(old, old, teamT0)
			resets = append(resets, addon.WorkspaceIDReset{OldID: old, NewID: gone})
		}
		move := TeamHooks(&HookSlot{}).WorkspaceIDResets
		for range 2 {
			if err := db.Transaction(func(tx *gorm.DB) error { return move(tx, resets) }); err != nil {
				t.Fatal(err)
			}
			var ids []int64
			if err := db.Model(&projectmodel.ProjectWorkspace{}).Where("project_id = ?", p.ID).Order("id").Pluck("id", &ids).Error; err != nil || !slices.Equal(ids, []int64{1, 3}) {
				t.Errorf("on the project are the places %v (%v), want the first and Bob's", ids, err)
			}
		}
		rows, err := r.ListProjectWorkspaces(context.Background(), p.ID)
		if err != nil || len(rows) != 2 || !slices.ContainsFunc(rows, func(w ProjectWorkspaceRow) bool { return w.ID == 1 && w.WorkspaceID == pjBackend }) {
			t.Errorf("the project lists %+v, %v", rows, err)
		}

		place(4, 9001, teamT0.Add(-time.Hour))
		failTeamStatement(t, db, "delete", "addon_projects_project_workspaces", 2)
		if err := MoveWorkspaceIDs(db, resets); !errors.Is(err, errTeamDB) {
			t.Errorf("a place that cannot be deleted gave %v", err)
		}
		failTeamStatement(t, db, "query", "addon_projects_projects", 0)
		if err := MoveWorkspaceIDs(db, resets); !errors.Is(err, errTeamDB) {
			t.Errorf("a table that cannot be read gave %v", err)
		}
	})
}
