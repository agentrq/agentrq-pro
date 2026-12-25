// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// MoveWorkspaceIDs moves every project and issue row that names a workspace
// by the workspace id resets, oldest first, in tx: those a server without
// Projects made. Moving again changes nothing. Teams' rows move before.
//
// A workspace moved onto a project leaves it, and its tasks and its forks'
// their issues, when its team reads its tasks no more: its share ended, or
// it was archived or deleted, under its new id, which did not find this row.
func MoveWorkspaceIDs(tx *gorm.DB, resets []addon.WorkspaceIDReset) error {
	moved, err := workspaceid.Columns(tx, resets, projectmodel.Models()...)
	if err != nil {
		return err
	}
	for _, id := range moved {
		reads := fromShares(tx).Select("workspace_shares.team_id").
			Joins("JOIN workspaces ON workspaces.id = workspace_shares.workspace_id AND workspaces.archived_at IS NULL").
			Where("workspace_shares.workspace_id = ? AND workspace_shares.hide_tasks = ?", id, false)
		var gone []projectmodel.ProjectWorkspace
		if err := tx.Distinct("team_id", "user_id").Where("workspace_id = ? AND team_id NOT IN (?)", id, reads).Order("team_id").Find(&gone).Error; err != nil {
			return err
		}
		for _, p := range gone {
			if err := dropWorkspaceProjects(tx, p.TeamID, id, p.UserID, time.Now().UTC()); err != nil {
				return err
			}
		}
	}
	return nil
}
