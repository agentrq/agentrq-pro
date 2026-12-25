// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// An issue's history names an assignee by its new id; another action's
// values stay, though the number is the same.
func TestMoveAccountID(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ testRepo) {
		const was, now, issue = int64(9001), int64(9002), int64(9040)
		for _, a := range []projectmodel.IssueActivity{
			{Action: projectmodel.IssueActionAssigneeChanged, FromValue: was, ToValue: 7},
			{Action: projectmodel.IssueActionAssigneeChanged, FromValue: 7, ToValue: was},
			{Action: projectmodel.IssueActionTaskLinked, ToValue: was},
		} {
			a.TeamID, a.IssueID, a.ActorUserID, a.CreatedAt = 10, issue, was, teamT0
			if err := db.Create(&a).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Transaction(func(tx *gorm.DB) error { return MoveAccountID(tx, was, now) }); err != nil {
			t.Fatal(err)
		}
		var rows []projectmodel.IssueActivity
		if err := db.Where("issue_id = ?", issue).Order("id").Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, a := range rows {
			got = append(got, fmt.Sprint(a.ActorUserID, a.FromValue, a.ToValue))
		}
		if want := []string{"9002 9002 7", "9002 7 9002", "9002 0 9001"}; !slices.Equal(got, want) {
			t.Errorf("the history is %q, want %q", got, want)
		}
		// The columns move first, in one statement here, then the values.
		failTeamStatement(t, db, "update", "addon_projects_issue_activities", 1)
		if err := MoveAccountID(db, now, was); !errors.Is(err, errTeamDB) {
			t.Errorf("the database failing gave %v", err)
		}
	})
}

// Projects off, Teams' start moves its rows too, so root leaving a team
// after its reset takes its part of the projects, and leads none of them
// once Projects is on.
func TestARootThatLeavesATeamWhileProjectsIsOffLeadsNothing(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, _ testRepo) {
		const was, now, team = int64(9001), int64(9002), int64(9010)
		if err := errors.Join(
			db.Create(&projectmodel.Project{ID: 9020, TeamID: team, Name: "a", NameKey: "a", LeadUserID: was, CreatedByUserID: was}).Error,
			db.Create(&projectmodel.ProjectWorkspace{ID: 9030, TeamID: team, ProjectID: 9020, WorkspaceID: 9100, UserID: was}).Error,
		); err != nil {
			t.Fatal(err)
		}
		off := TeamHooks(&HookSlot{})
		if err := db.Transaction(func(tx *gorm.DB) error { return off.AccountIDReset(tx, was, now) }); err != nil {
			t.Fatal(err)
		}
		if err := db.Transaction(func(tx *gorm.DB) error { return off.MemberLeaving(tx, team, now, now, teamT0) }); err != nil {
			t.Fatal(err)
		}
		var p projectmodel.Project
		var places int64
		if err := errors.Join(db.First(&p, 9020).Error, db.Model(&projectmodel.ProjectWorkspace{}).Where("team_id = ?", team).Count(&places).Error); err != nil {
			t.Fatal(err)
		}
		if p.LeadUserID != 0 || places != 0 {
			t.Errorf("out of the team, root leads its project as %d, with %d workspaces on it", p.LeadUserID, places)
		}
	})
}
