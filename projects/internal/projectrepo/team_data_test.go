// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

func dataStore(db *gorm.DB) *DataStore {
	return NewDataStore(func(context.Context) *gorm.DB { return db })
}

// importedTeam is what an import brings into team 1: a row of each table.
func importedTeam() projectmodel.TeamRows {
	return projectmodel.TeamRows{
		Keys:       []projectmodel.TeamKey{{TeamID: 1, IssueKey: "ENG", LastNumber: 40}},
		People:     []projectmodel.ImportedPerson{{ID: 900, TeamID: 1, FileID: 3, Name: "Bob, before"}},
		Projects:   []projectmodel.Project{{ID: 901, TeamID: 1, Name: "Moved", NameKey: "moved", Status: projectmodel.ProjectStatusOngoing, CreatedByUserID: 900, Version: 1}},
		Milestones: []projectmodel.ProjectMilestone{{ID: 902, TeamID: 1, ProjectID: 901, Name: "Beta"}},
		Links:      []projectmodel.ProjectLink{{ID: 903, TeamID: 1, ProjectID: 901, KeyHash: 5, URL: "https://a.example"}},
		Workspaces: []projectmodel.ProjectWorkspace{{ID: 904, TeamID: 1, ProjectID: 901, WorkspaceID: pjBackend, UserID: pjAlice}},
		Issues:     []projectmodel.Issue{{ID: 905, TeamID: 1, Number: 39, ProjectID: 901, Title: "a", TitleKey: "a"}, {ID: 906, TeamID: 1, Number: 40, ProjectID: 901, ParentID: 905, Title: "b", TitleKey: "b"}},
		IssueLinks: []projectmodel.IssueLink{{ID: 907, TeamID: 1, IssueID: 905, KeyHash: 5, URL: "https://a.example"}},
		Blockers:   []projectmodel.IssueBlocker{{IssueID: 905, BlockerID: 906, TeamID: 1}},
		Activities: []projectmodel.IssueActivity{{TeamID: 1, IssueID: 905, ActorUserID: 900, Action: projectmodel.IssueActionCreated}},
		IssueTasks: []projectmodel.IssueTask{{TaskID: 908, IssueID: 905, CreatedAt: teamT0}},
		Imported:   []projectmodel.ImportedRow{{TeamID: 1, FileID: 1, RowID: 901}},
	}
}

func addImport(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		ctx, r := dataStore(db).In(tx)
		if err := r.LockImportTeam(ctx, 1); err != nil {
			return err
		}
		return r.AddImport(ctx, pjAlice, 1, teamT0, importedTeam())
	})
}

// What an import stores, the next one, an export and the team's end find.
func TestAnImportedTeamsProjects(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := t.Context()
		for _, row := range []any{
			&coremodel.Task{ID: 908, UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "ongoing"}, &coremodel.Task{ID: 909, UserID: pjBob, WorkspaceID: pjBobs, Title: "t", Status: "completed"},
			&projectmodel.Project{ID: 950, TeamID: 2, Name: "ops", NameKey: "ops"}, &projectmodel.ImportedRow{TeamID: 2, FileID: 1, RowID: 950}, &projectmodel.ImportedPerson{ID: 951, TeamID: 2, Name: "Carol, before"},
		} {
			if err := g.db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := addImport(g.db); err != nil {
			t.Fatal(err)
		}
		r := dataStore(g.db)
		s, err := r.ImportState(ctx, pjAlice, 1)
		if err != nil {
			t.Fatal(err)
		}
		if s.Key.IssueKey != "ENG" || s.Key.LastNumber != 40 || !maps.Equal(s.Rows, map[int64]int64{1: 901}) || len(s.Projects) != 2 || len(s.Issues) != 2 || len(s.Links) != 1 || len(s.Workspaces) != 2 || len(s.Milestones) != 1 || s.Milestones[0].ID != 902 || s.Milestones[0].ProjectID != 901 || s.Names[pjBackend] == "" ||
			len(s.People) != 1 || s.People[0].Name != "Bob, before" || s.People[0].FileID != 3 || !maps.Equal(s.Worked, map[int64]bool{908: true}) || !s.Members[pjAlice] || s.Members[404] {
			t.Errorf("the team has %+v", s)
		}
		if !maps.Equal(s.Parents, map[int64]int64{pjBackend: pjBackend, pjFork: pjBackend, pjPrivate: pjPrivate, pjHidden: pjHidden, pjArchived: pjArchived}) {
			t.Errorf("the account has %v", s.Parents)
		}
		if names, err := r.ImportedPeople(ctx, []int64{900, 951, 1}); err != nil || len(names) != 2 || names[0].Name != "Bob, before" || names[1].Name != "Carol, before" {
			t.Errorf("the people are %+v, %v", names, err)
		}
		// Only the account's own tasks, however many are asked for.
		ids := make([]int64, taskBatch)
		if got, err := r.OwnTasks(ctx, pjAlice, append(ids, 908, 909, 404), false); err != nil || len(got) != 1 || got[908].ID != 908 || got[908].UserID != pjAlice || got[908].WorkspaceID != pjBackend || got[908].Status != "ongoing" {
			t.Errorf("the tasks are %v, %v", got, err)
		}

		// An export has the team's projects, with everybody's tasks, and none
		// of another team's.
		for _, row := range []any{&projectmodel.IssueTask{TaskID: 909, IssueID: 906, CreatedAt: teamT0},
			&projectmodel.IssueActivity{TeamID: 1, IssueID: 905, Action: projectmodel.IssueActionTaskLinked, ToValue: 908},
			&projectmodel.IssueLink{ID: 912, TeamID: 1, IssueID: 905, KeyHash: 6, URL: "https://b.example", FromTaskID: 910}} {
			if err := g.db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		out, err := r.TeamRows(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Keys) != 1 || len(out.Projects) != 2 || len(out.Milestones) != 1 || len(out.Links) != 1 || len(out.Workspaces) != 2 || len(out.Issues) != 0 {
			t.Errorf("exported %+v", out)
		}
		// The issues come a page at a time, each with what is on it alone.
		first, err := r.IssueRows(ctx, 1, 0, 1)
		if err != nil || len(first.Issues) != 1 || first.Issues[0].Number != 39 || len(first.IssueLinks) != 2 || len(first.Blockers) != 1 || len(first.Activities) != 2 ||
			len(first.Tasks) != 1 || first.Tasks[0].UserID != pjAlice || first.Tasks[0].WorkspaceID != pjBackend {
			t.Errorf("the first page is %+v, %v", first, err)
		}
		second, err := r.IssueRows(ctx, 1, 39, 5)
		if err != nil || len(second.Issues) != 1 || second.Issues[0].Number != 40 || len(second.IssueLinks)+len(second.Blockers)+len(second.Activities) != 0 || len(second.Tasks) != 1 || second.Tasks[0].Status != "completed" {
			t.Errorf("the second page is %+v, %v", second, err)
		}
		if end, err := r.IssueRows(ctx, 1, 40, 5); err != nil || len(end.Issues) != 0 {
			t.Errorf("after the last, %+v, %v", end, err)
		}
		if out, err := r.TeamRows(ctx, 2); err != nil || len(out.Projects) != 1 || out.Projects[0].ID != 950 {
			t.Errorf("the other team's are %+v, %v", out, err)
		}

		// An account knows the projects of its teams alone, and what those of a
		// file became there.
		if mine, err := r.AccountProjects(ctx, pjAlice); err != nil || len(mine) != 2 || mine[0].Name != "Moved" {
			t.Errorf("the account's projects are %+v, %v", mine, err)
		}
		if here, err := r.ImportedProjects(ctx, pjAlice, []int64{1, 404}); err != nil || len(here) != 1 || here[1].ID != 901 || here[1].Name != "Moved" {
			t.Errorf("the file's projects are %+v, %v", here, err)
		}
		if here, err := r.ImportedProjects(ctx, pjBob, []int64{404}); err != nil || len(here) != 0 {
			t.Errorf("projects of no file are %+v, %v", here, err)
		}

		// They go with the team, and those of another stay.
		if err := g.db.Transaction(func(tx *gorm.DB) error { return deleteTeamProjects(tx, 1) }); err != nil {
			t.Fatal(err)
		}
		var rows []projectmodel.ImportedRow
		var people []projectmodel.ImportedPerson
		if err := errors.Join(g.db.Find(&rows).Error, g.db.Find(&people).Error); err != nil || len(rows) != 1 || rows[0].TeamID != 2 || len(people) != 1 || people[0].TeamID != 2 {
			t.Errorf("left %+v and %+v, %v", rows, people, err)
		}
	})
}

// A full organization refuses, and one that changed meanwhile is an error, so
// that the import runs again.
func TestImportedProjectsTakePlaces(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		t.Cleanup(func() { limit.Keep(nil) })
		r := dataStore(g.db)
		if short, why, err := r.ProjectsWithoutPlace(t.Context(), pjAlice, 1, 3); short != 0 || why != "" || err != nil {
			t.Errorf("with no limit, %d %q %v", short, why, err)
		}
		var asked []int64
		var with error
		limit.Keep(func(_ *gorm.DB, account int64, others []int64, _ limit.Kind) (int64, int64, error) {
			asked = append([]int64{account}, others...)
			return 5, 1, with
		})
		if short, why, err := r.ProjectsWithoutPlace(t.Context(), pjAlice, 1, 3); short != 1 || why == "" || err != nil || !slices.Contains(asked, pjBob) || slices.Contains(asked, pjCarol) {
			t.Errorf("past it, %d %q %v, of %v", short, why, err, asked)
		}
		if err := addImport(g.db); !errors.As(err, new(*addon.Refusal)) {
			t.Errorf("a full organization: %v", err)
		}
		// An archived project takes no place, however full it is.
		archived := projectmodel.TeamRows{Projects: []projectmodel.Project{{ID: 960, TeamID: 1, Name: "Old", NameKey: "old", Status: projectmodel.ProjectStatusArchived, Version: 1}}}
		if err := r.AddImport(t.Context(), pjAlice, 1, teamT0, archived); err != nil {
			t.Errorf("an archived project in a full organization: %v", err)
		}
		with = limit.ErrMeanwhile
		if err := addImport(g.db); !errors.Is(err, limit.ErrMeanwhile) || errors.As(err, new(*addon.Refusal)) {
			t.Errorf("a place taken meanwhile: %v", err)
		}
		if _, _, err := r.ProjectsWithoutPlace(t.Context(), pjAlice, 1, 3); !errors.Is(err, limit.ErrMeanwhile) {
			t.Errorf("a place taken before: %v", err)
		}
	})
}

// An issue that was here goes on as the tasks say that a later import puts on
// it, and one of them that was counted as gone is not counted twice.
func TestAnImportConnectsTasks(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		if err := addImport(g.db); err != nil {
			t.Fatal(err)
		}
		if err := g.db.Where("issue_id = ?", 905).Delete(&projectmodel.IssueTask{}).Error; err != nil {
			t.Fatal(err)
		}
		set := func(id int64, status projectmodel.IssueStatus, gone int64) {
			if err := g.db.Model(&projectmodel.Issue{}).Where("id = ?", id).Updates(map[string]any{"status": status, "expired_tasks": gone}).Error; err != nil {
				t.Fatal(err)
			}
		}
		set(905, projectmodel.IssueStatusCompleted, 2)
		set(906, projectmodel.IssueStatusOngoing, 0)
		for _, row := range []any{&coremodel.Task{ID: 922, UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "ongoing"}, &coremodel.Task{ID: 920, UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "completed"}, &coremodel.Task{ID: 921, UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "blocked"}} {
			if err := g.db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		connecting := func(issues map[int64]int64, tasks ...projectmodel.IssueTask) error {
			return g.db.Transaction(func(tx *gorm.DB) error {
				ctx, r := dataStore(g.db).In(tx)
				return r.AddImport(ctx, pjAlice, 1, teamT0, projectmodel.TeamRows{IssueTasks: tasks, Connected: issues})
			})
		}
		if err := connecting(map[int64]int64{905: 1, 906: 0}, projectmodel.IssueTask{TaskID: 920, IssueID: 905, CreatedAt: teamT0}, projectmodel.IssueTask{TaskID: 921, IssueID: 906, CreatedAt: teamT0}); err != nil {
			t.Fatal(err)
		}
		var issues []projectmodel.Issue
		if err := g.db.Order("id").Find(&issues, []int64{905, 906}).Error; err != nil {
			t.Fatal(err)
		}
		if done, open := issues[0], issues[1]; done.ExpiredTasks != 1 || done.TaskID != 920 || done.Status != projectmodel.IssueStatusCompleted || open.TaskID != 921 || open.Status != projectmodel.IssueStatusOngoing || open.HeldOverStatus != projectmodel.IssueStatusBlocked {
			t.Errorf("the issues are %+v and %+v", done, open)
		}
		// One that somebody completed by hand is not opened again.
		if err := g.db.Where("task_id = ?", 920).Delete(&projectmodel.IssueTask{}).Error; err != nil {
			t.Fatal(err)
		}
		set(905, projectmodel.IssueStatusCompleted, 0)
		if err := connecting(map[int64]int64{905: 0}, projectmodel.IssueTask{TaskID: 922, IssueID: 905, CreatedAt: teamT0}); err != nil {
			t.Fatal(err)
		}
		var byHand projectmodel.Issue
		var said int64
		if err := errors.Join(g.db.First(&byHand, 905).Error, g.db.Model(&projectmodel.IssueActivity{}).Where("issue_id IN (905, 906) AND action = ?", projectmodel.IssueActionStatusChanged).Count(&said).Error); err != nil {
			t.Fatal(err)
		}
		if byHand.Status != projectmodel.IssueStatusCompleted || byHand.HeldOverStatus != projectmodel.IssueStatusOngoing || byHand.TaskID != 922 || said != 0 {
			t.Errorf("the one completed by hand is %+v, with %d changes in its history", byHand, said)
		}
		if err := connecting(map[int64]int64{404: 0}); err == nil {
			t.Error("an issue that is gone was connected")
		}
		failing := func(what string) {
			t.Helper()
			if err := connecting(map[int64]int64{905: 0}); !errors.Is(err, errTeamDB) {
				t.Errorf("%s failing: %v", what, err)
			}
		}
		failTeamStatement(t, g.db, "update", "addon_projects_issues", 0)
		failing("the issue's own row")
		if err := g.db.Callback().Update().Remove("test:team-fail-update-addon_projects_issues"); err != nil {
			t.Fatal(err)
		}
		failTeamStatement(t, g.db, "row", "tasks", 1)
		failing("the second read of its tasks")
		failing("the first")
	})
}

// An import that brings nothing new writes nothing.
func TestAnImportOfNothing(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ testRepo) {
		failTeamStatement(t, db, "create", "addon_projects_team_keys", 0)
		if err := dataStore(db).AddImport(t.Context(), pjAlice, 1, teamT0, projectmodel.TeamRows{}); err != nil {
			t.Error(err)
		}
	})
}

// More rows than one statement takes are all stored, and read again.
func TestManyTeamRows(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		var rows projectmodel.TeamRows
		for n := range int64(2*importBatch + 1) {
			rows.Issues = append(rows.Issues, projectmodel.Issue{ID: 10_000 + n, TeamID: 1, Number: 100 + n, ProjectID: g.p.ID, Title: fmt.Sprint(n), TitleKey: fmt.Sprint(n), CreatedAt: teamT0.Add(time.Duration(n) * time.Second)})
		}
		r := dataStore(g.db)
		if err := r.AddImport(t.Context(), pjAlice, 1, teamT0, rows); err != nil {
			t.Fatal(err)
		}
		read := 0
		for after := int64(0); ; {
			page, err := r.IssueRows(t.Context(), 1, after, 400)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Issues) == 0 {
				break
			}
			read, after = read+len(page.Issues), page.Issues[len(page.Issues)-1].Number
		}
		if read != len(rows.Issues) {
			t.Errorf("%d issues of %d", read, len(rows.Issues))
		}
	})
}

func TestTeamDataFailsWithTheDatabase(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ testRepo) {
		r := dataStore(db)
		for _, kind := range []string{"query", "row"} {
			failTeamStatement(t, db, kind, "addon_teams_members", 0)
			failTeamStatement(t, db, kind, "addon_projects_projects", 0)
			failTeamStatement(t, db, kind, "addon_projects_imported_people", 0)
			failTeamStatement(t, db, kind, "tasks", 0)
		}
		_, rows := r.TeamRows(t.Context(), 1)
		_, state := r.ImportState(t.Context(), pjAlice, 1)
		_, people := r.ImportedPeople(t.Context(), []int64{1})
		_, tasks := r.OwnTasks(t.Context(), pjAlice, []int64{1}, false)
		_, _, places := r.ProjectsWithoutPlace(t.Context(), pjAlice, 1, 1)
		lock := r.LockImportTeam(t.Context(), 1)
		for what, err := range map[string]error{"an export": rows, "the state": state, "people": people, "tasks": tasks, "places": places, "the locks": lock} {
			if !errors.Is(err, errTeamDB) {
				t.Errorf("%s: %v", what, err)
			}
		}
	})
}

// A task that somebody is changing is not waited for, as an import holds the
// team by then: it runs again.
func TestAnImportHoldsItsTasks(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		if g.db.Dialector.Name() != "postgres" {
			t.Skip("SQLite has one writer")
		}
		if err := g.db.Create(&coremodel.Task{ID: 930, UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "ongoing"}).Error; err != nil {
			t.Fatal(err)
		}
		holding := func(during func() error) error {
			return g.db.Transaction(func(tx *gorm.DB) error {
				ctx, r := dataStore(g.db).In(tx)
				if got, err := r.OwnTasks(ctx, pjAlice, []int64{930}, true); err != nil || got[930].Status != "ongoing" {
					return errors.Join(err, errTeamDB)
				}
				return during()
			})
		}
		if err := holding(func() error {
			if err := holding(func() error { return nil }); !errors.Is(err, limit.ErrMeanwhile) {
				t.Errorf("a task another import holds: %v", err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}
