// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

func (b *broken) SaveEmptying(ctx context.Context, claim model.Subscription, readings int64, at time.Time) (bool, error) {
	if err := b.fail("SaveEmptying"); err != nil {
		return false, err
	}
	return b.Repository.SaveEmptying(ctx, claim, readings, at)
}

// shared is dying, where 111 is a second person's account in organization 1,
// 112 that of somebody who is out of it, and 20 that of one in organization 2.
func shared(t *testing.T) *world {
	t.Helper()
	w := dying(t)
	w.member(t, 1, 11, 2)
	w.organizations(t, 2)
	w.member(t, 2, 20, 1)
	must(t, w.db.Exec("INSERT INTO addon_authn_frozen (id, created_at, organization_id, user_id) VALUES (112, ?, 1, 12)", now).Error)
	return w
}

// Every account of the organization is emptied, the founder's last, and no
// account of another one. What would go is counted over all of them.
func TestEveryAccountIsEmptied(t *testing.T) {
	w := shared(t)
	if got, err := w.CanceledContents(ctx, 1); err != nil || got.Workspaces != 10+111+112 || got.Tasks != 6 {
		t.Errorf("what would go: %+v, %v", got, err)
	}
	// While it goes no plan is sold, which would leave some accounts emptied.
	var while []error
	w.emptying = func() {
		row, err := w.repo.Repository.GetByOrganization(ctx, 1)
		must(t, err)
		while = append(while, w.beingDeleted(ctx, mapper.SubscriptionToEntity(row)))
	}
	w.told(t, theDay)
	got := slices.Clone(w.emptied)
	if len(got) != 3 || got[2] != 10 || w.deletedAt(t).IsZero() {
		t.Fatalf("emptied %v at %v", got, w.deletedAt(t))
	}
	if slices.Sort(got); !slices.Equal(got, []int64{10, 111, 112}) {
		t.Errorf("emptied %v", got)
	}
	for _, err := range while {
		if !errors.Is(err, entity.ErrDeleting) {
			t.Errorf("while it goes: %v", err)
		}
	}
}

// What stops the deletion in between leaves the rest for another time, when it
// is finished, and until then no plan is sold.
func TestADeletionThatStopsBetweenAccounts(t *testing.T) {
	for name, c := range map[string]struct {
		second  func(w *world)
		emptied int
		done    bool
	}{
		// A look at the Billing page, a webhook or a checkout that is refused.
		"somebody reads the subscription": {second: func(w *world) {
			must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET readings = readings + 1").Error)
		}, emptied: 3, done: true},
		"it cannot be written": {second: func(w *world) { w.repo.fails = "SaveEmptying" }, emptied: 1},
		"an account is gone":   {second: func(w *world) { w.unemptied = addon.ErrNotFound }, emptied: 2, done: true},
	} {
		w := shared(t)
		n := 0
		w.emptying = func() {
			if n++; n == 2 {
				c.second(w)
			} else {
				w.unemptied = nil
			}
		}
		w.told(t, theDay)
		w.repo.fails = ""
		if len(w.emptied) != c.emptied || w.deletedAt(t).IsZero() == c.done {
			t.Errorf("%s: emptied %v at %v", name, w.emptied, w.deletedAt(t))
		}
		if c.done {
			if _, err := w.canSubscribe(ctx, 1, checkout{}); err != nil {
				t.Errorf("%s: once it is deleted: %v", name, err)
			}
			continue
		}
		// One account is gone: no plan is sold until the others are too, also
		// long after the claim.
		w.at = now.Add(theDay + 2*later)
		if _, err := w.canSubscribe(ctx, 1, checkout{}); !errors.Is(err, entity.ErrDeleting) {
			t.Errorf("%s: a plan in between: %v", name, err)
		}
		w.Deletes = false
		if _, err := w.canSubscribe(ctx, 1, checkout{}); err != nil {
			t.Errorf("%s: on a server that deletes nothing: %v", name, err)
		}
		w.Deletes, w.emptying, w.emptied = true, nil, nil
		w.told(t, theDay+2*later)
		row, err := w.repo.Repository.GetByOrganization(ctx, 1)
		must(t, err)
		if len(w.emptied) != 3 || w.deletedAt(t).IsZero() || row.CanceledEmptiedAt != nil {
			t.Errorf("%s: finished: emptied %v at %v, %+v", name, w.emptied, w.deletedAt(t), row.CanceledEmptiedAt)
		}
	}
}

// A claim holds up a new plan only while it can last, and only where there are
// several accounts to leave half done.
func TestNoPlanIsSoldWhileTheDataGoes(t *testing.T) {
	w := canceled(t, true)
	deleting := func(ago time.Duration) {
		at := w.at.Add(-ago)
		must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumn("canceled_deleting_at", at).Error)
	}
	asks := func(why string, want error) {
		t.Helper()
		if _, err := w.canSubscribe(ctx, 1, checkout{}); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", why, err, want)
		}
	}
	deleting(0)
	asks("of one account", nil)
	w.member(t, 1, 11, 2)
	asks("of two", entity.ErrDeleting)
	w.repo.fails = "ListAccountsIn"
	asks("that cannot be counted", down)
	w.repo.fails = ""
	deleting(later)
	asks("of a claim that is over", nil)
}

// A member is in an organization and no admin of it, whichever their account.
func TestIsMember(t *testing.T) {
	w := start(t)
	w.organizations(t, 1)
	w.member(t, 1, 10, 1)
	w.member(t, 1, 11, 2)
	for account, want := range map[int64]bool{10: false, 111: true, 999: false} {
		if got, err := IsMember(ctx, w.repo, account); err != nil || got != want {
			t.Errorf("%d: %v, %v", account, got, err)
		}
	}
	for _, call := range []string{"OrganizationOf", "ListAdmins"} {
		w.repo.fails = call
		if got, err := IsMember(ctx, w.repo, 111); !errors.Is(err, down) || got {
			t.Errorf("%s: %v, %v", call, got, err)
		}
	}
}

// Who root's organization is, is read for the Billing page.
func TestBillingWithoutTheFounder(t *testing.T) {
	w := canceled(t, true)
	w.repo.fails = "AccountOf"
	if _, err := w.Billing(ctx, entity.Buyer{UserID: 10, AccountID: 10}); !errors.Is(err, down) {
		t.Errorf("billing: %v", err)
	}
}
