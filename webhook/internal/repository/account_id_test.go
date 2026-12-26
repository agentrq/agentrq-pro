// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

const was, now = int64(482467435371298900), int64(1)

func messageOf(user int64, text string) string {
	return `{"type":"message.created","data":{"message":{"id":"x","userId":"` + monoflake.ID(user).String() + `","text":"` + text + `"}}}`
}

// Every message still waiting names its writer by the new id, over more
// than one batch of them; the rest of it, and every other message, stays.
func TestMoveAccountID(t *testing.T) {
	db, _ := webhookRepo(t)
	w := testWebhook(1, 100)
	w.UserID = was
	if err := db.Create(&w).Error; err != nil {
		t.Fatal(err)
	}
	quoted := `it says \"userId\":\"` + monoflake.ID(was).String() + `\"`
	want := map[int64]string{}
	add := func(id int64, payload, after string) {
		d := testDelivery(id, 1, 0, time.Now())
		if payload != "" {
			d.Payload = []byte(payload)
		}
		if err := db.Create(&d).Error; err != nil {
			t.Fatal(err)
		}
		want[id] = after
	}
	for id := int64(1); id <= 2*waitingBatch; id++ {
		add(id, messageOf(was, quoted), messageOf(now, quoted))
	}
	for i, same := range []string{"", "not JSON", messageOf(7, quoted), `{"data":{"task":{"userId":"` + monoflake.ID(was).String() + `"}}}`} {
		add(int64(1000+i), same, same)
	}
	for range 2 {
		if err := db.Transaction(func(tx *gorm.DB) error { return MoveAccountID(tx, was, now) }); err != nil {
			t.Fatal(err)
		}
		var ds []model.WebhookDelivery
		if err := db.Find(&ds).Error; err != nil || len(ds) != len(want) {
			t.Fatalf("%d deliveries, %v", len(ds), err)
		}
		for _, d := range ds {
			if string(d.Payload) != want[d.ID] {
				t.Errorf("delivery %d waits with %s, want %s", d.ID, d.Payload, want[d.ID])
			}
		}
		if err := db.First(&w, 1).Error; err != nil || w.UserID != now {
			t.Errorf("the webhook is %d's, %v", w.UserID, err)
		}
	}
}

// A message another instance sent, and so deleted, once it was read here
// stays deleted.
func TestMoveAccountIDLeavesASentMessageDeleted(t *testing.T) {
	db, _ := webhookRepo(t)
	d := testDelivery(1, 1, 0, time.Now())
	d.Payload = []byte(messageOf(was, "hi"))
	if err := errors.Join(db.Create(&d).Error, db.Callback().Query().After("gorm:query").Register("test:sent", func(tx *gorm.DB) {
		if _, err := tx.Statement.ConnPool.ExecContext(tx.Statement.Context, "UPDATE addon_webhook_webhook_deliveries SET payload = NULL"); err != nil {
			_ = tx.AddError(err)
		}
	})); err != nil {
		t.Fatal(err)
	}
	if err := MoveAccountID(db, was, now); err != nil {
		t.Fatal(err)
	}
	var kept int64
	if err := db.Model(&model.WebhookDelivery{}).Where("payload IS NOT NULL").Count(&kept).Error; err != nil || kept != 0 {
		t.Errorf("%d sent messages are kept again, %v", kept, err)
	}
}

// A message that cannot be read or written fails the move.
func TestMoveAccountIDFails(t *testing.T) {
	down := errors.New("database unavailable")
	fail := webhookFailOn("addon_webhook_webhook_deliveries", down)
	for name, on := range map[string]func(db *gorm.DB) error{
		"reading": func(db *gorm.DB) error { return db.Callback().Query().Before("gorm:query").Register("test:q", fail) },
		"writing": func(db *gorm.DB) error { return db.Callback().Update().Before("gorm:update").Register("test:u", fail) },
	} {
		db, _ := webhookRepo(t)
		d := testDelivery(1, 1, 0, time.Now())
		d.Payload = []byte(messageOf(was, "hi"))
		if err := errors.Join(db.Create(&d).Error, on(db)); err != nil {
			t.Fatal(err)
		}
		if err := MoveAccountID(db, was, now); !errors.Is(err, down) {
			t.Errorf("%s gave %v", name, err)
		}
	}
}
