// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// A project made, or taken out of the archive, takes a place in the
// organization of whoever does it: counted are the projects of its teams,
// whoever made them, without the archived ones. A refusal changes nothing.
func TestAProjectTakesAPlace(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r testRepo) {
		projectSeed(t, db, "ENG")
		ctx := context.Background()
		limit.Keep(func(tx *gorm.DB, account int64, others []int64, k limit.Kind) (int64, int64, error) {
			n, err := k.Count(tx, account)
			if each, of := k.CountEach(tx, []int64{account, 404}); of != nil || each[account] != n || each[404] != 0 {
				t.Errorf("of each: %v, %v, want %d", each, of, n)
			}
			if !slices.Equal(slices.Sorted(slices.Values(others)), []int64{pjAlice, pjBob}) {
				t.Errorf("held for %v, want everybody in the team", others)
			}
			return 2, max(n-2, 0), err
		})
		t.Cleanup(func() { limit.Keep(nil) })
		refused := func(err error) bool {
			var no *addon.Refusal
			return errors.As(err, &no)
		}
		create := func(user int64, status projectmodel.ProjectStatus) (ProjectRow, error) {
			p, _, err := storeProject(ctx, r, projectmodel.Project{ID: testIDs(), TeamID: 1, Name: "Alpha", NameKey: "alpha", Status: status, CreatedByUserID: user, CreatedAt: teamT0, UpdatedAt: teamT0}, "", 0, 0)
			return p, err
		}
		set := func(p ProjectRow, status projectmodel.ProjectStatus) (ProjectRow, error) {
			return updateProject(ctx, r, ProjectChange{TeamID: 1, ProjectID: p.ID, UserID: pjAlice, Version: p.Version, At: teamT0}, map[string]any{"status": status}, 0)
		}
		first, err := create(pjAlice, projectmodel.ProjectStatusOngoing)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := create(pjBob, projectmodel.ProjectStatusCompleted); err != nil {
			t.Fatal(err)
		}
		for _, user := range []int64{pjAlice, pjBob} {
			if _, err := create(user, projectmodel.ProjectStatusBacklog); !refused(err) {
				t.Errorf("a 3rd project of the team, by %d: %v", user, err)
			}
		}
		archived, err := create(pjAlice, projectmodel.ProjectStatusArchived)
		if err != nil {
			t.Fatalf("one made archived: %v", err)
		}
		if all, _, err := r.CountTeamProjects(ctx, 1); err != nil || all != 3 {
			t.Errorf("the team has %d projects, %v, want 3", all, err)
		}
		// Any status but the archive's takes the place, an ended one's too.
		for _, status := range []projectmodel.ProjectStatus{projectmodel.ProjectStatusOngoing, projectmodel.ProjectStatusCompleted} {
			if _, err := set(archived, status); !refused(err) {
				t.Errorf("out of the archive to %d: %v", status, err)
			}
		}
		if now, err := r.GetProject(ctx, pjAlice, 1, archived.ID); err != nil || now.Version != archived.Version || now.Status != projectmodel.ProjectStatusArchived {
			t.Errorf("a refused change left %+v, %v", now, err)
		}
		// One that is not archived has its place already, over the limit too.
		db.Model(&projectmodel.Project{}).Where("id = ?", archived.ID).Update("status", projectmodel.ProjectStatusBacklog)
		if first, err = set(first, projectmodel.ProjectStatusCompleted); err != nil {
			t.Errorf("a change of status: %v", err)
		}
		db.Model(&projectmodel.Project{}).Where("id = ?", archived.ID).Update("status", projectmodel.ProjectStatusArchived)
		if _, err := set(first, projectmodel.ProjectStatusArchived); err != nil {
			t.Errorf("into the archive: %v", err)
		}
		if _, err := set(archived, projectmodel.ProjectStatusBacklog); err != nil {
			t.Errorf("out of the archive, with a place: %v", err)
		}
	})
}

// A project made with its workspace asks last of all: the organizations are
// held after every other row, whichever way it is made.
func TestAProjectWithItsWorkspaceTakesItsPlaceLast(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r testRepo) {
		projectSeed(t, db, "ENG")
		ctx := context.Background()
		over, asked := int64(1), 0
		limit.Keep(func(tx *gorm.DB, _ int64, _ []int64, _ limit.Kind) (int64, int64, error) {
			asked++
			var on int64
			if err := tx.Model(&projectmodel.ProjectWorkspace{}).Count(&on).Error; err != nil || on != 1 {
				t.Errorf("asked with %d workspaces on the project, %v, want its one", on, err)
			}
			return 1, over, nil
		})
		t.Cleanup(func() { limit.Keep(nil) })
		create := func() error {
			_, _, err := storeProjectWithWorkspace(ctx, r, projectmodel.Project{ID: testIDs(), TeamID: 1, Name: "Alpha", NameKey: "alpha", Status: projectmodel.ProjectStatusOngoing, CreatedByUserID: pjAlice, CreatedAt: teamT0, UpdatedAt: teamT0}, "", 0, 0,
				projectmodel.ProjectWorkspace{ID: testIDs(), WorkspaceID: pjBackend, CreatedAt: teamT0}, 0)
			return err
		}
		var no *addon.Refusal
		if err := create(); !errors.As(err, &no) {
			t.Errorf("with no place: %v", err)
		}
		for _, m := range []any{&projectmodel.Project{}, &projectmodel.ProjectWorkspace{}} {
			var n int64
			if err := db.Model(m).Count(&n).Error; err != nil || n != 0 {
				t.Errorf("a refusal left %d of %T, %v", n, m, err)
			}
		}
		over = 0
		if err := create(); err != nil || asked != 2 {
			t.Errorf("with a place: %v, asked %d times", err, asked)
		}
	})
}
