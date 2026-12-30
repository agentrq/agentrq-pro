// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teams is the Teams add-on: teams of accounts, their invitations
// and activity, the workspaces and Pano docs their members share with them,
// team workspaces with their skills and Git Sync, and team mode, which reads
// a teammate's shared tasks and memory. It is built from the add-on API
// alone; a server built with it imports it for its init.
package projectrepo

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// waitingForBob is an imported team where a member of the file led the project,
// had both issues, and one of another team is waited for by the same id.
func waitingForBob(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := addImport(db); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&projectmodel.ImportedChoice{RowID: 901, TeamID: 1, FileID: 3}, &projectmodel.ImportedChoice{RowID: 905, TeamID: 1, FileID: 3}, &projectmodel.ImportedChoice{RowID: 906, TeamID: 1, FileID: 3},
		&projectmodel.ImportedChoice{RowID: 404, TeamID: 1, FileID: 3}, &projectmodel.ImportedChoice{RowID: 950, TeamID: 2, FileID: 3}, &projectmodel.ImportedPerson{ID: 951, TeamID: 2, FileID: 3, Name: "Carol, before"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&projectmodel.Issue{}).Where("id = 906").Update("assignee_user_id", pjAlice).Error; err != nil {
		t.Fatal(err)
	}
}

// Who joins with the address of a member of the file leads and has again what
// nobody was given meanwhile, with a line in the issue's history, and only in
// that team.
func TestWhoJoinsHasTheirsAgain(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		waitingForBob(t, g.db)
		at := teamT0.Add(time.Hour)
		link := func() {
			t.Helper()
			if err := g.db.Transaction(func(tx *gorm.DB) error { return TeamHooks(&HookSlot{}).MemberLinked(tx, 1, 3, pjBob, at) }); err != nil {
				t.Fatal(err)
			}
		}
		link()
		link() // there is nothing left to do
		var pr projectmodel.Project
		var free, taken projectmodel.Issue
		var people []projectmodel.ImportedPerson
		var choices []projectmodel.ImportedChoice
		var lines []projectmodel.IssueActivity
		if err := errors.Join(g.db.First(&pr, 901).Error, g.db.First(&free, 905).Error, g.db.First(&taken, 906).Error, g.db.Order("id").Find(&people).Error, g.db.Find(&choices).Error,
			g.db.Where("action = ?", projectmodel.IssueActionAssigneeChanged).Find(&lines).Error); err != nil {
			t.Fatal(err)
		}
		if pr.LeadUserID != pjBob || pr.Version != 2 || free.AssigneeUserID != pjBob || taken.AssigneeUserID != pjAlice {
			t.Errorf("the project is led by %d in version %d, and the issues are %d's and %d's", pr.LeadUserID, pr.Version, free.AssigneeUserID, taken.AssigneeUserID)
		}
		if len(people) != 2 || people[0].UserID != pjBob || people[1].UserID != 0 || len(choices) != 1 || choices[0].TeamID != 2 {
			t.Errorf("the people are %+v, and waited for is %+v", people, choices)
		}
		if len(lines) != 1 || lines[0].IssueID != 905 || lines[0].ActorUserID != pjBob || lines[0].ToValue != pjBob || !lines[0].CreatedAt.Equal(at) {
			t.Errorf("the history has %+v", lines)
		}
		// Their account gone, no name of theirs is left.
		if err := forgetImportedNames(g.db, pjBob, at); err != nil {
			t.Fatal(err)
		}
		if err := g.db.Order("id").Find(&people).Error; err != nil || people[0].Name != "" || people[1].Name == "" {
			t.Errorf("then the people are %+v, %v", people, err)
		}
	})
}

func TestLinkingAMemberFailsWithTheDatabase(t *testing.T) {
	for what, c := range map[string][2]string{
		"the person": {"update", "addon_projects_imported_people"}, "the project": {"update", "addon_projects_projects"}, "the issues": {"query", "addon_projects_issues"},
		"an issue": {"update", "addon_projects_issues"}, "the history": {"create", "addon_projects_issue_activities"}, "the choices": {"delete", "addon_projects_imported_choices"},
	} {
		t.Run(what, func(t *testing.T) {
			forEachIssueDB(t, func(t *testing.T, g issueRig) {
				waitingForBob(t, g.db)
				tries := 1
				if what == "the issues" {
					tries = 2 // their ids, then their rows
				}
				for n := range tries {
					failTeamStatement(t, g.db, c[0], c[1], tries-1-n)
					err := g.db.Transaction(func(tx *gorm.DB) error { return linkMember(tx, 1, 3, pjBob, teamT0) })
					if !errors.Is(err, errTeamDB) {
						t.Errorf("failing: %v", err)
					}
				}
			})
		})
	}
}
