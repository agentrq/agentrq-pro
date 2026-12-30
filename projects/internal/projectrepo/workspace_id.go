// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// NamedWorkspaces are the ids of the workspaces a row names, each once.
func (r *repository) NamedWorkspaces(ctx context.Context) ([]int64, error) {
	named := map[int64]bool{}
	for _, c := range workspaceColumns {
		var ids []int64
		if err := r.conn(ctx).Table(c.table.TableName()).Distinct().Pluck(c.column, &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			named[id] = true
		}
	}
	return slices.Collect(maps.Keys(named)), nil
}

// MoveWorkspaceID is resetWorkspaceID for a reset no hook ran for. The
// workspace may have been put back on a project since: the newer row stays.
// It may have been unshared, or its tasks held back, too: it leaves the
// projects of a team that cannot read them, and its tasks that team's issues,
// as when its share ends. Its row is held, as a change that puts it on a
// project holds it.
func (r *repository) MoveWorkspaceID(ctx context.Context, oldID, newID int64) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		err := lockRow(tx.Model(&coremodel.Workspace{}).Where("id = ?", newID))
		if err != nil && !errors.Is(err, coredb.ErrNotFound) {
			return err
		}
		newer := tx.Model(&projectmodel.ProjectWorkspace{}).Select("project_id").Where("workspace_id = ?", newID)
		if err := tx.Where("workspace_id = ? AND project_id IN (?)", oldID, newer).Delete(&projectmodel.ProjectWorkspace{}).Error; err != nil {
			return err
		}
		if err := resetWorkspaceID(tx, 0, oldID, newID); err != nil {
			return err
		}
		readers := tasksShared(tx, newID).Select("workspace_shares.team_id")
		var left []projectmodel.ProjectWorkspace
		if err := tx.Where("workspace_id = ? AND team_id NOT IN (?)", newID, readers).Order("team_id").Find(&left).Error; err != nil {
			return err
		}
		for _, p := range left {
			// Its owner put it there: no one else can.
			if err := dropWorkspaceProjects(tx, p.TeamID, newID, p.UserID, time.Now().UTC()); err != nil {
				return err
			}
		}
		return nil
	})
}
