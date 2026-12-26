// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// A reset moves the workspace's webhooks and no other's, in the hook and in
// the catch-up, which goes to the last id. Again it changes nothing.
func TestMoveWorkspaceID(t *testing.T) {
	db, _ := webhookRepo(t)
	for id, workspace := range map[int64]int64{1: 100, 2: 100, 3: 200} {
		w := testWebhook(id, workspace)
		if err := db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
	}
	resets := []addon.WorkspaceIDReset{{OldID: 100, NewID: 101}, {OldID: 101, NewID: 102}, {OldID: 102, NewID: 103}}
	for _, c := range []struct {
		name string
		move func(tx *gorm.DB) error
		want int64
	}{
		{"the hook", func(tx *gorm.DB) error { return MoveWorkspaceID(tx, 10, 100, 101) }, 101},
		{"the hook again", func(tx *gorm.DB) error { return MoveWorkspaceID(tx, 10, 100, 101) }, 101},
		{"the catch-up", func(tx *gorm.DB) error { return MoveWorkspaceIDs(tx, resets) }, 103},
		{"the catch-up again", func(tx *gorm.DB) error { return MoveWorkspaceIDs(tx, resets) }, 103},
	} {
		if err := db.Transaction(c.move); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for id, want := range map[int64]int64{1: c.want, 2: c.want, 3: 200} {
			var w model.Webhook
			if err := db.First(&w, id).Error; err != nil || w.WorkspaceID != want {
				t.Errorf("%s: webhook %d is of workspace %d (%v), want %d", c.name, id, w.WorkspaceID, err, want)
			}
		}
	}
	if err := db.Migrator().DropTable(&model.Webhook{}); err != nil {
		t.Fatal(err)
	}
	if MoveWorkspaceID(db, 10, 100, 101) == nil || MoveWorkspaceIDs(db, resets) == nil {
		t.Error("moved the webhooks of a table that is not there")
	}
}
