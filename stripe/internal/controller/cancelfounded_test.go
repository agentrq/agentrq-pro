// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
)

const subscriptionsPath, schedulesPath = "/v1/subscriptions/", "/v1/subscription_schedules/"

// founded is what Ada is told of organization 1; the zero one for nothing.
func (w *world) founded(t *testing.T) entity.Founded {
	t.Helper()
	got, err := w.Founded(ctx, ada)
	must(t, err)
	if len(got) == 0 {
		return entity.Founded{}
	}
	got[0].Until = got[0].Until.UTC()
	return got[0]
}

// cancels has Ada cancel what she is shown.
func (w *world) cancels(t *testing.T) (time.Time, error) {
	t.Helper()
	return w.CancelFounded(ctx, ada, 1, w.founded(t).Until)
}

func (w *world) paidFor() time.Time { return time.Unix(w.held().PaidUntil, 0).UTC() }

// It ends with the time paid for, once, however often it is asked for.
func TestCancelInsteadOfDeleting(t *testing.T) {
	for status, trial := range map[string]bool{"active": false, "trialing": true} {
		log := logged(t)
		w := subscribed(t, entity.PeriodMonth)
		w.hold(t, func(s *stripetest.Subscription) { s.Status, s.Trial = status, trial })
		if _, err := w.RefreshBilling(ctx, ada); err != nil {
			t.Fatal(err)
		}
		var counts []addon.Count
		w.Count = func(_ context.Context, n addon.Count) { counts = append(counts, n) }
		want := entity.Founded{OrganizationID: 1, Name: "Person 7’s organization", Standing: entity.StandingRuns, Trial: trial, Until: w.paidFor()}
		if got := w.founded(t); got != want {
			t.Errorf("%s: %+v, want %+v", status, got, want)
		}
		for range 2 {
			until, err := w.CancelFounded(ctx, ada, 1, want.Until)
			if err != nil || !until.Equal(want.Until) {
				t.Errorf("%s: until %v, %v", status, until, err)
			}
		}
		if n := len(w.stripe.Endings()); n != 1 || len(w.stripe.Canceled()) != 0 || w.held().Status != status {
			t.Errorf("%s: asked %d times, %+v", status, n, w.held())
		}
		if n := strings.Count(log.String(), `"action":"`+string(AuditCancel)+`"`); n != 1 || strings.Contains(log.String(), string(AuditTakeBack)) {
			t.Errorf("%s: %d audit lines", status, n)
		}
		if len(counts) != 1 || counts[0] != (addon.Count{Action: ActionCancelFounded, UserID: ada.UserID, Actor: "human"}) {
			t.Errorf("%s: counted %+v", status, counts)
		}
		want.Standing = entity.StandingCanceled
		if got := w.founded(t); got != want {
			t.Errorf("%s, then: %+v", status, got)
		}
		// They took it back on Stripe's page: it can be cancelled again.
		w.hold(t, func(s *stripetest.Subscription) { s.AtPeriodEnd, s.CancelAt = false, 0 })
		if until, err := w.cancels(t); err != nil || !until.Equal(want.Until) || len(w.stripe.Endings()) != 2 {
			t.Errorf("%s, again: %v, %v", status, until, err)
		}
	}
}

func TestStandings(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(s *stripetest.Subscription)
		want entity.Standing
		err  error
	}{
		"late":            {func(s *stripetest.Subscription) { s.Status = "past_due" }, entity.StandingLate, entity.ErrPayFirst},
		"unpaid":          {func(s *stripetest.Subscription) { s.Status = "unpaid" }, entity.StandingLate, entity.ErrPayFirst},
		"late, to end":    {func(s *stripetest.Subscription) { s.Status, s.AtPeriodEnd = "past_due", true }, entity.StandingLate, entity.ErrPayFirst},
		"by hand":         {func(s *stripetest.Subscription) { s.Foreign = true }, entity.StandingByHand, entity.ErrNotOurs},
		"over":            {func(s *stripetest.Subscription) { s.Status, s.Ended = "canceled", now.Unix() }, 0, entity.ErrNoSubscription},
		"a set-up change": {func(s *stripetest.Subscription) { s.Schedule, s.Made, s.Ends = "s_1", 1, "none" }, entity.StandingRuns, entity.ErrNotOurs},
		"a change begun":  {func(s *stripetest.Subscription) { s.Schedule, s.Made, s.Marked = "s_1", now.Unix(), true }, entity.StandingRuns, entity.ErrBusy},
	} {
		w := subscribed(t, entity.PeriodMonth)
		w.hold(t, tc.do)
		_, _ = w.RefreshBilling(ctx, ada)
		if got := w.founded(t); got.Standing != tc.want {
			t.Errorf("%s: %+v", name, got)
		}
		if _, err := w.CancelFounded(ctx, ada, 1, w.paidFor()); !errors.Is(err, tc.err) || len(w.stripe.Endings()) != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Nothing bought, Free, and one in another account of Stripe's.
	w := selling(t)
	if got := w.founded(t); got != (entity.Founded{}) {
		t.Errorf("nothing bought: %+v", got)
	}
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").Update("status", model.StatusFree).Error)
	if got := w.founded(t); got != (entity.Founded{}) {
		t.Errorf("Free: %+v", got)
	}
	w = subscribed(t, entity.PeriodMonth)
	_, _ = w.RefreshBilling(ctx, ada)
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").Update("stripe_account", "acct_other").Error)
	if got := w.founded(t); got.Standing != entity.StandingElsewhere {
		t.Errorf("in another account: %+v", got)
	}
	if _, err := w.CancelFounded(ctx, ada, 1, w.paidFor()); !errors.Is(err, entity.ErrNoSubscription) {
		t.Errorf("in another account: %v", err)
	}
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").Update("status", model.StatusEnded).Error)
	if got := w.founded(t); got != (entity.Founded{}) {
		t.Errorf("over in another account: %+v", got)
	}
}

// An end that was set in Stripe for after the next payment is no reason to pay
// that one: it can still be cancelled for the time that is paid.
func TestOneThatEndsLaterIsCancelled(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	paid := w.paidFor()
	w.hold(t, func(s *stripetest.Subscription) { s.CancelAt = s.PaidUntil + 120*86400 })
	_, _ = w.RefreshBilling(ctx, ada)
	if got := w.founded(t); got.Standing != entity.StandingRuns || !got.Until.Equal(paid) {
		t.Errorf("before: %+v", got)
	}
	if until, err := w.CancelFounded(ctx, ada, 1, paid); err != nil || !until.Equal(paid) || len(w.stripe.Endings()) != 1 {
		t.Errorf("until %v, %v", until, err)
	}
	if got := w.founded(t); got.Standing != entity.StandingCanceled || !got.Until.Equal(paid) {
		t.Errorf("after: %+v", got)
	}
}

// Only whoever founded it can, in whichever organization they are now.
func TestOnlyItsFounderCancels(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.organizations(t, 2, 3)
	w.member(t, 1, 8, 1) // an admin of Ada's beside her
	w.member(t, 2, 9, 1)
	w.member(t, 2, 7, 2) // where she is a member alone
	must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (307, ?, 3, 7, 1, ?)", now, true).Error)
	for _, who := range []entity.Buyer{{UserID: 8, AccountID: 108}, {UserID: 9, AccountID: 9}, {}} {
		if got, err := w.Founded(ctx, who); err != nil || len(got) != 0 {
			t.Errorf("%d is told %+v, %v", who.UserID, got, err)
		}
		if _, err := w.CancelFounded(ctx, who, 1, w.paidFor()); !errors.Is(err, entity.ErrNotFounded) {
			t.Errorf("by %d: %v", who.UserID, err)
		}
	}
	for organization, want := range map[int64]error{2: entity.ErrNotFounded, 99: entity.ErrNotFounded, 3: entity.ErrNotFounded} {
		if _, err := w.CancelFounded(ctx, ada, organization, w.paidFor()); !errors.Is(err, want) {
			t.Errorf("organization %d: %v", organization, err)
		}
	}
	elsewhere := entity.Buyer{UserID: 7, AccountID: 207}
	if got, err := w.Founded(ctx, elsewhere); err != nil || len(got) != 1 {
		t.Errorf("from another organization: %+v, %v", got, err)
	}
	if _, err := w.CancelFounded(ctx, elsewhere, 1, w.paidFor()); err != nil || !w.held().AtPeriodEnd {
		t.Errorf("from another organization: %v", err)
	}
}

// Whether, and when, the data goes is said as this server is set up.
func TestWhatBecomesOfTheData(t *testing.T) {
	for name, tc := range map[string]struct {
		do   func(w *world)
		want int
	}{
		"deleted":         {func(*world) {}, 14},
		"kept":            {func(w *world) { w.Deletes = false }, 0},
		"without email":   {func(w *world) { w.noMail = true }, 0},
		"nothing on sale": {func(w *world) { must(t, w.db.Exec("UPDATE addon_stripe_plans SET state = 0").Error) }, 0},
		"exempted":        {func(w *world) { must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET free_kept = ?", true).Error) }, 0},
	} {
		w := subscribed(t, entity.PeriodMonth)
		w.Deletes = true
		tc.do(w)
		if got := w.founded(t); got.DataDays != tc.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// What waits goes first, and what a change left behind.
func TestCancelWithAChangeWaiting(t *testing.T) {
	for name, tc := range map[string]struct {
		do    func(w *world)
		waits bool
	}{
		"planned": {func(w *world) { w.make(t, pro(5)); w.make(t, pro(1)) }, true},
		"to be paid": {func(w *world) {
			q, err := w.Quote(ctx, ada, pro(5))
			must(t, err)
			w.stripe.Decline(true)
			_, err = w.Change(ctx, ada, pro(5), q)
			must(t, err)
		}, true},
		"left behind": {func(w *world) {
			w.hold(t, func(s *stripetest.Subscription) { s.Schedule, s.Made, s.Marked = "s_1", 1, true })
			_, _ = w.RefreshBilling(ctx, ada)
		}, false},
	} {
		log := logged(t)
		w := subscribed(t, entity.PeriodMonth)
		tc.do(w)
		if got := w.founded(t); got.Waits != tc.waits || got.Standing != entity.StandingRuns {
			t.Errorf("%s: %+v", name, got)
		}
		until, err := w.cancels(t)
		if is := w.held(); err != nil || !until.Equal(w.paidFor()) || !is.AtPeriodEnd || is.Schedule != "" || is.Pending != 0 {
			t.Errorf("%s: %v, %v, %+v", name, until, err, is)
		}
		if got := w.founded(t); got.Waits || got.Standing != entity.StandingCanceled {
			t.Errorf("%s, then: %+v", name, got)
		}
		if told := strings.Contains(log.String(), string(AuditTakeBack)); told != tc.waits {
			t.Errorf("%s: its audit line: %v", name, told)
		}
	}
}

// The date is the one that was shown, or nothing is cancelled.
func TestCancelForAnotherDate(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	shown := w.founded(t).Until
	w.hold(t, func(s *stripetest.Subscription) { s.PaidUntil += 100 })
	if _, err := w.CancelFounded(ctx, ada, 1, shown); !errors.Is(err, entity.ErrOtherDate) || w.held().AtPeriodEnd {
		t.Errorf("%v", err)
	}
	if until, err := w.cancels(t); err != nil || !until.Equal(w.paidFor()) {
		t.Errorf("%v, %v", until, err)
	}
	// Renewed as its change was taken back.
	w = subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	w.make(t, pro(1))
	shown = w.founded(t).Until
	w.stripe.BeforeAnswer(func() { // the first reading
		w.stripe.BeforeAnswer(func() { w.hold(t, func(s *stripetest.Subscription) { s.PaidUntil += 100 }) })
	})
	if _, err := w.CancelFounded(ctx, ada, 1, shown); !errors.Is(err, entity.ErrOtherDate) || w.held().AtPeriodEnd {
		t.Errorf("renewed meanwhile: %v", err)
	}
	// Cancelled on Stripe's page as its change was taken back.
	w = subscribed(t, entity.PeriodMonth)
	w.make(t, pro(5))
	w.make(t, pro(1))
	shown = w.founded(t).Until
	w.stripe.BeforeAnswer(func() {
		w.stripe.BeforeAnswer(func() { w.hold(t, func(s *stripetest.Subscription) { s.AtPeriodEnd = true }) })
	})
	if until, err := w.CancelFounded(ctx, ada, 1, shown); err != nil || !until.Equal(shown) || len(w.stripe.Endings()) != 0 {
		t.Errorf("cancelled meanwhile: %v, %v", until, err)
	}
}

// What is not done is never said to be, nor the other way around.
func TestCancelBreaksOff(t *testing.T) {
	const away, refused = http.StatusInternalServerError, http.StatusBadRequest
	for name, tc := range map[string]struct {
		waits  bool
		do     func(w *world)
		want   []error
		not    error
		ending bool
		// held is that nobody else begins: Stripe may be at work.
		held bool
	}{
		"silent":                      {do: func(w *world) { w.stripe.Fail(away) }, want: []error{entity.ErrNoAnswer}, not: entity.ErrCancelUnclear},
		"refused":                     {do: func(w *world) { w.stripe.Break(subscriptionsPath, refused, false) }, want: []error{entity.ErrNoAnswer}, not: entity.ErrCancelUnclear},
		"unclear":                     {do: func(w *world) { w.stripe.Break(subscriptionsPath, away, false) }, want: []error{entity.ErrCancelUnclear}, held: true},
		"the answer lost":             {do: func(w *world) { w.stripe.Break(subscriptionsPath, away, true) }, ending: true},
		"both lost":                   {do: func(w *world) { w.stripe.Break(subscriptionsPath, away, true); w.silentAfter(1, away) }, want: []error{entity.ErrCancelUnclear}, ending: true, held: true},
		"not read":                    {do: func(w *world) { w.silentAfter(1, away) }, ending: true, held: true},
		"it goes on":                  {do: func(w *world) { w.stripe.Stubborn(true) }, want: []error{entity.ErrNoAnswer}, not: entity.ErrCancelUnclear},
		"refused, no more change":     {waits: true, do: func(w *world) { w.stripe.Break(subscriptionsPath, refused, false) }, want: []error{entity.ErrOnlyTakenBack}},
		"the change stays":            {waits: true, do: func(w *world) { w.stripe.Break(schedulesPath, refused, false) }, want: []error{entity.ErrOnlyTakenBack}},
		"the change may stay":         {waits: true, do: func(w *world) { w.stripe.Break(schedulesPath, away, false) }, want: []error{entity.ErrOnlyTakenBack, entity.ErrUnclear}, held: true},
		"the change's answer is lost": {waits: true, do: func(w *world) { w.stripe.Break(schedulesPath, away, true) }, ending: true},
		"not read after the change":   {waits: true, do: func(w *world) { w.silentAfter(1, away) }, want: []error{entity.ErrOnlyTakenBack}},
	} {
		w := subscribed(t, entity.PeriodMonth)
		if tc.waits {
			w.make(t, pro(5))
			w.make(t, pro(1))
		}
		shown := w.founded(t).Until
		tc.do(w)
		until, err := w.CancelFounded(ctx, ada, 1, shown)
		if len(tc.want) == 0 && (err != nil || !until.Equal(shown)) {
			t.Errorf("%s: %v, %v", name, until, err)
		}
		for _, want := range tc.want {
			if !errors.Is(err, want) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if tc.not != nil && errors.Is(err, tc.not) {
			t.Errorf("%s: %v", name, err)
		}
		if w.held().AtPeriodEnd != tc.ending {
			t.Errorf("%s: %+v", name, w.held())
		}
		w.stripe.Fail(0)
		w.stripe.Stubborn(false)
		if err := w.takesBack(ada); errors.Is(err, entity.ErrChanging) != tc.held {
			t.Errorf("%s, another: %v", name, err)
		}
	}
	// A schedule that a change left behind, and that stays.
	w := subscribed(t, entity.PeriodMonth)
	w.hold(t, func(s *stripetest.Subscription) { s.Schedule, s.Made, s.Marked = "s_1", 1, true })
	w.stripe.Break(schedulesPath, refused, false)
	if _, err := w.cancels(t); !errors.Is(err, entity.ErrNoAnswer) || errors.Is(err, entity.ErrOnlyTakenBack) {
		t.Errorf("left behind: %v", err)
	}
	for _, fails := range []string{"ListFounded", "ListAdmins", "ListPlans", "OrganizationName", "ListAccountsOf"} {
		w := subscribed(t, entity.PeriodMonth)
		w.repo.fails = fails
		if _, err := w.Founded(ctx, ada); !errors.Is(err, down) {
			t.Errorf("without %s: %v", fails, err)
		}
	}
	for _, fails := range []string{"ListFounded", "HoldChange", "GetByOrganization"} {
		w := subscribed(t, entity.PeriodMonth)
		w.repo.fails = fails
		if _, err := w.CancelFounded(ctx, ada, 1, w.paidFor()); !errors.Is(err, down) || w.held().AtPeriodEnd {
			t.Errorf("without %s: %v", fails, err)
		}
	}
}

// silentAfter has the n-th reading from now, 0 for the next, be answered with status.
func (w *world) silentAfter(n, status int) {
	if n == 0 {
		w.stripe.BreakRead("/v1/subscriptions", status)
		return
	}
	w.stripe.BeforeAnswer(func() { w.silentAfter(n-1, status) })
}

// Whoever has several is told of each.
func TestSeveralFounded(t *testing.T) {
	w := subscribed(t, entity.PeriodMonth)
	w.organizations(t, 2, 3)
	for _, id := range []int64{2, 3} {
		must(t, w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (?, ?, ?, 7, 1, ?)", id*100+7, now, id, true).Error, OrganizationMade(ctx, w.repo, id, now))
	}
	must(t, w.db.Exec("UPDATE addon_authn_organizations SET name = 'Acme' WHERE id = 2").Error)
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 2").Update("status", model.StatusPastDue).Error)
	got, err := w.Founded(ctx, ada)
	must(t, err)
	var names []string
	for _, f := range got {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"Person 7’s organization", "Acme"}) {
		t.Errorf("told of %q", names)
	}
}
