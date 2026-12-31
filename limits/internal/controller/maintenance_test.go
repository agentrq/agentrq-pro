// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// In maintenance no task is deleted; after it, those that are due are.
func TestMaintenanceHoldsTheDeletions(t *testing.T) {
	o := newOld()
	ctx, cancel := context.WithCancel(t.Context())
	paused, over := addontest.Maintenance(ctx)
	d := o.data()
	ended := make(chan struct{})
	go func() { defer close(ended); d.Run(paused) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-ended
	if len(o.ops) != 0 {
		t.Errorf("in maintenance it did %v", o.ops)
	}
	over()

	paused, over = addontest.Maintenance(t.Context())
	over()
	ctx, cancel = context.WithCancel(paused)
	ended = make(chan struct{})
	go func() { defer close(ended); o.data().Run(ctx) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	<-ended
	if len(o.ops) == 0 {
		t.Error("after it nothing was deleted")
	}
}
