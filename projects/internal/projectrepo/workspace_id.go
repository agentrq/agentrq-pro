// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// MoveWorkspaceIDs moves every project and issue row that names a workspace
// by the workspace id resets, oldest first, in tx: those a server without
// Projects made. Moving again changes nothing. Teams' rows move before.
//
// A workspace moved onto a project leaves it when its team reads its tasks
// no more: its share ended, or it was archived or deleted, under its new
// id, which did not find this row.
func MoveWorkspaceIDs(tx *gorm.DB, resets []addon.WorkspaceIDReset) error {
	moved, err := workspaceid.Columns(tx, resets, projectmodel.Models()...)
	if err != nil {
		return err
	}
	for _, id := range moved {
		reads := fromShares(tx).Select("workspace_shares.team_id").
			Joins("JOIN workspaces ON workspaces.id = workspace_shares.workspace_id AND workspaces.archived_at IS NULL").
			Where("workspace_shares.workspace_id = ? AND workspace_shares.hide_tasks = ?", id, false)
		if err := tx.Where("workspace_id = ? AND team_id NOT IN (?)", id, reads).Delete(&projectmodel.ProjectWorkspace{}).Error; err != nil {
			return err
		}
	}
	return nil
}
