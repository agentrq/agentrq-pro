// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// In maintenance no deleted organization's account is emptied; after it, each
// that is left is.
func TestMaintenanceHoldsTheEmptying(t *testing.T) {
	emptied := make(chan struct{}, 1)
	f := oneLeft()
	f.toEmpty = []model.Deleted{{OrganizationID: 70, AccountID: 7}}
	d := deletionsOn(f, func(p *DeletionsParams) {
		p.EmptyAccount = func(context.Context, int64, func(repository.Repository) error) error {
			emptied <- struct{}{}
			return nil
		}
	})
	d.(*deletions).pass(addontest.Stopping(t.Context()))
	ctx, cancel := context.WithCancel(t.Context())
	paused, over := addontest.Maintenance(ctx)
	if err := d.Start(paused); err != nil {
		t.Fatal(err)
	}
	select {
	case <-emptied:
		t.Error("emptied in maintenance")
	case <-time.After(20 * time.Millisecond):
	}
	over()
	select {
	case <-emptied:
	case <-time.After(5 * time.Second):
		t.Error("not emptied after it")
	}
	cancel()
	if err := d.Stop(context.Background()); err != nil {
		t.Error(err)
	}
}
