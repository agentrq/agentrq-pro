// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// AccountWebhooks are the webhooks of the account's workspaces, without their
// secrets, each workspace's oldest first. One whose workspace was deleted is
// left out: the sweep has yet to take it.
func (r *repository) AccountWebhooks(ctx context.Context, accountID int64) ([]model.Webhook, error) {
	var ws []model.Webhook
	own := r.conn(ctx).Model(&model.OwnWorkspace{}).Select("id").Where("user_id = ?", accountID)
	err := r.conn(ctx).Omit("secret", "prev_secret").Where("user_id = ? AND workspace_id IN (?)", accountID, own).
		Order("workspace_id asc, id asc").Find(&ws).Error
	return ws, err
}

// OwnWorkspaces are the account's workspaces.
func (r *repository) OwnWorkspaces(ctx context.Context, accountID int64) ([]model.OwnWorkspace, error) {
	var ws []model.OwnWorkspace
	err := r.conn(ctx).Where("user_id = ?", accountID).Find(&ws).Error
	return ws, err
}
