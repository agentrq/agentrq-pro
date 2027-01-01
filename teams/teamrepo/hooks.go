// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"reflect"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// Hooks are the Teams add-on's part in the server's own changes: a deleted
// workspace's shares, memory exclusions and team skill choices go, after its
// row, and so do those of one moved to another account, as nobody there shared
// it; a reset id moves them and the team log's targets, as a merge with
// another workspace does; an account's reset
// id moves every row that names it; a deleted Pano doc's shares go, after
// its row; a person deleting their account has their address erased here
// (the rest is DeleteAccount's). They run whether Teams is on or not, so its
// rows follow the server's while it is off.
func Hooks() addon.Hooks {
	return addon.Hooks{
		WorkspaceDeleted: dropWorkspaceRows,
		WorkspaceMoved: func(tx *gorm.DB, workspaceID, _, _ int64) error {
			return dropWorkspaceRows(tx, workspaceID)
		},
		WorkspaceIDReset: func(tx *gorm.DB, _, oldID, newID int64) error {
			return MoveWorkspaceID(tx, oldID, newID)
		},
		// As a reset of its id: where both have a row that may be there once, the
		// one of the workspace that stays is kept.
		WorkspaceMerged: func(tx *gorm.DB, _, workspaceID, otherID int64) error {
			return MoveWorkspaceID(tx, otherID, workspaceID)
		},
		AccountIDReset: MoveAccountID,
		PanoDocDeleted: func(tx *gorm.DB, docID int64) error {
			return tx.Where("doc_id = ?", docID).Delete(&teammodel.PanoDocShare{}).Error
		},
		WorkspaceDeleting: func(tx *gorm.DB, _, userID int64, _ time.Time) error {
			return lockDeleted(tx, userID)
		},
		AccountDeleting: func(tx *gorm.DB, _ int64, email string, at time.Time) error {
			// The address is still theirs: another instance's clock may run
			// ahead of this one's.
			return eraseAddress(tx, email, at.Add(time.Hour))
		},
	}
}

// WorkspaceRows are the team tables whose workspace_id names a workspace of
// an account's.
var WorkspaceRows = []any{&teammodel.WorkspaceShare{}, &teammodel.MemoryExclusion{}, &teammodel.TeamSkillChoice{}, &teammodel.ImportedWorkspace{}}

// dropWorkspaceRows takes a workspace out of every team.
func dropWorkspaceRows(tx *gorm.DB, workspaceID int64) error {
	for _, m := range WorkspaceRows {
		if err := tx.Where("workspace_id = ?", workspaceID).Delete(m).Error; err != nil {
			return err
		}
	}
	return nil
}

// MoveWorkspaceID moves the team rows that name a workspace, and the team
// log's targets, from its old id to its new one, in tx. A row moved already
// is left as it is, so moving again by the same reset changes nothing.
//
// Its owner, who saw it shared with nobody since a reset no hook ran for, may
// have shared it again: what the new id has already is their last word. A row
// that would be one with it goes, and a share that moves beside one using its
// team's mission or note keeps the workspace's own (oneTeamText).
func MoveWorkspaceID(tx *gorm.DB, oldID, newID int64) error {
	for _, k := range []struct {
		model any
		key   string // with workspace_id, what is unique
	}{
		{&teammodel.WorkspaceShare{}, "team_id"},
		{&teammodel.TeamSkillChoice{}, "skill_id"},
		{&teammodel.MemoryExclusion{}, "user_id, excluded_user_id"},
	} {
		newer := tx.Model(k.model).Select(k.key).Where("workspace_id = ?", newID)
		if err := tx.Where("workspace_id = ? AND ("+k.key+") IN (?)", oldID, newer).Delete(k.model).Error; err != nil {
			return err
		}
	}
	for _, own := range []string{"own_mission", "own_self_learning_note"} {
		used := tx.Model(&teammodel.WorkspaceShare{}).Select("1").Where("workspace_id = ? AND "+own+" = ?", newID, false)
		if err := tx.Model(&teammodel.WorkspaceShare{}).Where("workspace_id = ? AND EXISTS (?)", oldID, used).UpdateColumn(own, true).Error; err != nil {
			return err
		}
	}
	for _, m := range WorkspaceRows {
		// A fresh model each time, as the server's reset makes one.
		if err := tx.Model(freshModel(m)).Where("workspace_id = ?", oldID).UpdateColumn("workspace_id", newID).Error; err != nil {
			return err
		}
	}
	return tx.Model(&teammodel.TeamManagementActivity{}).Where("target_workspace_id = ?", oldID).UpdateColumn("target_workspace_id", newID).Error
}

// freshModel is a new, empty model of m's type: UpdateColumn writes the new
// id back into the model it is given, and on a table keyed by workspace_id
// the next reset would then match no rows.
func freshModel(m any) any {
	return reflect.New(reflect.TypeOf(m).Elem()).Interface()
}
