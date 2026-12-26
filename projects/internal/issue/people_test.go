// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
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

// A page's people, a different three on each of its rows, are named in one
// read of the accounts, and it asks the database as often for many rows as
// for two.
func TestAPageOfManyIssuesReadsNoMoreThanOneOfTwo(t *testing.T) {
	const parent = int64(9000)
	pages := map[string]func(t *testing.T, f *fixture, n int){
		"the list": func(t *testing.T, f *fixture, n int) {
			p, err := f.c.SearchIssues(f.ctx, projectentity.SearchIssuesRequest{UserID: alice, TeamID: 1, TopLevel: false, ParentID: parent, Limit: 50})
			if err != nil || len(p.Issues) != n {
				t.Fatalf("%d issues, %v", len(p.Issues), err)
			}
			for _, i := range p.Issues {
				if !same(i.CreatedBy, i.ID*10) || !same(*i.Assignee, i.ID*10+1) || !same(*i.Worker, i.ID*10+2) {
					t.Errorf("issue %d is %+v's, %+v's and %+v's", i.ID, i.CreatedBy, i.Assignee, i.Worker)
				}
			}
		},
		"the event's": func(t *testing.T, f *fixture, n int) {
			rows, err := f.c.ListEventIssues(f.ctx, alice, 77)
			if err != nil || len(rows) != n || !same(rows[0].CreatedBy, rows[0].ID*10) {
				t.Fatalf("%+v, %v", rows, err)
			}
		},
		"the issue": func(t *testing.T, f *fixture, n int) {
			d, err := f.c.GetIssue(f.ctx, ref(parent))
			if err != nil || len(d.SubIssues) != n || len(d.Tasks) != n || len(d.Links) != n {
				t.Fatalf("%d sub-issues, %d tasks, %d links, %v", len(d.SubIssues), len(d.Tasks), len(d.Links), err)
			}
			for i := range n {
				if s := d.SubIssues[i]; !same(*s.Assignee, s.ID*10+1) || !same(d.Tasks[i].Owner, d.Tasks[i].TaskID*10) || !same(d.Links[i].AddedBy, d.Links[i].ID*10) {
					t.Errorf("row %d: %+v, %+v, %+v", i, s.Assignee, d.Tasks[i].Owner, d.Links[i].AddedBy)
				}
			}
			if !same(d.Issue.CreatedBy, 5) {
				t.Errorf("created by %+v", d.Issue.CreatedBy)
			}
		},
		"a sub-issue": func(t *testing.T, f *fixture, _ int) {
			d, err := f.c.GetIssue(f.ctx, ref(1001))
			if err != nil || d.Parent == nil || !same(d.Parent.CreatedBy, 5) {
				t.Fatalf("its parent %+v, %v", d.Parent, err)
			}
		},
		"the history": func(t *testing.T, f *fixture, n int) {
			p, err := f.c.ListHistory(f.ctx, projectentity.IssueRef{UserID: alice, TeamID: 1, IssueID: parent, Limit: 50})
			if err != nil || len(p.Activities) != n {
				t.Fatalf("%d changes, %v", len(p.Activities), err)
			}
			for _, a := range p.Activities {
				if !same(a.Actor, a.ID*10) || a.From != fmt.Sprint("U", a.ID*10+1) || a.To != fmt.Sprint("U", a.ID*10+2) {
					t.Errorf("change %d is by %+v, from %q to %q", a.ID, a.Actor, a.From, a.To)
				}
			}
		},
	}
	asked := map[string][2]int{}
	for turn, n := range []int{2, 40} {
		f := newFixture(t)
		rows := []any{&projectmodel.Issue{ID: parent, TeamID: 1, Number: parent, ProjectID: project, Title: "P", TitleKey: "p", CreatorUserID: 5, Version: 1}}
		for i := range int64(n) {
			id := 1001 + i
			rows = append(rows,
				&projectmodel.Issue{ID: id, TeamID: 1, Number: id, ProjectID: project, ParentID: parent, Title: "S", TitleKey: "s", SortOrder: float64(i),
					CreatorUserID: id * 10, AssigneeUserID: id*10 + 1, WorkerUserID: id*10 + 2, TriggerID: 77, Version: 1},
				&coremodel.Task{ID: id, UserID: id * 10, WorkspaceID: backend, Title: "t", Status: "completed", CreatedAt: t0, UpdatedAt: t0},
				&projectmodel.IssueTask{TaskID: id, IssueID: parent, CreatedAt: t0},
				&projectmodel.IssueLink{ID: id, TeamID: 1, IssueID: parent, Kind: projectmodel.LinkKindPullRequest, URL: "https://x.io", KeyHash: id, AddedByUserID: id * 10, CreatedAt: t0},
				&projectmodel.IssueActivity{ID: id, TeamID: 1, IssueID: parent, ActorUserID: id * 10, Action: projectmodel.IssueActionAssigneeChanged, FromValue: id*10 + 1, ToValue: id*10 + 2, CreatedAt: t0})
		}
		f.seed(t, rows)
		r := f.counted(t)
		for name, page := range pages {
			*r = reads{}
			page(t, f, n)
			if r.accounts != 1 {
				t.Errorf("%s of %d read the accounts %d times", name, n, r.accounts)
			}
			was := asked[name]
			was[turn] = r.statements
			asked[name] = was
		}
	}
	for name, n := range asked {
		if n[0] == 0 || n[0] != n[1] {
			t.Errorf("%s takes %d statements for two rows and %d for forty", name, n[0], n[1])
		}
	}
}

// A failed read of the accounts fails a page, and a change whose answer is
// read after it as its other reads do. What is stored already, with nothing
// else to read, is answered without the name.
func TestWithoutTheAccounts(t *testing.T) {
	f := newFixture(t)
	d := f.create(t, "One", nil)
	r := f.counted(t)
	r.down = errDB
	at := ref(d.Issue.ID)
	for name, call := range map[string]func() error{
		"the list": func() error {
			_, err := f.c.SearchIssues(f.ctx, projectentity.SearchIssuesRequest{UserID: alice, TeamID: 1})
			return err
		},
		"the issue":   func() error { _, err := f.c.GetIssue(f.ctx, at); return err },
		"the history": func() error { _, err := f.c.ListHistory(f.ctx, at); return err },
		"an update": func() error {
			_, err := f.c.UpdateIssue(f.ctx, projectentity.UpdateIssueRequest{UserID: alice, TeamID: 1, IssueID: d.Issue.ID, Version: d.Issue.Version, Fields: projectentity.IssueFields{Title: ptr("Two")}})
			return err
		},
	} {
		if err := call(); !errors.Is(err, errDB) {
			t.Errorf("%s: %v, want %v", name, err, errDB)
		}
	}
	l, err := f.c.AddLink(f.ctx, projectentity.AddIssueLinkRequest{Ref: at, URL: "https://github.com/o/r/pull/1"})
	if err != nil || l.AddedBy.UserID != alice {
		t.Errorf("a link: %+v, %v", l, err)
	}
	iss, err := f.c.CreateTriggeredIssue(f.ctx, projectentity.TriggeredIssueRequest{UserID: alice, ProjectID: project, TriggerID: 77, Title: "Fired"})
	if err != nil || iss.CreatedBy.UserID != alice {
		t.Errorf("a trigger's issue: %+v, %v", iss, err)
	}
	if _, err := f.c.ListEventIssues(f.ctx, alice, 77); !errors.Is(err, errDB) {
		t.Errorf("the event's: %v, want %v", err, errDB)
	}
}

// An issue that is worked on already says in whose workspace, named by the
// server's accounts; failing to read them leaves the refusal without the name.
func TestAnOpenTaskIsItsOwners(t *testing.T) {
	f := newFixture(t)
	d := f.create(t, "One", nil)
	work := projectentity.WorkOnIssueRequest{Ref: ref(d.Issue.ID), WorkspaceID: backend}
	if _, err := f.c.WorkOnIssue(f.ctx, work); err != nil {
		t.Fatal(err)
	}
	if _, err := f.c.WorkOnIssue(f.ctx, work); !teamErr(err, projectentity.TeamConflict, "already has an open task in Alice's ") {
		t.Errorf("working on it twice: %v", err)
	}
	f.counted(t).down = errDB
	if _, err := f.c.WorkOnIssue(f.ctx, work); !teamErr(err, projectentity.TeamConflict, "already has an open task in ") {
		t.Errorf("without the accounts: %v, want the same conflict", err)
	}
}
