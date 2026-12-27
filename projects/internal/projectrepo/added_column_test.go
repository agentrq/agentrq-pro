// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"reflect"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// While two releases share a database, this one reads tables the newer one has
// added columns to. On Postgres a statement answering * then fails once on
// every connection that had it cached: these, read before and after on one
// connection, must not.
func TestAnAddedColumnFailsNoRead(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		sqlDB, err := g.db.DB()
		if err != nil {
			t.Fatal(err)
		}
		sqlDB.SetMaxOpenConns(1)
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "one", nil)
		reads := func() []any {
			t.Helper()
			project, err := g.r.GetProject(ctx, pjAlice, 1, g.p.ID)
			if err != nil {
				t.Fatal(err)
			}
			found, err := g.r.SearchProjects(ctx, ProjectFilter{TeamID: 1, Statuses: []projectmodel.ProjectStatus{projectmodel.ProjectStatusOngoing}, Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			on, err := g.r.ListWorkspaceProjects(ctx, pjBackend, pjAlice)
			if err != nil {
				t.Fatal(err)
			}
			workspaces, err := g.r.ListProjectWorkspaces(ctx, g.p.ID)
			if err != nil {
				t.Fatal(err)
			}
			read, err := g.r.GetIssue(ctx, pjAlice, 1, iss.ID)
			if err != nil {
				t.Fatal(err)
			}
			history, err := g.r.ListIssueActivities(ctx, iss.ID, 0, 10, 0)
			if err != nil {
				t.Fatal(err)
			}
			if project.Name != "P" || len(found) != 1 || len(on) != 1 || on[0].TeamKey != "ENG" || len(workspaces) != 1 ||
				read.Title != "one" || read.TeamKey != "ENG" || len(history) == 0 || history[0].IssueID != iss.ID {
				t.Fatalf("read %+v %+v %+v %+v %+v %+v", project, found, on, workspaces, read, history)
			}
			return []any{project, found, on, workspaces, read, history}
		}
		before := reads()
		for _, m := range projectmodel.Models() {
			s := &gorm.Statement{DB: g.db}
			if err := s.Parse(m); err != nil {
				t.Fatal(err)
			}
			if err := g.db.Exec("ALTER TABLE " + s.Schema.Table + " ADD COLUMN added_later text").Error; err != nil {
				t.Fatal(err)
			}
		}
		if after := reads(); !reflect.DeepEqual(before, after) {
			t.Errorf("after an added column:\n%+v\nbefore:\n%+v", after, before)
		}
	})
}
