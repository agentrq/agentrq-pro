// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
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
	now := workspaceid.Latest(resets)
	gone, err := leavingProjects(tx, now)
	if err != nil {
		return err
	}
	if err := lockForMove(tx, now, gone); err != nil {
		return err
	}
	if err := workspaceid.Columns(tx, resets, projectmodel.Models()...); err != nil {
		return err
	}
	for _, p := range gone {
		if err := dropWorkspaceProjects(tx, p.TeamID, p.WorkspaceID, p.UserID, time.Now().UTC()); err != nil {
			return err
		}
	}
	return nil
}

// leavingProjects are the places on projects of a workspace reset whose
// team reads its tasks no more, one a team, each by the id now.
func leavingProjects(tx *gorm.DB, now map[int64]int64) ([]projectmodel.ProjectWorkspace, error) {
	ids, err := workspaceid.Held(tx, projectmodel.ProjectWorkspace{}.TableName(), "workspace_id", now)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var places, gone []projectmodel.ProjectWorkspace
	if err := tx.Distinct("team_id", "workspace_id", "user_id").Where("workspace_id IN ?", ids).Order("team_id, workspace_id").Find(&places).Error; err != nil {
		return nil, err
	}
	for _, p := range places {
		p.WorkspaceID = now[p.WorkspaceID]
		var reads int64
		if err := fromShares(tx).
			Joins("JOIN workspaces ON workspaces.id = workspace_shares.workspace_id AND workspaces.archived_at IS NULL").
			Where("workspace_shares.team_id = ? AND workspace_shares.workspace_id = ? AND workspace_shares.hide_tasks = ?", p.TeamID, p.WorkspaceID, false).
			Count(&reads).Error; err != nil {
			return nil, err
		}
		if reads == 0 {
			gone = append(gone, p)
		}
	}
	return gone, nil
}

// lockForMove holds the rows the move changes in the order every change
// takes them: the tasks of the workspaces that leave, the projects, then
// the issues. Another instance is serving meanwhile, and a deadlock with it
// would fail this one's start.
func lockForMove(tx *gorm.DB, now map[int64]int64, gone []projectmodel.ProjectWorkspace) error {
	leaving := make([]int64, len(gone))
	for i, p := range gone {
		leaving[i] = p.WorkspaceID
	}
	var issues []int64
	if len(leaving) > 0 {
		workspaces := tx.Model(&coremodel.Workspace{}).Select("id").Where("id IN ? OR fork_of_id IN ?", leaving, leaving)
		tasks, err := lockTasks(tx, tx.Model(&coremodel.Task{}).Where("workspace_id IN (?) AND id IN (?)", workspaces, tx.Model(&projectmodel.IssueTask{}).Select("task_id")))
		if err != nil {
			return err
		}
		for _, t := range tasks {
			issues = append(issues, t.IssueID)
		}
	}
	for _, rows := range []struct {
		model any
		table string
		ids   []int64
	}{{&projectmodel.Project{}, projectmodel.Project{}.TableName(), nil}, {&projectmodel.Issue{}, projectmodel.Issue{}.TableName(), issues}} {
		made, err := workspaceid.Held(tx, rows.table, "created_by_workspace_id", now)
		if err != nil {
			return err
		}
		if len(made)+len(rows.ids) == 0 {
			continue
		}
		var held []int64
		if err := tx.Model(rows.model).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("created_by_workspace_id IN ? OR id IN ?", made, rows.ids).Order("id").Pluck("id", &held).Error; err != nil {
			return err
		}
	}
	return nil
}
