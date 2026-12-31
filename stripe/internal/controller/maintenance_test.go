// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// In maintenance Stripe is not asked and nobody is written to; after it, both
// go on.
func TestMaintenanceHoldsTheRounds(t *testing.T) {
	w := onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	w.organizations(t, 2)
	w.customer(t, 2, "cus_2", model.StatusFree)
	w.stripe.Hold("cus_2", sub("active"))
	mails := len(w.mails)
	var anew time.Time
	stopping := addontest.Stopping(ctx)
	w.keepUp(stopping)
	w.see(stopping, &anew)
	if w.status(t, 2) == entity.StatusActive || len(w.mails) != mails || !anew.IsZero() {
		t.Errorf("in maintenance: status %v, mails %q", w.status(t, 2), w.mails)
	}
	w.keepUp(ctx)
	w.see(ctx, &anew)
	if w.status(t, 2) != entity.StatusActive || len(w.mails) == mails || anew.IsZero() {
		t.Errorf("after it: status %v, mails %q", w.status(t, 2), w.mails)
	}
}
