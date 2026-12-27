// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// MoveWorkspaceID moves the webhooks of a workspace to its new id, in tx: left
// under the old one, they are sent no event, and the sweep deletes them as a
// deleted workspace's. Their deliveries name the webhook, and follow it.
func MoveWorkspaceID(tx *gorm.DB, _, oldID, newID int64) error {
	return tx.Model(&model.Webhook{}).Where("workspace_id = ?", oldID).UpdateColumn("workspace_id", newID).Error
}

// WebhookWorkspaces lists the workspaces that have a webhook.
func (r *repository) WebhookWorkspaces(ctx context.Context) ([]int64, error) {
	var ids []int64
	err := r.conn(ctx).Model(&model.Webhook{}).Distinct().Pluck("workspace_id", &ids).Error
	return ids, err
}

// MoveWorkspaceWebhooks is MoveWorkspaceID in the repository's own
// connection: for the reset's hook, and where none ran.
func (r *repository) MoveWorkspaceWebhooks(ctx context.Context, oldID, newID int64) error {
	return MoveWorkspaceID(r.conn(ctx), 0, oldID, newID)
}
