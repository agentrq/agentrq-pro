// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// In maintenance no delivery is sent, as its outcome could not be written; it
// stays held, and is sent once after it.
func TestMaintenanceHoldsTheDeliveries(t *testing.T) {
	f := setup(t)
	rcv := newReceiver(t, 204)
	w := f.create(t, rcv.URL, "*")
	d, err := f.c.Test(t.Context(), owner, wsID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	j, _ := f.pop(t, 0)
	if !f.c.held.hold(j) {
		t.Fatal("not held")
	}
	held := func() int {
		t.Helper()
		files, err := os.ReadDir(f.c.held.dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(files)
	}

	f.c.toLane(addontest.Stopping(t.Context()), j)
	f.c.wg.Wait()
	if rcv.count() != 0 || held() != 1 {
		t.Errorf("as the server stops: sent %d, held %d", rcv.count(), held())
	}

	paused, over := addontest.Maintenance(t.Context())
	f.c.toLane(paused, j)
	time.Sleep(20 * time.Millisecond)
	if rcv.count() != 0 || held() != 1 {
		t.Errorf("in maintenance: sent %d, held %d", rcv.count(), held())
	}
	over()
	f.c.wg.Wait()
	if rcv.count() != 1 || held() != 0 || f.delivery(t, d.ID).Status != 204 {
		t.Errorf("after it: sent %d, held %d, status %d", rcv.count(), held(), f.delivery(t, d.ID).Status)
	}
}

// A sender that waits for its turn as the server stops leaves the delivery
// held, and its round ended.
func TestASenderWithNoTurnEndsItsRound(t *testing.T) {
	f := setup(t)
	rcv := newReceiver(t, 204)
	w := f.create(t, rcv.URL, "*")
	if _, err := f.c.Test(t.Context(), owner, wsID, w.ID); err != nil {
		t.Fatal(err)
	}
	j, _ := f.pop(t, 0)
	for range cap(f.c.sends) {
		f.c.sends <- struct{}{}
	}
	ctx, cancel := context.WithCancel(t.Context())
	f.c.toLane(ctx, j)
	time.Sleep(20 * time.Millisecond)
	cancel()
	f.c.wg.Wait()
	if rcv.count() != 0 {
		t.Errorf("sent %d", rcv.count())
	}
}

// The sweep deletes nothing as the server stops in maintenance.
func TestMaintenanceHoldsTheSweep(t *testing.T) {
	f := setup(t)
	w := f.create(t, "https://x.io", "*")
	d, err := f.c.Test(t.Context(), owner, wsID, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.clock.add(deliveryRetention + time.Hour)
	kept := func() (n int64) {
		f.repo.db.Model(&model.WebhookDelivery{}).Where("id = ?", d.ID).Count(&n)
		return n
	}
	f.c.sweepOnce(addontest.Stopping(t.Context()))
	if kept() != 1 {
		t.Error("deleted in maintenance")
	}
	f.c.sweepOnce(t.Context())
	if kept() != 0 {
		t.Error("not deleted after it")
	}
}
