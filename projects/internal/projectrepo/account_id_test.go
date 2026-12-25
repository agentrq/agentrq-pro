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
