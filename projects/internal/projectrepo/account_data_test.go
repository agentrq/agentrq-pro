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

func accountStore(db *gorm.DB) *AccountStore {
	return NewAccountStore(func(context.Context) *gorm.DB { return db })
}

// accountTeam is what an import brings into team 1: a row of each table.
func accountTeam() projectmodel.AccountRows {
	return projectmodel.AccountRows{
		Keys:       []projectmodel.TeamKey{{TeamID: 1, IssueKey: "ENG", LastNumber: 40}},
		People:     []projectmodel.ImportedPerson{{ID: 900, TeamID: 1, Name: "Bob, before"}},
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

func addAccountTeam(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		ctx, r := accountStore(db).In(tx)
		if err := r.LockImportTeams(ctx, []int64{1}); err != nil {
			return err
		}
		return r.AddAccountRows(ctx, pjAlice, []int64{1}, accountTeam())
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
		if err := addAccountTeam(g.db); err != nil {
			t.Fatal(err)
		}
		r := accountStore(g.db)
		s, err := r.AccountState(ctx, pjAlice, []int64{1}, teamT0)
		if err != nil {
			t.Fatal(err)
		}
		place := func(id int64) projectmodel.TeamPlace { return projectmodel.TeamPlace{TeamID: 1, ID: id} }
		if s.Keys[1].LastNumber != 40 || len(s.Keys) != 1 || !maps.Equal(s.Rows, map[projectmodel.TeamPlace]int64{place(1): 901}) || len(s.Projects) != 2 || len(s.Issues) != 2 || len(s.Links) != 1 || len(s.Workspaces) != 2 || len(s.Milestones) != 1 || s.Milestones[0].ID != 902 || s.Milestones[0].ProjectID != 901 || s.Teams[1] == "" || len(s.Teams) != 1 || !s.Peopled[1] || s.Names[pjBackend] == "" ||
			len(s.People) != 1 || s.People[0].Name != "Bob, before" || !maps.Equal(s.Worked, map[int64]bool{908: true}) {
			t.Errorf("the team has %+v", s)
		}
		if !maps.Equal(s.Parents, map[int64]int64{pjBackend: pjBackend, pjFork: pjBackend, pjPrivate: pjPrivate, pjHidden: pjHidden, pjArchived: pjArchived}) || !maps.Equal(s.Docs, map[int64]bool{pjPlan: true}) ||
			!maps.Equal(s.SharedWorkspaces, map[projectmodel.TeamPlace]bool{place(pjBackend): true, place(pjArchived): true}) || !maps.Equal(s.SharedDocs, map[projectmodel.TeamPlace]bool{place(pjSpec): true}) {
			t.Errorf("the account has %v, docs %v, shares %v and %v", s.Parents, s.Docs, s.SharedWorkspaces, s.SharedDocs)
		}
		if names, err := r.ImportedPeople(ctx, []int64{900, 951, 1}); err != nil || !maps.Equal(names, map[int64]string{900: "Bob, before", 951: "Carol, before"}) {
			t.Errorf("the people are %v, %v", names, err)
		}
		// Only the account's own tasks, however many are asked for.
		ids := make([]int64, taskBatch)
		if got, err := r.OwnTasks(ctx, pjAlice, append(ids, 908, 909, 404)); err != nil || len(got) != 1 || got[908].ID != 908 || got[908].UserID != pjAlice || got[908].WorkspaceID != pjBackend || got[908].Status != "ongoing" {
			t.Errorf("the tasks are %v, %v", got, err)
		}

		// An export has the projects of the account's teams, whoever's they
		// are, and none of another team's.
		for _, row := range []any{&projectmodel.IssueTask{TaskID: 909, IssueID: 906, CreatedAt: teamT0},
			&coremodel.Task{ID: 910, UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "completed"}, &coremodel.Task{ID: 911, UserID: pjAlice, WorkspaceID: pjBackend, Title: "t", Status: "completed"},
			&projectmodel.IssueActivity{TeamID: 1, IssueID: 905, Action: projectmodel.IssueActionTaskLinked, ToValue: 908}, &projectmodel.IssueActivity{TeamID: 1, IssueID: 905, Action: projectmodel.IssueActionTaskUnlinked, FromValue: 909},
			// An id of another kind, that a task of hers has too.
			&projectmodel.IssueActivity{TeamID: 1, IssueID: 905, Action: projectmodel.IssueActionLinkAdded, ToValue: 911},
			&projectmodel.IssueLink{ID: 912, TeamID: 1, IssueID: 905, KeyHash: 6, URL: "https://b.example", FromTaskID: 910}} {
			if err := g.db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		out, err := r.AccountRows(ctx, pjAlice)
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Keys) != 1 || len(out.Projects) != 2 || len(out.Milestones) != 1 || len(out.Links) != 1 || len(out.Workspaces) != 2 || len(out.Issues) != 2 || out.Issues[0].Number != 39 || len(out.IssueLinks) != 2 || !slices.Equal(out.OwnTasks, []int64{908, 910}) || len(out.Blockers) != 1 ||
			len(out.Activities) != 4 || len(out.Tasks) != 2 || out.Tasks[0].UserID != pjAlice || out.Tasks[0].WorkspaceID != pjBackend || out.Tasks[1].Status != "completed" ||
			!slices.Equal(out.Own, []int64{pjBackend, pjFork, pjPrivate, pjHidden, pjArchived}) {
			t.Errorf("exported %+v", out)
		}
		if out, err := r.AccountRows(ctx, pjCarol); err != nil || len(out.Projects) != 1 || out.Projects[0].ID != 950 || len(out.Issues)+len(out.Tasks) != 0 {
			t.Errorf("Carol's are %+v, %v", out, err)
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
		r := accountStore(g.db)
		if short, why, err := r.ProjectsWithoutPlace(t.Context(), pjAlice, []int64{1}, 3); short != 0 || why != "" || err != nil {
			t.Errorf("with no limit, %d %q %v", short, why, err)
		}
		var asked []int64
		var with error
		limit.Keep(func(_ *gorm.DB, account int64, others []int64, _ limit.Kind) (int64, int64, error) {
			asked = append([]int64{account}, others...)
			return 5, 1, with
		})
		if short, why, err := r.ProjectsWithoutPlace(t.Context(), pjAlice, []int64{1}, 3); short != 1 || why == "" || err != nil || !slices.Contains(asked, pjBob) || slices.Contains(asked, pjCarol) {
			t.Errorf("past it, %d %q %v, of %v", short, why, err, asked)
		}
		if err := addAccountTeam(g.db); !errors.As(err, new(*addon.Refusal)) {
			t.Errorf("a full organization: %v", err)
		}
		// An archived project takes no place, however full it is.
		archived := projectmodel.AccountRows{Projects: []projectmodel.Project{{ID: 960, TeamID: 1, Name: "Old", NameKey: "old", Status: projectmodel.ProjectStatusArchived, Version: 1}}}
		if err := r.AddAccountRows(t.Context(), pjAlice, []int64{1}, archived); err != nil {
			t.Errorf("an archived project in a full organization: %v", err)
		}
		with = limit.ErrMeanwhile
		if err := addAccountTeam(g.db); !errors.Is(err, limit.ErrMeanwhile) || errors.As(err, new(*addon.Refusal)) {
			t.Errorf("a place taken meanwhile: %v", err)
		}
		if _, _, err := r.ProjectsWithoutPlace(t.Context(), pjAlice, []int64{1}, 3); !errors.Is(err, limit.ErrMeanwhile) {
			t.Errorf("a place taken before: %v", err)
		}
	})
}

// An import that brings nothing new writes nothing.
func TestAddNoAccountRows(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ testRepo) {
		failTeamStatement(t, db, "create", "addon_projects_team_keys", 0)
		if err := accountStore(db).AddAccountRows(t.Context(), pjAlice, []int64{1}, projectmodel.AccountRows{}); err != nil {
			t.Error(err)
		}
	})
}

// More rows than one statement takes are all stored, and read again.
func TestManyAccountRows(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		var rows projectmodel.AccountRows
		for n := range int64(2*importBatch + 1) {
			rows.Issues = append(rows.Issues, projectmodel.Issue{ID: 10_000 + n, TeamID: 1, Number: 100 + n, ProjectID: g.p.ID, Title: fmt.Sprint(n), TitleKey: fmt.Sprint(n), CreatedAt: teamT0.Add(time.Duration(n) * time.Second)})
		}
		r := accountStore(g.db)
		if err := r.AddAccountRows(t.Context(), pjAlice, []int64{1}, rows); err != nil {
			t.Fatal(err)
		}
		if out, err := r.AccountRows(t.Context(), pjAlice); err != nil || len(out.Issues) != len(rows.Issues) {
			t.Errorf("%d issues of %d, %v", len(out.Issues), len(rows.Issues), err)
		}
	})
}

func TestAccountDataFailsWithTheDatabase(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ testRepo) {
		r := accountStore(db)
		for _, kind := range []string{"query", "row"} {
			failTeamStatement(t, db, kind, "addon_teams_members", 0)
			failTeamStatement(t, db, kind, "addon_projects_projects", 0)
			failTeamStatement(t, db, kind, "addon_projects_imported_people", 0)
			failTeamStatement(t, db, kind, "tasks", 0)
		}
		_, rows := r.AccountRows(t.Context(), pjAlice)
		_, state := r.AccountState(t.Context(), pjAlice, []int64{1}, teamT0)
		_, people := r.ImportedPeople(t.Context(), []int64{1})
		_, tasks := r.OwnTasks(t.Context(), pjAlice, []int64{1})
		_, _, places := r.ProjectsWithoutPlace(t.Context(), pjAlice, []int64{1}, 1)
		lock := r.LockImportTeams(t.Context(), []int64{1})
		for what, err := range map[string]error{"an export": rows, "the state": state, "people": people, "tasks": tasks, "places": places, "the locks": lock} {
			if !errors.Is(err, errTeamDB) {
				t.Errorf("%s: %v", what, err)
			}
		}
	})
}
