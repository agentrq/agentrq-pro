// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// Nothing is deleted in maintenance, however long the date has passed, and
// after it whoever could not choose a plan meanwhile is warned again first.
func TestNothingIsDeletedInMaintenance(t *testing.T) {
	w := lastDay(t, 1)
	w.at = thenGone.Add(-time.Minute)
	must(t, w.seen(ctx))
	w.at, w.mails = thenGone.Add(2*day), nil
	anew := w.at.Add(day)
	paused, over := addontest.Maintenance(ctx)
	done := make(chan struct{})
	go func() { defer close(done); w.see(paused, &anew) }()
	select {
	case <-done:
		t.Fatal("it did not wait for the end of maintenance")
	case <-time.After(50 * time.Millisecond):
	}
	over()
	<-done
	if w.gone(t, 1) || len(w.emptied) != 0 {
		t.Errorf("deleted at once: %v", w.emptied)
	}
	if len(w.mails) != 1 {
		t.Errorf("warned again: %q", w.mails)
	}
	at := w.row(t, 1).CanceledDeletesAt
	if at == nil || at.Before(thenGone.Add(2*day+warnsAhead)) {
		t.Fatalf("the new date is %v", at)
	}
	w.at = *at
	must(t, w.repo.SaveSeen(ctx, entity.PlanFree, w.at)) // it ran all the while
	w.see(ctx, &anew)
	if !w.gone(t, 1) {
		t.Error("it is never deleted")
	}
}

// Maintenance that holds the emails of Free for hours, in the middle of them,
// takes no time from those whose data is due by the end of it. For days, the
// date would be a day late, which has them warned again anyway.
func TestMaintenanceInTheMiddleOfTheEmails(t *testing.T) {
	w := lastDay(t, 1)
	w.organizations(t, 2)
	w.customer(t, 2, "", model.StatusFree)
	w.end(t, entity.EndFree{EndsAt: thenGone.Add(60 * day)})
	w.at, w.mails = thenGone.Add(-time.Minute), nil
	must(t, w.seen(ctx))
	w.repo.telling = func() { w.at, w.repo.telling = thenGone.Add(5*time.Hour), nil }
	anew := thenGone.Add(9 * day)
	w.see(ctx, &anew)
	if w.repo.telling != nil {
		t.Fatal("no email was sent, so nothing was held")
	}
	if w.gone(t, 1) || len(w.emptied) != 0 {
		t.Errorf("deleted without the time that maintenance took: %v", w.emptied)
	}
}

// What a deleted account bought is ended at once, but not in maintenance: an
// admin can delete one then.
func TestADeletedAccountInMaintenance(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.delete(t)
	deleted := make(chan struct{}, 1)
	w.Deleted = deleted
	signalled := func(ctx context.Context) {
		t.Helper()
		deleted <- struct{}{}
		tick := make(chan time.Time)
		go func() {
			for len(deleted) > 0 {
				time.Sleep(time.Millisecond)
			}
			tick <- now
		}()
		if !w.rest(ctx, tick) {
			t.Fatal("it stopped")
		}
	}
	customer := w.stripe.Customers()[0].ID
	signalled(addontest.Stopping(ctx))
	if got := w.stripe.Held(customer); len(got) == 0 || got[0].Status == "canceled" {
		t.Errorf("ended in maintenance: %+v", got)
	}
	signalled(ctx)
	if got := w.stripe.Held(customer); len(got) != 0 && got[0].Status != "canceled" {
		t.Errorf("not ended after it: %+v", got)
	}
}
