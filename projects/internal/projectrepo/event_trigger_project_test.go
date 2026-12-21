// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"gorm.io/gorm"
)

// Named Project… so CI runs them on Postgres too.

// trigger saves a trigger of user's on event 42 into a project, as
// AgentRQ saves one: the add-on's check, then the row.
func (g issueRig) trigger(t *testing.T, user, project int64) (coremodel.EventTrigger, error) {
	t.Helper()
	return g.r.CreateEventTrigger(context.Background(), g.r.Repository, coremodel.EventTrigger{ID: testIDs(), EventID: 42, UserID: user,
		TargetKind: coremodel.TriggerKind, TargetID: project, Title: "t", CreatedAt: teamT0, UpdatedAt: teamT0})
}

// mustTrigger is trigger, which must succeed.
func (g issueRig) mustTrigger(t *testing.T, user, project int64) coremodel.EventTrigger {
	t.Helper()
	tr, err := g.trigger(t, user, project)
	if err != nil {
		t.Fatalf("trigger of %d into %d: %v", user, project, err)
	}
	return tr
}

// workspaceTrigger saves a trigger into a workspace, which the add-on
// never touches.
func (g issueRig) workspaceTrigger(t *testing.T, user, workspace int64) coremodel.EventTrigger {
	t.Helper()
	tr, err := g.r.CreateEventTrigger(context.Background(), g.r.Repository, coremodel.EventTrigger{ID: testIDs(), EventID: 42, UserID: user,
		WorkspaceID: workspace, Title: "t", CreatedAt: teamT0, UpdatedAt: teamT0})
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// triggerIDs are the triggers left, in id order.
func triggerIDs(t *testing.T, db *gorm.DB) []int64 {
	t.Helper()
	var ids []int64
	if err := db.Model(&coremodel.EventTrigger{}).Order("id").Pluck("id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	return ids
}

func sameIDs(got []int64, want ...int64) bool {
	sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestProjectEventTriggerIsCheckedForAMemberOfAnOpenProject(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		archived := newProject(t, g.r, "Old", projectmodel.ProjectStatusArchived)

		tr := g.mustTrigger(t, pjAlice, g.p.ID)
		var row coremodel.EventTrigger
		if err := g.db.First(&row, tr.ID).Error; err != nil || row.TargetID != g.p.ID || row.TargetKind != "project" {
			t.Fatalf("saved %+v, %v", row, err)
		}
		if _, err := g.trigger(t, pjCarol, g.p.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("someone outside the team: %v", err)
		}
		if _, err := g.trigger(t, pjAlice, 999); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("a project that is gone: %v", err)
		}
		if _, err := g.trigger(t, pjAlice, archived.ID); !errors.Is(err, ErrProjectArchived) {
			t.Errorf("an archived project: %v", err)
		}
		// The team's row gone under a project that names it.
		orphan := projectmodel.Project{ID: testIDs(), TeamID: 77, Name: "orphan", Status: projectmodel.ProjectStatusOngoing}
		if err := g.db.Create(&orphan).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := g.trigger(t, pjAlice, orphan.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("a project whose team is gone: %v", err)
		}
	})
}

func TestProjectEventTriggersGoWithTheirProjectAndTheirOwner(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		q := newProject(t, g.r, "Q", projectmodel.ProjectStatusOngoing)
		alicesP := g.mustTrigger(t, pjAlice, g.p.ID)
		alicesQ := g.mustTrigger(t, pjAlice, q.ID)
		bobsP := g.mustTrigger(t, pjBob, g.p.ID)
		bobsWorkspace := g.workspaceTrigger(t, pjBob, pjBobs)
		ops, _, err := g.r.CreateProject(ctx, projectmodel.Project{ID: testIDs(), TeamID: 2, Name: "Ops", NameKey: "ops",
			Status: projectmodel.ProjectStatusOngoing, CreatedByUserID: pjCarol, CreatedAt: teamT0, UpdatedAt: teamT0}, "", 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		carols := g.mustTrigger(t, pjCarol, ops.ID)

		// The project deleted: its triggers go.
		if err := g.r.DeleteProject(ctx, projectChange(q.ID, 0, q.Version)); err != nil {
			t.Fatal(err)
		}
		if got := triggerIDs(t, g.db); !sameIDs(got, alicesP.ID, bobsP.ID, bobsWorkspace.ID, carols.ID) {
			t.Errorf("after the project's delete: %v (Alice's into it was %d)", got, alicesQ.ID)
		}

		// Bob leaves: his triggers into the team's projects go, his
		// workspace's stays.
		if err := g.r.RemoveTeamMember(ctx, 1, pjBob, pjBob); err != nil {
			t.Fatal(err)
		}
		if got := triggerIDs(t, g.db); !sameIDs(got, alicesP.ID, bobsWorkspace.ID, carols.ID) {
			t.Errorf("after Bob left: %v", got)
		}

		// The team deleted: every trigger into its projects goes, and no
		// other team's.
		if err := g.r.DeleteTeam(ctx, 1); err != nil {
			t.Fatal(err)
		}
		if got := triggerIDs(t, g.db); !sameIDs(got, bobsWorkspace.ID, carols.ID) {
			t.Errorf("after the team's delete: %v", got)
		}
	})
}

// A trigger into a project is deleted by its id, and a workspace's by the
// same id is not: it is no trigger of the add-on's.
func TestProjectEventTriggerDeletedByID(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		alices := g.mustTrigger(t, pjAlice, g.p.ID)
		bobs := g.mustTrigger(t, pjBob, g.p.ID)
		bobsWorkspace := g.workspaceTrigger(t, pjBob, pjBobs)
		for _, id := range []int64{alices.ID, bobsWorkspace.ID} {
			if err := g.r.DeleteTrigger(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		if got := triggerIDs(t, g.db); !sameIDs(got, bobs.ID, bobsWorkspace.ID) {
			t.Errorf("the triggers left are %v", got)
		}
	})
}

func TestProjectEventIssuesAreListedForMembers(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		a, err := g.r.CreateTriggeredIssue(ctx, projectmodel.Issue{ID: testIDs(), ProjectID: g.p.ID, Title: "a", TitleKey: "a", TriggerID: 42,
			Status: projectmodel.IssueStatusNotStarted, CreatorUserID: pjAlice, CreatedAt: teamT0, UpdatedAt: teamT0}, 0)
		if err != nil || a.TeamID != 1 || a.TeamKey != "ENG" || a.Number != 1 {
			t.Fatalf("created %+v, %v", a, err)
		}
		b, err := g.r.CreateTriggeredIssue(ctx, projectmodel.Issue{ID: testIDs(), ProjectID: g.p.ID, Title: "b", TitleKey: "b", TriggerID: 42,
			Status: projectmodel.IssueStatusNotStarted, CreatorUserID: pjAlice, CreatedAt: teamT0.Add(1), UpdatedAt: teamT0}, 0)
		if err != nil {
			t.Fatal(err)
		}
		g.issue(t, g.p.ID, "by hand", nil)
		if _, err := g.r.CreateTriggeredIssue(ctx, projectmodel.Issue{ID: testIDs(), ProjectID: 999, Title: "x", CreatorUserID: pjAlice}, 0); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("into a project that is gone: %v", err)
		}

		rows, err := g.r.ListEventIssues(ctx, pjBob, 42)
		if err != nil || len(rows) != 2 || rows[0].ID != b.ID || rows[1].ID != a.ID || rows[0].ProjectName != "P" {
			t.Errorf("Bob's list is %+v, %v", rows, err)
		}
		if rows, err := g.r.ListEventIssues(ctx, pjCarol, 42); err != nil || len(rows) != 0 {
			t.Errorf("Carol's list is %+v, %v", rows, err)
		}
	})
}

// The new statements on event triggers and issues read through an index.
func TestProjectEventTriggerQueriesUseIndexes(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		if g.db.Dialector.Name() != "sqlite" {
			t.Skip("the plans are SQLite's")
		}
		ctx := context.Background()
		q := newProject(t, g.r, "Q", projectmodel.ProjectStatusOngoing)
		g.mustTrigger(t, pjAlice, q.ID)
		type stmt struct {
			sql  string
			vars []any
		}
		var sent []stmt
		capture := func(tx *gorm.DB) {
			// A subquery built into its statement is planned with it.
			if tx.DryRun {
				return
			}
			sent = append(sent, stmt{tx.Statement.SQL.String(), append([]any(nil), tx.Statement.Vars...)})
		}
		if err := g.db.Callback().Query().After("gorm:query").Register("test:plan", capture); err != nil {
			t.Fatal(err)
		}
		if err := g.db.Callback().Delete().After("gorm:delete").Register("test:plan", capture); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = g.db.Callback().Query().Remove("test:plan")
			_ = g.db.Callback().Delete().Remove("test:plan")
		}()
		for _, tc := range []struct {
			name string
			call func() error
		}{
			{"an event's issues", func() error { _, err := g.r.ListEventIssues(ctx, pjAlice, 42); return err }},
			{"a project's triggers", func() error { return deleteProjectTriggers(g.db, q.ID) }},
			{"a member's triggers into the team's projects", func() error { return deleteTeamProjectTriggers(g.db, 1, pjAlice) }},
		} {
			t.Run(tc.name, func(t *testing.T) {
				sent = nil
				if err := tc.call(); err != nil {
					t.Fatal(err)
				}
				checked := 0
				for _, st := range sent {
					if !strings.Contains(st.sql, "trigger") {
						continue
					}
					checked++
					rows, err := g.db.Raw("EXPLAIN QUERY PLAN "+st.sql, st.vars...).Rows()
					if err != nil {
						t.Fatal(err)
					}
					var plan []string
					for rows.Next() {
						var id, parent, unused int
						var detail string
						if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
							t.Fatal(err)
						}
						plan = append(plan, detail)
					}
					rows.Close()
					for _, step := range plan {
						if strings.HasPrefix(step, "SCAN ") && !strings.Contains(step, "CONSTANT ROW") {
							t.Errorf("the plan scans: %q (plan %v, for %s)", step, plan, st.sql)
						}
					}
				}
				if checked == 0 {
					t.Error("no statement checked")
				}
			})
		}
	})
}
