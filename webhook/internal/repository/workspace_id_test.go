// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// A reset moves the workspace's webhooks and no other's, and leaves the time
// each was changed; again, it changes nothing.
func TestMoveWorkspaceID(t *testing.T) {
	db, _ := webhookRepo(t)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for id, workspace := range map[int64]int64{1: 100, 2: 100, 3: 200} {
		w := testWebhook(id, workspace)
		w.UpdatedAt = at
		if err := db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, again := range []bool{false, true} {
		if err := db.Transaction(func(tx *gorm.DB) error { return MoveWorkspaceID(tx, 1, 100, 101) }); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[int64]int64{1: 101, 2: 101, 3: 200} {
			var w model.Webhook
			if err := db.First(&w, id).Error; err != nil || w.WorkspaceID != want || !w.UpdatedAt.Equal(at) {
				t.Errorf("again %v: webhook %d is of workspace %d, changed %v (%v), want %d", again, id, w.WorkspaceID, w.UpdatedAt, err, want)
			}
		}
	}
	down := errors.New("database unavailable")
	_ = db.Callback().Update().Before("gorm:update").Register("fail", webhookFailOn("addon_webhook_webhooks", down))
	if err := MoveWorkspaceID(db, 1, 101, 102); !errors.Is(err, down) {
		t.Errorf("with the update failing = %v", err)
	}
}

// The workspaces with a webhook, each once, and one of them moved where no
// hook ran.
func TestWebhookWorkspaces(t *testing.T) {
	db, repo := webhookRepo(t)
	ctx := context.Background()
	for id, workspace := range map[int64]int64{1: 100, 2: 100, 3: 200} {
		w := testWebhook(id, workspace)
		if err := db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.MoveWorkspaceWebhooks(ctx, 100, 101); err != nil {
		t.Fatal(err)
	}
	ids, err := repo.WebhookWorkspaces(ctx)
	if slices.Sort(ids); err != nil || !slices.Equal(ids, []int64{101, 200}) {
		t.Errorf("workspaces = %v (%v)", ids, err)
	}
}

// Steps that fail leave nothing of what they did.
func TestTransaction(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, r Repository) {
		ctx, undone := context.Background(), errors.New("undone")
		if err := r.CreateWebhook(ctx, testWebhook(1, 100)); err != nil {
			t.Fatal(err)
		}
		for _, fails := range []error{undone, nil} {
			err := r.Transaction(ctx, func(in Repository) error {
				return errors.Join(in.MoveWorkspaceWebhooks(ctx, 100, 101), fails)
			})
			ids, readErr := r.WebhookWorkspaces(ctx)
			want := int64(101)
			if fails != nil {
				want = 100
			}
			if !errors.Is(err, fails) || readErr != nil || !slices.Equal(ids, []int64{want}) {
				t.Errorf("failing with %v = %v, the webhook is in %v (%v)", fails, err, ids, readErr)
			}
		}
	})
}

// A workspace's webhooks become its new account's, and no other's do.
func TestSaveWorkspaceOwner(t *testing.T) {
	db, r := webhookRepo(t)
	for id, workspace := range map[int64]int64{1: 100, 2: 200} {
		w := testWebhook(id, workspace)
		w.UserID = 7
		if err := db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SaveWorkspaceOwner(t.Context(), 100, 8); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]int64{1: 8, 2: 7} {
		var w model.Webhook
		if err := db.First(&w, id).Error; err != nil || w.UserID != want {
			t.Errorf("webhook %d is %d's (%v), want %d's", id, w.UserID, err, want)
		}
	}
}
