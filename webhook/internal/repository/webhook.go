// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// CreateWebhook stores a webhook.
func (r *repository) CreateWebhook(ctx context.Context, w model.Webhook) error {
	return r.conn(ctx).Create(&w).Error
}

// CountWebhooks counts a workspace's webhooks.
func (r *repository) CountWebhooks(ctx context.Context, workspaceID int64) (int64, error) {
	var n int64
	err := r.conn(ctx).Model(&model.Webhook{}).Where("workspace_id = ?", workspaceID).Count(&n).Error
	return n, err
}

// GetWebhook returns one of a workspace's webhooks, or ErrNotFound.
func (r *repository) GetWebhook(ctx context.Context, id, workspaceID int64) (model.Webhook, error) {
	var w model.Webhook
	err := r.conn(ctx).Where("id = ? AND workspace_id = ?", id, workspaceID).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Webhook{}, ErrNotFound
	}
	return w, err
}

// GetWebhookByID returns a webhook whatever its workspace, or ErrNotFound:
// for the delivery workers, never a request.
func (r *repository) GetWebhookByID(ctx context.Context, id int64) (model.Webhook, error) {
	var w model.Webhook
	err := r.conn(ctx).Where("id = ?", id).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Webhook{}, ErrNotFound
	}
	return w, err
}

// ListWebhooks returns a workspace's webhooks, oldest first.
func (r *repository) ListWebhooks(ctx context.Context, workspaceID int64) ([]model.Webhook, error) {
	var ws []model.Webhook
	err := r.conn(ctx).Where("workspace_id = ?", workspaceID).Order("id asc").Find(&ws).Error
	return ws, err
}

// UpdateWebhook writes a person's change to a webhook: only the fields it
// sets, so it cannot undo what an attempt or a rotation wrote meanwhile. It
// returns ErrNotFound when the webhook is gone, and ErrConflict when it was
// turned the way the change turns it since it was read.
func (r *repository) UpdateWebhook(ctx context.Context, id, workspaceID int64, ch model.WebhookChange) error {
	set := map[string]any{"updated_at": ch.UpdatedAt}
	q := r.conn(ctx).Model(&model.Webhook{}).Where("id = ? AND workspace_id = ?", id, workspaceID)
	if ch.URL != nil {
		set["url"] = *ch.URL
	}
	if ch.Description != nil {
		set["description"] = *ch.Description
	}
	if ch.Events != nil {
		set["events"] = *ch.Events
	}
	if ch.Enabled != nil {
		set["enabled"] = *ch.Enabled
		q = q.Where("enabled = ?", !*ch.Enabled)
		if ch.DisabledReason != nil {
			set["disabled_reason"] = *ch.DisabledReason
		}
		if ch.ClearFailingSince {
			set["failing_since"] = nil
		}
	}
	return r.changed(ctx, id, workspaceID, q.Updates(set))
}

// RotateWebhookSecret replaces a webhook's secret, from the one it was read
// with, which keeps signing until until. It returns ErrNotFound when the
// webhook is gone, and ErrConflict when another rotation came first.
func (r *repository) RotateWebhookSecret(ctx context.Context, id, workspaceID int64, from, to string, until, at time.Time) error {
	res := r.conn(ctx).Model(&model.Webhook{}).Where("id = ? AND workspace_id = ? AND secret = ?", id, workspaceID, from).
		Updates(map[string]any{"secret": to, "prev_secret": from, "prev_secret_until": until, "updated_at": at})
	return r.changed(ctx, id, workspaceID, res)
}

// changed says why a guarded update changed nothing: the webhook is gone,
// or no longer as it was read.
func (r *repository) changed(ctx context.Context, id, workspaceID int64, res *gorm.DB) error {
	if res.Error != nil || res.RowsAffected > 0 {
		return res.Error
	}
	if _, err := r.GetWebhook(ctx, id, workspaceID); err != nil {
		return err
	}
	return ErrConflict
}

// DeleteWebhook removes a webhook and its log, and returns ErrNotFound when
// it is gone.
func (r *repository) DeleteWebhook(ctx context.Context, id, workspaceID int64) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ? AND workspace_id = ?", id, workspaceID).Delete(&model.Webhook{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return tx.Where("webhook_id = ?", id).Delete(&model.WebhookDelivery{}).Error
	})
}

// RecordWebhookAttempt notes an attempt on its webhook: a success clears
// its failure clock, a failure starts it unless it runs. It runs only while
// the failures are one stretch: a failure after no attempt since
// staleBefore starts it again, so failures days apart never add up. A
// failure turns the webhook off, for offReason, when the clock started
// before disableBefore, and reports true only to the one update that did.
func (r *repository) RecordWebhookAttempt(ctx context.Context, id int64, at time.Time, ok bool, disableBefore, staleBefore time.Time, offReason string) (bool, error) {
	db := r.conn(ctx)
	if ok {
		return false, db.Model(&model.Webhook{}).Where("id = ?", id).Updates(map[string]any{
			"last_delivery_at": at, "last_status": model.WebhookDeliverySucceeded, "failing_since": nil,
		}).Error
	}
	// An UPDATE reads every column as it was before it: last_delivery_at
	// here is the previous attempt's.
	err := db.Model(&model.Webhook{}).Where("id = ?", id).Updates(map[string]any{
		"last_delivery_at": at, "last_status": model.WebhookDeliveryFailed,
		"failing_since": gorm.Expr("CASE WHEN failing_since IS NULL OR last_delivery_at IS NULL OR last_delivery_at < ? THEN ? ELSE failing_since END", staleBefore, at),
	}).Error
	if err != nil {
		return false, err
	}
	res := db.Model(&model.Webhook{}).
		Where("id = ? AND enabled = ? AND failing_since <= ?", id, true, disableBefore).
		Updates(map[string]any{"enabled": false, "disabled_reason": offReason})
	return res.RowsAffected > 0, res.Error
}

// CreateWebhookDeliveries stores deliveries. One stored already stays as it
// is: the database may have kept an insert whose answer was lost.
func (r *repository) CreateWebhookDeliveries(ctx context.Context, ds []model.WebhookDelivery) error {
	if len(ds) == 0 {
		return nil
	}
	return r.conn(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&ds).Error
}

// SetWebhookDeliveryStatus writes a delivery's status, and deletes its
// message when it is done: no attempt is left to send it.
func (r *repository) SetWebhookDeliveryStatus(ctx context.Context, id int64, status int16, done bool) error {
	set := map[string]any{"status": status}
	if done {
		set["payload"] = nil
	}
	return r.conn(ctx).Model(&model.WebhookDelivery{}).Where("id = ?", id).Updates(set).Error
}

// WebhookDeliveryPayload returns a delivery's message: none when it is done,
// or gone with its webhook.
func (r *repository) WebhookDeliveryPayload(ctx context.Context, id int64) ([]byte, error) {
	var d model.WebhookDelivery
	err := r.conn(ctx).Select("payload").Where("id = ?", id).Limit(1).Find(&d).Error
	return d.Payload, err
}

// ListWebhookDeliveries returns a page of a webhook's log, newest first,
// before beforeID when it is not 0, without the messages.
func (r *repository) ListWebhookDeliveries(ctx context.Context, webhookID, beforeID int64, limit int) ([]model.WebhookDelivery, error) {
	q := r.conn(ctx).Omit("payload").Where("webhook_id = ?", webhookID)
	if beforeID != 0 {
		q = q.Where("id < ?", beforeID)
	}
	var ds []model.WebhookDelivery
	err := q.Order("id desc").Limit(limit).Find(&ds).Error
	return ds, err
}

// DeleteWebhookDeliveriesBefore deletes the deliveries made before a time.
func (r *repository) DeleteWebhookDeliveriesBefore(ctx context.Context, before time.Time) error {
	return r.conn(ctx).Where("created_at < ?", before).Delete(&model.WebhookDelivery{}).Error
}

// HasWebhookDelivery reports whether a delivery is still in a webhook's log.
func (r *repository) HasWebhookDelivery(ctx context.Context, id int64) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&model.WebhookDelivery{}).Where("id = ?", id).Count(&n).Error
	return n > 0, err
}

// QuietWorkspaces lists the workspaces whose webhooks have all had no
// delivery since a time, and have none waiting to be sent, however old, for
// the sweep to check whether each is gone: one still being retried needs its
// webhook.
func (r *repository) QuietWorkspaces(ctx context.Context, quietSince time.Time) ([]int64, error) {
	pending := r.conn(ctx).Model(&model.WebhookDelivery{}).Select("1").
		Where("addon_webhook_webhook_deliveries.webhook_id = addon_webhook_webhooks.id").
		// A delivery keeps its message until it is done.
		Where("addon_webhook_webhook_deliveries.created_at >= ? OR length(addon_webhook_webhook_deliveries.payload) > 0", quietSince)
	var all, busy []int64
	if err := r.conn(ctx).Model(&model.Webhook{}).Distinct().Pluck("workspace_id", &all).Error; err != nil {
		return nil, err
	}
	if err := r.conn(ctx).Model(&model.Webhook{}).Where("EXISTS (?)", pending).Distinct().Pluck("workspace_id", &busy).Error; err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(all))
	for _, id := range all {
		if !slices.Contains(busy, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// DeleteWorkspaceWebhooks removes a workspace's webhooks, with their logs:
// for a workspace that is gone. Its delete leaves them, so they are sent the
// workspace.deleted event.
func (r *repository) DeleteWorkspaceWebhooks(ctx context.Context, workspaceID int64) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		return deleteWebhooks(tx, "workspace_id = ?", workspaceID)
	})
}

// DeleteAccountWebhooks removes a deleted or emptied account's webhooks, with
// their logs, in tx. Nothing waits for their workspace.deleted event: the
// person's data goes nowhere any more. A delivery whose webhook is gone goes
// too: an event under way may log one just behind the delete. After a
// deletion this runs again; after an emptying the worker drops its message,
// and the sweep the row.
func DeleteAccountWebhooks(tx *gorm.DB, userID int64) error {
	if err := deleteWebhooks(tx, "user_id = ?", userID); err != nil {
		return err
	}
	return tx.Where("NOT EXISTS (SELECT 1 FROM addon_webhook_webhooks WHERE addon_webhook_webhooks.id = addon_webhook_webhook_deliveries.webhook_id)").
		Delete(&model.WebhookDelivery{}).Error
}

// DeleteAccountWebhooks is the function of this name, in the repository's own
// connection.
func (r *repository) DeleteAccountWebhooks(ctx context.Context, userID int64) error {
	return DeleteAccountWebhooks(r.conn(ctx), userID)
}

// deleteWebhooks deletes the webhooks whose column is id, their logs first.
func deleteWebhooks(tx *gorm.DB, where string, id int64) error {
	ids := tx.Model(&model.Webhook{}).Select("id").Where(where, id)
	if err := tx.Where("webhook_id IN (?)", ids).Delete(&model.WebhookDelivery{}).Error; err != nil {
		return err
	}
	return tx.Where(where, id).Delete(&model.Webhook{}).Error
}
