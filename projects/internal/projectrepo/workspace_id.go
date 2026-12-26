// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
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
	places, err := movingPlaces(tx, now)
	if err != nil {
		return err
	}
	gone, err := leaving(tx, places)
	if err != nil {
		return err
	}
	if err := lockForMove(tx, now, places, gone); err != nil {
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

// movingPlaces are the places on projects of the workspaces reset, each by
// the workspace's id now. It holds their teams, then the workspaces: an
// unshare, or an archive, on another instance is over before they are read,
// or finds them moved.
func movingPlaces(tx *gorm.DB, now map[int64]int64) ([]projectmodel.ProjectWorkspace, error) {
	ids, err := workspaceid.Held(tx, projectmodel.ProjectWorkspace{}.TableName(), "workspace_id", now)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var places []projectmodel.ProjectWorkspace
	if err := tx.Where("workspace_id IN ?", ids).Order("team_id, id").Find(&places).Error; err != nil {
		return nil, err
	}
	var teamID int64
	moved := make([]int64, len(places))
	for i := range places {
		places[i].WorkspaceID = now[places[i].WorkspaceID]
		moved[i] = places[i].WorkspaceID
		if places[i].TeamID == teamID {
			continue
		}
		teamID = places[i].TeamID
		if err := teams.LockTeam(tx, teamID); err != nil && !errors.Is(err, addon.ErrNotFound) {
			return nil, err
		}
	}
	return places, holdRows(tx, &coremodel.Workspace{}, "id IN ?", moved)
}

// leaving are those of the places whose team reads the workspace's tasks no
// more, one for each team and workspace.
func leaving(tx *gorm.DB, places []projectmodel.ProjectWorkspace) ([]projectmodel.ProjectWorkspace, error) {
	type key struct{ team, workspace int64 }
	seen := map[key]bool{}
	var gone []projectmodel.ProjectWorkspace
	for _, p := range places {
		k := key{p.TeamID, p.WorkspaceID}
		if seen[k] {
			continue
		}
		seen[k] = true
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

// lockForMove holds the other rows the move changes in the order every
// change takes them: the tasks of the workspaces that leave, the projects,
// then the issues.
func lockForMove(tx *gorm.DB, now map[int64]int64, places, gone []projectmodel.ProjectWorkspace) error {
	left := make([]int64, len(gone))
	for i, p := range gone {
		left[i] = p.WorkspaceID
	}
	workspaces := tx.Model(&coremodel.Workspace{}).Select("id").Where("id IN ? OR fork_of_id IN ?", left, left)
	tasks, err := lockTasks(tx, tx.Model(&coremodel.Task{}).Where("workspace_id IN (?) AND id IN (?)", workspaces, tx.Model(&projectmodel.IssueTask{}).Select("task_id")))
	if err != nil {
		return err
	}
	projects, issues := make([]int64, len(places)), make([]int64, len(tasks))
	for i, p := range places {
		projects[i] = p.ProjectID
	}
	for i, t := range tasks {
		issues[i] = t.IssueID
	}
	for _, rows := range []struct {
		model any
		table string
		ids   []int64
	}{{&projectmodel.Project{}, projectmodel.Project{}.TableName(), projects}, {&projectmodel.Issue{}, projectmodel.Issue{}.TableName(), issues}} {
		made, err := workspaceid.Held(tx, rows.table, "created_by_workspace_id", now)
		if err != nil {
			return err
		}
		if err := holdRows(tx, rows.model, "created_by_workspace_id IN ? OR id IN ?", made, rows.ids); err != nil {
			return err
		}
	}
	return nil
}

// holdRows locks the model's rows where matches, in id order, until tx ends.
func holdRows(tx *gorm.DB, model any, where string, args ...any) error {
	var held []int64
	return tx.Model(model).Clauses(clause.Locking{Strength: "UPDATE"}).Where(where, args...).Order("id").Pluck("id", &held).Error
}
