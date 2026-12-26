// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// MoveWorkspaceID moves the webhooks of a workspace to its new id, in tx: left
// under the old one, they are sent no event, and the sweep deletes them as a
// deleted workspace's. Their deliveries name the webhook, and follow it.
func MoveWorkspaceID(tx *gorm.DB, _, oldID, newID int64) error {
	return tx.Model(&model.Webhook{}).Where("workspace_id = ?", oldID).UpdateColumn("workspace_id", newID).Error
}
