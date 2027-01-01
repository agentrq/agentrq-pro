// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package repository reads and writes the webhooks and their logs.
package repository

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// Repository reads and writes the webhooks and their logs.
type Repository interface {
	// Transaction runs steps in one transaction, on a repository of it.
	Transaction(ctx context.Context, steps func(Repository) error) error
	CreateWebhook(ctx context.Context, w model.Webhook) error
	CountWebhooks(ctx context.Context, workspaceID int64) (int64, error)
	GetWebhook(ctx context.Context, id, workspaceID int64) (model.Webhook, error)
	GetWebhookByID(ctx context.Context, id int64) (model.Webhook, error)
	ListWebhooks(ctx context.Context, workspaceID int64) ([]model.Webhook, error)
	// UpdateWebhook and RotateWebhookSecret change a webhook only as it was
	// read, and return ErrConflict otherwise.
	UpdateWebhook(ctx context.Context, id, workspaceID int64, ch model.WebhookChange) error
	RotateWebhookSecret(ctx context.Context, id, workspaceID int64, from, to string, until, at time.Time) error
	DeleteWebhook(ctx context.Context, id, workspaceID int64) error
	// RecordWebhookAttempt notes an attempt's outcome on its webhook, and
	// reports whether a failure turned it off, for offReason: once, however
	// many instances fail it at the same time.
	RecordWebhookAttempt(ctx context.Context, id int64, at time.Time, ok bool, disableBefore, staleBefore time.Time, offReason string) (bool, error)
	CreateWebhookDeliveries(ctx context.Context, ds []model.WebhookDelivery) error
	SetWebhookDeliveryStatus(ctx context.Context, id int64, status int16, done bool) error
	WebhookDeliveryPayload(ctx context.Context, id int64) ([]byte, error)
	ListWebhookDeliveries(ctx context.Context, webhookID, beforeID int64, limit int) ([]model.WebhookDelivery, error)
	DeleteWebhookDeliveriesBefore(ctx context.Context, before time.Time) error
	HasWebhookDelivery(ctx context.Context, id int64) (bool, error)
	QuietWorkspaces(ctx context.Context, quietSince time.Time) ([]int64, error)
	DeleteWorkspaceWebhooks(ctx context.Context, workspaceID int64) error
	// WebhookWorkspaces lists the workspaces that have a webhook.
	WebhookWorkspaces(ctx context.Context) ([]int64, error)
	MoveWorkspaceWebhooks(ctx context.Context, oldID, newID int64) error
	// SaveWorkspaceOwner gives a workspace's webhooks to the account userID.
	SaveWorkspaceOwner(ctx context.Context, workspaceID, userID int64) error
	// SaveAccountID moves an account's webhooks, and the account in the
	// messages waiting, to its new id.
	SaveAccountID(ctx context.Context, oldID, newID int64) error
	// DeleteAccountWebhooks deletes an account's webhooks, with their logs.
	DeleteAccountWebhooks(ctx context.Context, userID int64) error
	AccountWebhooks(ctx context.Context, accountID int64) ([]model.Webhook, error)
	OwnWorkspaces(ctx context.Context, accountID int64) ([]model.OwnWorkspace, error)
}

// repository works on the server's database, in the transaction ctx carries.
type repository struct {
	db func(ctx context.Context) *gorm.DB
}

// New is a Repository on db, the server's database, in the transaction ctx
// carries if any.
func New(db func(ctx context.Context) *gorm.DB) Repository { return &repository{db: db} }

// In is a Repository in tx, a transaction of the server's, and the context it
// runs in.
func In(tx *gorm.DB) (context.Context, Repository) {
	return tx.Statement.Context, New(func(context.Context) *gorm.DB { return tx })
}

func (r *repository) Transaction(ctx context.Context, steps func(Repository) error) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		_, in := In(tx)
		return steps(in)
	})
}

func (r *repository) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }
