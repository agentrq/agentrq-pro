// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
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
		limit.Keep(func(tx *gorm.DB, account int64, k limit.Kind) (int64, bool, error) {
			n, err := k.Count(tx, account)
			return 2, k.Key == "projects" && n <= 2, err
		})
		t.Cleanup(func() { limit.Keep(nil) })
		refused := func(err error) bool {
			var no *addon.Refusal
			return errors.As(err, &no)
		}
		create := func(user int64, status projectmodel.ProjectStatus) (ProjectRow, error) {
			p, _, err := r.CreateProject(ctx, projectmodel.Project{ID: testIDs(), TeamID: 1, Name: "Alpha", NameKey: "alpha", Status: status, CreatedByUserID: user, CreatedAt: teamT0, UpdatedAt: teamT0}, "", 0, 0)
			return p, err
		}
		set := func(p ProjectRow, status projectmodel.ProjectStatus) (ProjectRow, error) {
			return r.UpdateProject(ctx, ProjectChange{TeamID: 1, ProjectID: p.ID, UserID: pjAlice, Version: p.Version, At: teamT0}, map[string]any{"status": status}, 0)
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
