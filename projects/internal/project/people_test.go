// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package project

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// reads counts what a page asks of the database and of the server's
// accounts, who are each named by their id; down fails the accounts.
type reads struct {
	statements, accounts int
	down                 error
}

func (r *reads) users(_ context.Context, ids []int64) (map[int64]addon.User, error) {
	r.accounts++
	out := map[int64]addon.User{}
	for _, id := range ids {
		out[id] = addon.User{ID: id, Name: fmt.Sprint("U", id), Picture: fmt.Sprint(id, ".png")}
	}
	return out, r.down
}

// counted is the fixture reading people through a reads.
func (f *fixture) counted(t *testing.T) *reads {
	t.Helper()
	r := &reads{}
	f.c.(*controller).users = r.users
	count := func(tx *gorm.DB) {
		if !tx.DryRun { // a subquery's
			r.statements++
		}
	}
	for _, err := range []error{
		f.db.Callback().Query().Before("gorm:query").Register("test:count", count),
		f.db.Callback().Row().Before("gorm:row").Register("test:count", count),
		f.db.Callback().Raw().Before("gorm:raw").Register("test:count", count),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// seed stores the rows, all at once.
func (f *fixture) seed(t *testing.T, rows []any) {
	t.Helper()
	if err := f.db.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			if err := tx.Create(row).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func same(o projectentity.TeamOwner, id int64) bool {
	return o == projectentity.TeamOwner{UserID: id, Name: fmt.Sprint("U", id), Picture: fmt.Sprint(id, ".png")}
}

// The projects page and a project's own name everyone on them in one read of
// the accounts, and ask the database as often for many rows as for two.
func TestAPageOfManyProjectsReadsNoMoreThanOneOfTwo(t *testing.T) {
	const full = int64(9000)
	var asked [2][2]int
	for turn, n := range []int{2, 30} {
		f := newFixture(t)
		ongoing := projectmodel.ProjectStatusOngoing
		rows := []any{&projectmodel.Project{ID: full, Status: ongoing, TeamID: 1, Name: "Full", NameKey: "full", CreatedByUserID: 5, LeadUserID: 6, SortOrder: -1, Version: 1}}
		for i := range int64(n) {
			id := 1001 + i
			rows = append(rows,
				&projectmodel.Project{ID: id, Status: ongoing, TeamID: 1, Name: "P", NameKey: "p", CreatedByUserID: id * 10, LeadUserID: id*10 + 1, SortOrder: float64(i), Version: 1},
				&projectmodel.Issue{ID: id, TeamID: 1, Number: id, ProjectID: id, Title: "S", TitleKey: "s", TaskID: id, WorkerUserID: id*10 + 2, Status: projectmodel.IssueStatusOngoing, Version: 1},
				&coremodel.Task{ID: id, UserID: id*10 + 2, WorkspaceID: backend, Title: "t", Status: "ongoing", CreatedAt: t0, UpdatedAt: t0},
				&projectmodel.IssueTask{TaskID: id, IssueID: id, CreatedAt: t0},
				&projectmodel.ProjectLink{ID: id, TeamID: 1, ProjectID: full, Kind: projectmodel.LinkKindPullRequest, URL: "https://x.io", KeyHash: id, UserID: id * 10, CreatedAt: t0},
				&coremodel.Workspace{ID: id, UserID: id * 10, Name: "w"},
				&teammodel.WorkspaceShare{ID: id, TeamID: 1, WorkspaceID: id, UserID: id * 10, TeamWorkspaceID: 50},
				&projectmodel.ProjectWorkspace{ID: id, TeamID: 1, ProjectID: full, WorkspaceID: id, UserID: id * 10, CreatedAt: t0})
		}
		f.seed(t, rows)
		r := f.counted(t)
		p, err := f.c.SearchProjects(f.ctx, projectentity.SearchProjectsRequest{UserID: alice, TeamID: 1, Limit: 50})
		if err != nil || len(p.Projects) != n+1 || r.accounts != 1 {
			t.Fatalf("%d projects, %v, the accounts read %d times", len(p.Projects), err, r.accounts)
		}
		for _, row := range p.Projects {
			if row.ID == full {
				continue
			}
			if !same(row.CreatedBy, row.ID*10) || !same(*row.Lead, row.ID*10+1) || len(row.Working.People) != 1 || !same(row.Working.People[0], row.ID*10+2) {
				t.Errorf("project %d is %+v's, %+v's and %+v's", row.ID, row.CreatedBy, row.Lead, row.Working)
			}
		}
		asked[0][turn] = r.statements
		*r = reads{}
		d, err := f.c.GetProject(f.ctx, projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: full})
		if err != nil || len(d.Links) != n || len(d.Workspaces) != n || r.accounts != 1 {
			t.Fatalf("%d links, %d workspaces, %v, the accounts read %d times", len(d.Links), len(d.Workspaces), err, r.accounts)
		}
		if !same(d.Project.CreatedBy, 5) || !same(*d.Project.Lead, 6) || !same(d.Links[1].AddedBy, d.Links[1].ID*10) || !same(d.Workspaces[1].Owner, d.Workspaces[1].WorkspaceID*10) {
			t.Errorf("the project's people: %+v, %+v, %+v", d.Project, d.Links[1], d.Workspaces[1])
		}
		asked[1][turn] = r.statements
	}
	for i, name := range []string{"the projects", "a project"} {
		if asked[i][0] == 0 || asked[i][0] != asked[i][1] {
			t.Errorf("%s: %d statements for two rows and %d for many", name, asked[i][0], asked[i][1])
		}
	}
}

// A failed read of the accounts fails a page, and a change whose answer is
// read after it as its other reads do. What is stored already, with nothing
// else to read, is answered without the name.
func TestWithoutTheAccounts(t *testing.T) {
	f := newFixture(t)
	d := f.create(t, "P", "ongoing")
	at := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: d.Project.ID}
	down := errors.New("the accounts are down")
	f.counted(t).down = down
	for name, call := range map[string]func() error{
		"the projects": func() error {
			_, err := f.c.SearchProjects(f.ctx, projectentity.SearchProjectsRequest{UserID: alice, TeamID: 1})
			return err
		},
		"a project": func() error { _, err := f.c.GetProject(f.ctx, at); return err },
		"an update": func() error {
			_, err := f.c.UpdateProject(f.ctx, projectentity.UpdateProjectRequest{UserID: alice, TeamID: 1, ProjectID: at.ProjectID, Version: d.Project.Version, Fields: projectentity.ProjectFields{Name: ptr("Q")}})
			return err
		},
	} {
		if err := call(); !errors.Is(err, down) {
			t.Errorf("%s: %v, want %v", name, err, down)
		}
	}
	if l, err := f.c.AddLink(f.ctx, projectentity.AddProjectLinkRequest{Ref: at, URL: "https://github.com/o/r/pull/1"}); err != nil || l.AddedBy.UserID != alice {
		t.Errorf("a link: %+v, %v", l, err)
	}
	at.ID = backend
	if w, err := f.c.AddWorkspace(f.ctx, at); err != nil || w.Owner.UserID != alice {
		t.Errorf("a workspace: %+v, %v", w, err)
	}
}
