// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
)

// linkMember has the account, which just joined the team with an address of an
// imported file, be whom the file calls fileID: what they did is shown as the
// account's, and they lead and are to do again what nobody else was chosen for
// since. No row of the history is changed. The caller holds the team's row; the
// projects go before the issues, in id order, as in every change.
func linkMember(tx *gorm.DB, teamID, fileID, userID int64, at time.Time) error {
	if err := tx.Model(&projectmodel.ImportedPerson{}).Where("team_id = ? AND file_id = ?", teamID, fileID).Update("user_id", userID).Error; err != nil {
		return err
	}
	theirs := func() *gorm.DB {
		return tx.Model(&projectmodel.ImportedChoice{}).Select("row_id").Where("team_id = ? AND file_id = ?", teamID, fileID)
	}
	if err := tx.Model(&projectmodel.Project{}).Where("team_id = ? AND lead_user_id = 0 AND id IN (?)", teamID, theirs()).
		Updates(map[string]any{"lead_user_id": userID, "version": gorm.Expr("version + 1"), "updated_at": at}).Error; err != nil {
		return err
	}
	var ids []int64
	if err := tx.Model(&projectmodel.Issue{}).Where("team_id = ? AND id IN (?)", teamID, theirs()).Order("id").Pluck("id", &ids).Error; err != nil {
		return err
	}
	issues, err := lockIssues(tx, ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if issue, there := issues[id]; !there || issue.AssigneeUserID != 0 {
			continue
		}
		if err := updateIssue(tx, id, map[string]any{"assignee_user_id": userID}, at); err != nil {
			return err
		}
		if err := writeIssueActivity(tx, issues[id], issueActor{UserID: userID, At: at}, projectmodel.IssueActionAssigneeChanged, 0, userID); err != nil {
			return err
		}
	}
	return tx.Where("team_id = ? AND file_id = ?", teamID, fileID).Delete(&projectmodel.ImportedChoice{}).Error
}

// forgetImportedNames erases the names that files gave a deleted account.
func forgetImportedNames(tx *gorm.DB, userID int64, _ time.Time) error {
	return tx.Model(&projectmodel.ImportedPerson{}).Where("user_id = ? AND name <> ?", userID, "").Update("name", "").Error
}

// membersOf are the accounts in the team.
func membersOf(tx *gorm.DB, teamID int64) (ids []int64, err error) {
	return ids, teams.Members(tx).Select("user_id").Where("team_id = ?", teamID).Pluck("user_id", &ids).Error
}
