// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

// The first plans are made once, all or none: a plan that an admin deleted or
// changed stays so at the next start.
func TestFirstPlans(t *testing.T) {
	w := start(t)
	names := func() (out []string) {
		must(t, w.db.Model(&model.Plan{}).Order("id").Pluck("name", &out).Error)
		return out
	}
	w.repo.fails = "CreatePlan Pro"
	if err := w.firstPlans(ctx); !errors.Is(err, down) || len(names()) != 0 {
		t.Errorf("stopped in the middle: %v, with %v", err, names())
	}
	w.repo.fails = ""
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := w.firstPlans(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := names(); !slices.Equal(got, []string{"Free", "Pro"}) {
		t.Errorf("made %v", got)
	}
	// Neither can be bought: Free never, and Pro not before an admin says so.
	var sold int64
	if must(t, w.db.Model(&model.Plan{}).Where("state = ?", model.PlanOnSale).Count(&sold).Error); sold != 0 {
		t.Errorf("%d are on sale", sold)
	}
	must(t, w.db.Delete(&model.Plan{}, 2).Error, w.db.Model(&model.Plan{}).Where("id = 1").Update("name", "Starter").Error, w.firstPlans(ctx))
	if got := names(); !slices.Equal(got, []string{"Starter"}) {
		t.Errorf("a later start has %v", got)
	}
}
