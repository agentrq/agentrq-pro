// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// The workspace oldWS of account 1 is reset to newWS.
const oldWS, newWS = int64(482467435371298900), int64(482467435371298901)

func b62(id int64) string { return monoflake.ID(id).String() }

// messageOf is a message of a task's in the workspace, whose title quotes
// the old id.
func messageOf(workspace, fork int64) string {
	return fmt.Sprintf(`{"type":"task.created","data":{"forkId":%q,"task":{"title":"in \"%s\" & /w-%s/","workspaceId":%q},"workspaceId":%q}}`,
		b62(fork), b62(oldWS), b62(oldWS), b62(fork), b62(workspace))
}

func waiting(id, webhookID int64, payload string) model.WebhookDelivery {
	d := testDelivery(id, webhookID, model.WebhookDeliveryNotSent, time.Now())
	d.Payload = []byte(payload)
	return d
}

// A reset moves the workspace's webhooks, and the id in every message that
// waits at the account's, over more than one batch. A text that quotes the
// id, a message already sent and everyone else's stay as they are.
func TestMoveWorkspaceID(t *testing.T) {
	const parent, other = int64(20), int64(30)
	db, _ := webhookRepo(t)
	theirs := testWebhook(4, other)
	theirs.UserID = 2
	for _, w := range []model.Webhook{testWebhook(1, oldWS), testWebhook(2, oldWS), testWebhook(3, parent), theirs} {
		if err := db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
	}
	want := map[int64]string{}
	add := func(d model.WebhookDelivery, after string) {
		t.Helper()
		if err := db.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
		want[d.ID] = after
	}
	for id := int64(1); id <= 2*waitingBatch; id++ {
		add(waiting(id, 1+id%2, messageOf(oldWS, 7)), messageOf(newWS, 7))
	}
	add(waiting(1001, 3, messageOf(parent, oldWS)), messageOf(parent, newWS)) // from the parent's fork, reset
	add(waiting(1002, 3, messageOf(parent, 7)), messageOf(parent, 7))
	add(waiting(1003, 4, messageOf(oldWS, 7)), messageOf(oldWS, 7))
	add(testDelivery(1004, 1, 200, time.Now()), "")

	for _, again := range []bool{false, true} {
		if err := db.Transaction(func(tx *gorm.DB) error { return MoveWorkspaceID(tx, 1, oldWS, newWS) }); err != nil {
			t.Fatal(err)
		}
		for id, workspace := range map[int64]int64{1: newWS, 2: newWS, 3: parent, 4: other} {
			var w model.Webhook
			if err := db.First(&w, id).Error; err != nil || w.WorkspaceID != workspace {
				t.Errorf("again %v: webhook %d is of workspace %d (%v), want %d", again, id, w.WorkspaceID, err, workspace)
			}
		}
		var ds []model.WebhookDelivery
		if err := db.Find(&ds).Error; err != nil || len(ds) != len(want) {
			t.Fatalf("again %v: %d deliveries, %v", again, len(ds), err)
		}
		for _, d := range ds {
			if string(d.Payload) != want[d.ID] {
				t.Errorf("again %v: delivery %d waits with %s, want %s", again, d.ID, d.Payload, want[d.ID])
			}
		}
	}
}

// A message another instance sent, and so deleted, once it was read here
// stays deleted.
func TestMoveWorkspaceIDLeavesASentMessageDeleted(t *testing.T) {
	db, _ := webhookRepo(t)
	w, d := testWebhook(1, oldWS), waiting(1, 1, messageOf(oldWS, 7))
	if err := errors.Join(db.Create(&w).Error, db.Create(&d).Error, db.Callback().Query().After("gorm:query").Register("test:sent", func(tx *gorm.DB) {
		if _, err := tx.Statement.ConnPool.ExecContext(tx.Statement.Context, "UPDATE addon_webhook_webhook_deliveries SET payload = NULL"); err != nil {
			_ = tx.AddError(err)
		}
	})); err != nil {
		t.Fatal(err)
	}
	if err := MoveWorkspaceID(db, 1, oldWS, newWS); err != nil {
		t.Fatal(err)
	}
	var kept int64
	if err := db.Model(&model.WebhookDelivery{}).Where("payload IS NOT NULL").Count(&kept).Error; err != nil || kept != 0 {
		t.Errorf("%d sent messages are kept again, %v", kept, err)
	}
}

// Each statement that fails fails the move, so the reset is rolled back.
func TestMoveWorkspaceIDFails(t *testing.T) {
	down := errors.New("database unavailable")
	webhooks, deliveries := webhookFailOn("addon_webhook_webhooks", down), webhookFailOn("addon_webhook_webhook_deliveries", down)
	for name, on := range map[string]func(db *gorm.DB) error{
		"moving the webhooks": func(db *gorm.DB) error {
			return db.Callback().Update().Before("gorm:update").Register("test:w", webhooks)
		},
		"reading the messages": func(db *gorm.DB) error {
			return db.Callback().Query().Before("gorm:query").Register("test:q", deliveries)
		},
		"writing a message": func(db *gorm.DB) error {
			return db.Callback().Update().Before("gorm:update").Register("test:d", deliveries)
		},
	} {
		db, _ := webhookRepo(t)
		w, d := testWebhook(1, oldWS), waiting(1, 1, messageOf(oldWS, 7))
		if err := errors.Join(db.Create(&w).Error, db.Create(&d).Error, on(db)); err != nil {
			t.Fatal(err)
		}
		if err := MoveWorkspaceID(db, 1, oldWS, newWS); !errors.Is(err, down) {
			t.Errorf("%s gave %v", name, err)
		}
	}
}
