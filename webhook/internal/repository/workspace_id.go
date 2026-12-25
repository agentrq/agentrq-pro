// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// MoveWorkspaceID moves a workspace's webhooks to its new id, in tx: under
// the former one its events do not find them, and the sweep deletes them as
// a deleted workspace's. A message waiting names the workspace as it was.
func MoveWorkspaceID(tx *gorm.DB, _, oldID, newID int64) error {
	return tx.Model(&model.Webhook{}).Where("workspace_id = ?", oldID).UpdateColumn("workspace_id", newID).Error
}

// MoveWorkspaceIDs moves the webhooks by the workspace id resets, oldest
// first, in tx: those a server without the add-on made. Moving again
// changes nothing.
func MoveWorkspaceIDs(tx *gorm.DB, resets []addon.WorkspaceIDReset) error {
	_, err := workspaceid.Columns(tx, resets, model.Models()...)
	return err
}
