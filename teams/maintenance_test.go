// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// In maintenance the worker neither counts invitations nor deletes files.
func TestMaintenanceHoldsTheSweeps(t *testing.T) {
	db := teamDB(t)
	w, _ := startWorker(db, func(time.Time) []addon.WorkspaceIDReset { return nil }, time.Now())
	files := &purgedFiles{}
	w.h.Files = files
	if err := db.Create(&teammodel.DeletedFile{StorageID: "t-1"}).Error; err != nil {
		t.Fatal(err)
	}
	c := &sweepCounter{}
	for _, stopping := range []bool{true, false} {
		ctx := t.Context()
		if stopping {
			ctx = addontest.Stopping(ctx)
		}
		countExpired(ctx, c)
		if err := w.purge(ctx); err != nil {
			t.Fatal(err)
		}
		if held := c.runs.Load() == 0 && len(files.deleted()) == 0; held != stopping {
			t.Errorf("in maintenance %v: counted %d times, deleted %v", stopping, c.runs.Load(), files.deleted())
		}
	}
	if !slices.Equal(files.deleted(), []string{"t-1"}) {
		t.Errorf("deleted %v", files.deleted())
	}
}
