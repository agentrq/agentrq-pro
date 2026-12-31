// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

func (b *broken) ListAccounts(ctx context.Context, statuses []model.Status, account string) ([]int64, error) {
	if err := b.fail("ListAccounts"); err != nil {
		return nil, err
	}
	return b.Repository.ListAccounts(ctx, statuses, account)
}

func (b *broken) SaveReopened(ctx context.Context, statuses []model.Status, now time.Time) error {
	if err := b.fail("SaveReopened"); err != nil {
		return err
	}
	return b.Repository.SaveReopened(ctx, statuses, now)
}

func (b *broken) CountReopened(ctx context.Context, statuses []model.Status) (int64, error) {
	if err := b.fail("CountReopened"); err != nil {
		return 0, err
	}
	return b.Repository.CountReopened(ctx, statuses)
}

func (b *broken) SaveDecided(ctx context.Context, statuses []model.Status, free *model.Subscription, now time.Time) (int64, error) {
	if err := b.fail("SaveDecided"); err != nil {
		return 0, err
	}
	return b.Repository.SaveDecided(ctx, statuses, free, now)
}

func (b *broken) CountClosed(ctx context.Context, statuses []model.Status) (int64, error) {
	if err := b.fail("CountClosed"); err != nil {
		return 0, err
	}
	return b.Repository.CountClosed(ctx, statuses)
}

func (b *broken) SaveSeen(ctx context.Context, plan int16, now time.Time) error {
	if err := b.fail("SaveSeen"); err != nil {
		return err
	}
	return b.Repository.SaveSeen(ctx, plan, now)
}

// runs has the server run with the add-on on at a time, for one round.
func (w *world) runs(t *testing.T, at time.Time) {
	t.Helper()
	w.at = at
	must(t, w.reopen(ctx))
	stopped, stop := context.WithCancel(ctx)
	stop()
	w.run(stopped)
	must(t, w.repo.SaveSeen(ctx, entity.PlanFree, at))
}

// The add-on is turned off, and on again: who had no plan worked meanwhile, and
// goes on until an admin has decided. Nobody else is asked about.
func TestTurnedOffAndOnAgain(t *testing.T) {
	for _, isFree := range []bool{true, false} {
		w := planned(t)
		must(t, w.change(t, entity.PlanPro, onSale))
		all := map[int64]model.Status{1: model.StatusNone, 2: model.StatusEnded, 3: model.StatusFreeEnded, 4: model.StatusUnpaid, 5: model.StatusActive, 6: model.StatusFree}
		for id, s := range all {
			w.organizations(t, id)
			w.personal(t, id)
			w.customer(t, id, fmt.Sprintf("cus_%d", id), s)
		}
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET subscription_id = 'sub_1', seats = 3, extra_agents = 4 WHERE organization_id = 2").Error)
		is := func(name string, undecided int64, closed ...int64) {
			t.Helper()
			if n, again, err := w.Undecided(ctx); err != nil || n != undecided || again != undecided {
				t.Errorf("%s: %d and %d undecided, %v, want %d", name, n, again, err, undecided)
			}
			if got, err := w.ClosedAccounts(ctx); err != nil || !slices.Equal(got, closed) {
				t.Errorf("%s: closed are %v, %v, want %v", name, got, err, closed)
			}
		}
		// Not at its first start, nor after a restart or a night without a server.
		w.runs(t, now)
		is("first", 0, 1, 2, 3, 4)
		w.runs(t, now.Add(20*time.Hour))
		w.runs(t, now.Add(43*time.Hour))
		is("a night", 0, 1, 2, 3, 4)
		asked := w.opened
		w.runs(t, now.Add(30*day))
		if is("weeks later", 3, 4); w.opened != asked+1 {
			t.Errorf("the servers read it %d times", w.opened-asked)
		}
		if b, err := w.Billing(ctx, entity.Buyer{UserID: 1, AccountID: 1}); err != nil || b.Closed || !b.CanSubscribe() {
			t.Errorf("1 reads %+v, %v", b, err)
		}
		if p, err := w.Plans(ctx); err != nil || p.Undecided != 3 || p.Reopened != 3 || p.Waiting != 0 {
			t.Errorf("shown as %+v, %v", p, err)
		}
		// It is still an admin's to decide after another restart, and somebody
		// who comes meanwhile has no plan.
		w.runs(t, now.Add(30*day+time.Hour))
		is("restarted", 3, 4)

		// Who takes a plan by then is not asked about any more, now or once it
		// is over.
		w.stripe.Hold("cus_1", sub("active"))
		if _, err := w.Refresh(ctx, 1); err != nil {
			t.Fatal(err)
		}
		is("one has a plan", 2, 4)
		w.stripe.Hold("cus_1", sub("canceled"))
		if _, err := w.Refresh(ctx, 1); err != nil {
			t.Fatal(err)
		}
		is("and it is over", 2, 1, 4)

		n, err := w.Decide(ctx, entity.Decision{Free: isFree, Selling: true})
		if err != nil || n != 2 {
			t.Fatalf("decided on %d, %v", n, err)
		}
		if isFree {
			is("Free", 0, 1, 4)
			// The subscription that was over before does not count again.
			w.stripe.Hold("cus_2", sub("canceled"))
			if s, err := w.Refresh(ctx, 2); err != nil || s.Status != entity.StatusFree || s.PlanID != entity.PlanFree || s.Seats != 0 || s.ExtraAgents != 0 || s.PlanSince.IsZero() {
				t.Errorf("2 has %+v, %v", s, err)
			}
			continue
		}
		is("no plan", 0, 1, 2, 3, 4)
		if w.status(t, 2) != entity.StatusEnded {
			t.Error("2 is not as it was")
		}
	}
}

// What an admin confirmed is not done once it does something else to those
// organizations than the admin read.
func TestConfirmedOtherwise(t *testing.T) {
	w := planned(t)
	w.organizations(t, 1, 2)
	w.personal(t, 1, 2)
	unwarned := func(p *entity.Plan) { p.State, p.Warned = entity.PlanOnSale, 0 }
	// Nobody stops with it: an admin has yet to decide on them.
	if n, err := w.Decide(ctx, entity.Decision{Selling: true}); err != entity.ErrOtherwise || n != 0 {
		t.Errorf("with nothing on sale: %d, %v", n, err)
	}
	must(t, w.change(t, entity.PlanPro, unwarned))
	if n, err := w.Decide(ctx, entity.Decision{}); err != entity.ErrOtherwise || n != 0 {
		t.Errorf("with a plan on sale: %d, %v", n, err)
	}
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
	if n, err := w.Decide(ctx, entity.Decision{}); err != nil || n != 2 {
		t.Fatalf("decided on %d, %v", n, err)
	}
	// Now they stop with the first plan on sale, which has to be said.
	if err := w.change(t, entity.PlanPro, unwarned); err != entity.ErrStops || w.get(t, entity.PlanPro).State != entity.PlanOffSale {
		t.Errorf("put on sale: %v", err)
	}
	one := func(p *entity.Plan) { p.State, p.Warned = entity.PlanOnSale, 1 }
	if err := w.change(t, entity.PlanPro, one); err != entity.ErrStops {
		t.Errorf("told of one of two: %v", err)
	}
	must(t, w.change(t, entity.PlanPro, onSale), w.change(t, entity.PlanPro, func(p *entity.Plan) { p.Name, p.Warned = "Pro 2", 0 }))
	if got, err := w.ClosedAccounts(ctx); err != nil || len(got) != 2 {
		t.Errorf("closed are %v, %v", got, err)
	}

	// The other admin decides while the plan is made in Stripe.
	w = planned(t)
	w.organizations(t, 1)
	w.personal(t, 1)
	w.stripe.BeforeAnswer(func() {
		if n, err := w.Decide(ctx, entity.Decision{}); err != nil || n != 1 {
			t.Errorf("decided on %d, %v", n, err)
		}
	})
	if err := w.change(t, entity.PlanPro, unwarned); err != entity.ErrStops || w.get(t, entity.PlanPro).State != entity.PlanDraft {
		t.Errorf("decided meanwhile: %v", err)
	}
	if got, err := w.ClosedAccounts(ctx); err != nil || len(got) != 0 {
		t.Errorf("closed are %v, %v", got, err)
	}
}

// Whose Free plan was to end while the add-on was off, or is to right after,
// hears of it first and has a week, also where the server sends no email.
func TestFreeEndsWhileItIsOff(t *testing.T) {
	for _, noMail := range []bool{false, true} {
		w := planned(t)
		must(t, w.change(t, entity.PlanPro, onSale))
		ends := map[int64]time.Duration{1: 10 * day, 2: 34 * day, 3: 90 * day}
		w.noMail = noMail
		for id := int64(1); id <= 4; id++ {
			w.organizations(t, id)
			w.member(t, id, 10*id, 1)
			w.customer(t, id, fmt.Sprintf("cus_%d", id), model.StatusFree)
			if ends[id] != 0 {
				w.end(t, entity.EndFree{OrganizationID: id, EndsAt: now.Add(ends[id])})
			}
		}
		w.runs(t, now)
		must(t, w.seeToFree(ctx))
		on := now.Add(30 * day)
		w.runs(t, on)
		w.mails = nil
		must(t, w.seeToFree(ctx))
		if got, err := w.ClosedAccounts(ctx); err != nil || len(got) != 0 {
			t.Errorf("closed are %v, %v", got, err)
		}
		for id, want := range map[int64]time.Time{1: fullHour(on.Add(week)), 2: fullHour(on.Add(week)), 3: now.Add(90 * day)} {
			if row := w.row(t, id); row.Status != model.StatusFree || !row.FreeEndsAt.Equal(want) {
				t.Errorf("%d stands at %d and ends at %v, want %v", id, row.Status, row.FreeEndsAt, want)
			}
		}
		if row := w.row(t, 4); row.FreeEndsAt != nil {
			t.Errorf("4 ends at %v", row.FreeEndsAt)
		}
		if !noMail && len(w.mails) != 2 {
			t.Errorf("told %q", w.mails)
		}
		w.runs(t, on.Add(20*time.Hour))
		w.runs(t, on.Add(40*time.Hour))
		w.at = fullHour(on.Add(week))
		must(t, w.seeToFree(ctx))
		if row := w.row(t, 1); row.Status != model.StatusFreeEnded {
			t.Errorf("then it stands at %d", row.Status)
		}
	}
}

// The data goes no earlier than the plan then, and whoever's date passed while
// the add-on was off has two weeks from the email that says so.
func TestFreeDeletionWhileItIsOff(t *testing.T) {
	w := sold(t, 1, 2)
	w.runs(t, now)
	w.end(t, entity.EndFree{EndsAt: now.Add(10 * day), DeletesAt: now.Add(20 * day), OrganizationID: 1})
	w.end(t, entity.EndFree{EndsAt: now.Add(10 * day), DeletesAt: now.Add(90 * day), OrganizationID: 2})
	w.after(t, 0)
	on := now.Add(30 * day)
	w.runs(t, on)
	for id, want := range map[int64]time.Time{1: fullHour(on.Add(week)), 2: now.Add(90 * day)} {
		if row := w.row(t, id); !row.FreeDeletesAt.Equal(want) {
			t.Errorf("%d is deleted at %v, want %v", id, row.FreeDeletesAt, want)
		}
	}
	w.after(t, 30*day)
	for id, want := range map[int64]time.Time{1: fullHour(on.Add(keeps)), 2: now.Add(90 * day)} {
		if row := w.row(t, id); !row.FreeDeletesAt.Equal(want) || !row.FreeDeletesTold.Equal(want) {
			t.Errorf("%d is told that it is deleted at %v, want %v", id, row.FreeDeletesTold, want)
		}
	}
	// Who had no plan already is left to an admin, and has no date any more.
	w = leaving(t, 1)
	w.runs(t, w.at)
	w.runs(t, w.at.Add(30*day))
	if row := w.row(t, 1); !row.Reopened || row.FreeDeletesAt != nil || row.CanceledDeletesAt != nil {
		t.Errorf("open again: %+v", row)
	}
	w.spared(t, "open again", 200*day)
}

// A server that ran on, but could write nothing for a day or longer, told nobody
// of an end that came meanwhile. After an hour or a night it comes as they know.
func TestFreeEndsWhileNothingCanBeWritten(t *testing.T) {
	for pause, moves := range map[time.Duration]bool{away - time.Hour: false, away + time.Hour: true} {
		w := sold(t, 1)
		w.runs(t, now)
		at := now.Add(10 * day)
		w.end(t, entity.EndFree{EndsAt: at, DeletesAt: now.Add(30 * day), OrganizationID: 1})
		w.at = at.Add(-time.Hour)
		must(t, w.repo.SaveSeen(ctx, entity.PlanFree, w.at))
		w.at = w.at.Add(pause)
		must(t, w.seen(ctx))
		want := at
		if moves {
			want = fullHour(w.at.Add(week))
		}
		if row := w.row(t, 1); !row.FreeEndsAt.Equal(want) || row.Reopened {
			t.Errorf("after %v it ends at %v, want %v, open again %v", pause, row.FreeEndsAt, want, row.Reopened)
		}
	}
}

// Two servers that start at once ask once, and one that cannot look does not
// start: it would close who worked.
func TestReopenFails(t *testing.T) {
	w := planned(t)
	w.organizations(t, 1)
	must(t, w.db.Create(&model.Subscription{OrganizationID: 1, Status: model.StatusNone}).Error)
	w.runs(t, now)
	w.at = now.Add(30 * day)
	soon := now.Add(9 * day)
	w.organizations(t, 2)
	must(t, w.db.Create(&model.Subscription{OrganizationID: 2, Status: model.StatusFree, FreeEndsAt: &soon}).Error)
	for _, call := range []string{"ListFreeEndings", "SaveFreeEnd", "SaveReopened"} {
		w.repo.fails = call
		if err := w.Start(ctx); !errors.Is(err, down) {
			t.Errorf("%s: started with %v", call, err)
		}
	}
	w.repo.fails = ""
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if err := w.reopen(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n, _, err := w.Undecided(ctx); err != nil || n != 1 || w.opened != 1 {
		t.Errorf("%d undecided, read %d times: %v", n, w.opened, err)
	}
	w.repo.fails = "CountReopened"
	if _, _, err := w.Undecided(ctx); !errors.Is(err, down) {
		t.Errorf("counted with %v", err)
	}
	// A round goes on where that it runs cannot be written down.
	w.repo.fails = "SaveSeen"
	lines := logged(t)
	must(t, w.readDue(ctx))
	if !strings.Contains(lines.String(), "that the add-on runs could not be written down") {
		t.Errorf("logged %s", lines)
	}
}

// While nothing is on sale nobody is closed, and the admins see how many the
// first plan on sale closes. The servers hear of it, both ways.
func TestWaitingForAPlan(t *testing.T) {
	w := planned(t)
	w.organizations(t, 1, 2)
	for id, s := range map[int64]model.Status{1: model.StatusNone, 2: model.StatusFree} {
		must(t, w.db.Create(&model.Subscription{OrganizationID: id, Status: s, PlanID: int16(2 - id)}).Error)
	}
	waits := func(want int64, opened int) {
		t.Helper()
		if p, err := w.Plans(ctx); err != nil || p.Waiting != want || w.opened != opened {
			t.Errorf("%d wait, and read %d times: %v", p.Waiting, w.opened, err)
		}
	}
	waits(1, 0)
	w.repo.fails = "CountClosed"
	if _, err := w.Plans(ctx); !errors.Is(err, down) {
		t.Errorf("counted with %v", err)
	}
	w.repo.fails = ""
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.Description = "Better." }))
	waits(1, 0)
	must(t, w.change(t, entity.PlanPro, onSale))
	waits(0, 1)
	must(t, w.remove(entity.PlanPro))
	waits(1, 2)
}

// Who has no plan, or does not pay at last, cannot work. Whoever may have one
// works on.
func TestClosedAccounts(t *testing.T) {
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, onSale))
	works := []model.Status{model.StatusFree, model.StatusTrial, model.StatusActive, model.StatusPastDue}
	closes := []model.Status{model.StatusNone, model.StatusUnpaid, model.StatusEnded, model.StatusFreeEnded}
	var want []int64
	for i, s := range append(slices.Clone(works), closes...) {
		id := int64(i + 1)
		w.organizations(t, id)
		w.personal(t, id)
		must(t, w.db.Create(&model.Subscription{OrganizationID: id, Status: s, StripeAccount: w.Service.Account()}).Error)
		if i >= len(works) {
			want = append(want, id)
		}
	}
	// 20 pays a price of Stripe's own, and no admin has decided on 21.
	w.organizations(t, 20, 21)
	w.personal(t, 20, 21)
	must(t, w.db.Create(&model.Subscription{OrganizationID: 20, Status: model.StatusNone, UnknownPrice: true}).Error)
	is := func(want ...int64) {
		t.Helper()
		if got, err := w.ClosedAccounts(ctx); err != nil || !slices.Equal(got, want) {
			t.Errorf("closed are %v, %v, want %v", got, err, want)
		}
		// Each is told the same on its own page.
		for _, id := range []int64{1, 2, 3, 4, 5, 6, 7, 8, 20, 21} {
			if b, err := w.Billing(ctx, entity.Buyer{UserID: id, AccountID: id}); err != nil || b.Closed != slices.Contains(want, id) {
				t.Errorf("%d reads closed: %v, %v", id, b.Closed, err)
			}
		}
	}
	is(want...)
	// With nothing to buy there is no way back: only who can pay what is open is
	// closed.
	must(t, w.db.Exec("UPDATE addon_stripe_plans SET seat_month = 0, seat_year = 0 WHERE id = 2").Error)
	is(6)
	for _, fails := range []string{"ListPlans", "ListAccounts"} {
		w.repo.fails = fails
		if _, err := w.ClosedAccounts(ctx); !errors.Is(err, down) {
			t.Errorf("%s: %v", fails, err)
		}
	}
}

// Every server hears at once of an account that can work again, and only then:
// one more reading would be asked of all of them after each webhook.
func TestReadClosed(t *testing.T) {
	w := start(t)
	w.customer(t, 1, "cus_1", model.StatusNone)
	reads := func(status string, want int) {
		t.Helper()
		w.stripe.Hold("cus_1", sub(status))
		if _, err := w.Refresh(ctx, 1); err != nil || w.opened != want {
			t.Errorf("%s: asked %d times, want %d: %v", status, w.opened, want, err)
		}
	}
	reads("unpaid", 0)
	reads("trialing", 1)
	reads("active", 1)
	reads("canceled", 1)
	// The servers find out by themselves a little later: whoever paid is told
	// that they did all the same.
	w.notOpened = down
	reads("active", 2)
	if w.status(t, 1) != entity.StatusActive {
		t.Error("not saved")
	}
}

// Root is never closed, and reads so also right after Stripe was asked.
func TestRootReadsThatItIsOpen(t *testing.T) {
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, onSale))
	w.organizations(t, 1)
	w.personal(t, 1)
	w.customer(t, 1, "cus_1", model.StatusEnded)
	w.stripe.Hold("cus_1", sub("canceled"))
	root := entity.Buyer{UserID: addon.RootAccountID, AccountID: addon.RootAccountID}
	for name, read := range map[string]func(context.Context, entity.Buyer) (entity.Billing, error){"Billing": w.Billing, "RefreshBilling": w.RefreshBilling} {
		if b, err := read(ctx, root); err != nil || b.Status != entity.StatusEnded || b.Closed {
			t.Errorf("%s: closed %v at %d, %v", name, b.Closed, b.Status, err)
		}
	}
}

// An unpaid subscription in another account of Stripe's cannot be paid here,
// nor another one bought beside it: closed, there would be no way back.
func TestUnpaidElsewhereIsOpen(t *testing.T) {
	w := planned(t)
	for id := int64(2); id <= 3; id++ {
		w.organizations(t, id)
		w.personal(t, id)
		w.customer(t, id, fmt.Sprintf("cus_%d", id), model.StatusUnpaid)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = 'acct_other' WHERE organization_id = 3").Error)
	if got, err := w.ClosedAccounts(ctx); err != nil || !slices.Equal(got, []int64{2}) {
		t.Errorf("closed are %v, %v", got, err)
	}
	for id, want := range map[int64]bool{2: true, 3: false} {
		if b, err := w.Billing(ctx, entity.Buyer{UserID: id, AccountID: id}); err != nil || b.Closed != want {
			t.Errorf("%d reads closed %v, %v", id, b.Closed, err)
		}
	}
}

// A subscription that ended in Stripe while the add-on was off: they worked
// meanwhile too. One that ended since is over.
func TestEndsWhileItIsOff(t *testing.T) {
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, onSale))
	for id, status := range map[int64]model.Status{1: model.StatusActive, 2: model.StatusTrial, 3: model.StatusPastDue, 4: model.StatusActive} {
		w.organizations(t, id)
		w.personal(t, id)
		w.customer(t, id, fmt.Sprintf("cus_%d", id), status)
		s := sub("canceled")
		if s.ID = fmt.Sprintf("sub_%d", id); id == 4 {
			s = sub("active")
			s.ID = "sub_4"
		}
		w.stripe.Hold(fmt.Sprintf("cus_%d", id), s)
	}
	w.at = now
	must(t, w.repo.SaveSeen(ctx, entity.PlanFree, now))
	w.at = now.Add(30 * day)
	must(t, w.reopen(ctx))
	is := func(undecided int64, closed ...int64) {
		t.Helper()
		n, again, err := w.Undecided(ctx)
		if got, err2 := w.ClosedAccounts(ctx); err != nil || err2 != nil || n != undecided || again != undecided || !slices.Equal(got, closed) {
			t.Errorf("%d and %d undecided, closed %v, want %d and %v: %v, %v", n, again, got, undecided, closed, err, err2)
		}
	}
	is(0)
	// Whoever pays keeps the plan, also while it was not read yet.
	if n, err := w.Decide(ctx, entity.Decision{Free: true}); err != nil || n != 0 || w.status(t, 4) != entity.StatusActive {
		t.Errorf("decided on %d, %v", n, err)
	}
	must(t, w.readDue(ctx))
	is(3)
	// Who bought another one that is over by the time it is read is not asked
	// about any more.
	s := sub("canceled")
	s.ID = "sub_new"
	w.stripe.Hold("cus_3", s)
	_, err := w.Refresh(ctx, 3)
	must(t, err)
	is(2, 3)
	w.stripe.Hold("cus_4", sub("canceled"))
	_, err = w.Refresh(ctx, 4)
	must(t, err)
	is(2, 3, 4)
	// One of a deleted account is nobody's, until Stripe has ended its customer.
	must(t, w.db.Exec("DELETE FROM addon_authn_members WHERE organization_id = 2").Error, w.db.Exec("DELETE FROM addon_authn_organizations WHERE id = 2").Error)
	is(1, 3, 4)
	if n, err := w.Decide(ctx, entity.Decision{Selling: true}); err != nil || n != 1 {
		t.Errorf("decided on %d, %v", n, err)
	}
	is(0, 1, 3, 4)
}

// A round that goes on for days is no time without the add-on.
func TestLongRoundIsNotAway(t *testing.T) {
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, onSale))
	for id := int64(1); id <= page+1; id++ {
		w.customer(t, id, fmt.Sprintf("cus_%d", id), model.StatusEnded)
	}
	must(t, w.repo.SaveSeen(ctx, entity.PlanFree, now))
	var passes func()
	passes = func() { w.at = w.at.Add(30 * time.Minute); w.stripe.BeforeAnswer(passes) }
	w.stripe.BeforeAnswer(passes)
	must(t, w.readDue(ctx))
	if w.at.Before(now.Add(2 * away)) {
		t.Fatalf("it went on until %v", w.at)
	}
	again, err := w.repo.SaveSeenAgain(ctx, entity.PlanFree, w.at, w.at.Add(-away))
	if must(t, err); again {
		t.Error("it reads as if the add-on was off")
	}
}

// Stripe's webhook may have reached another server, whose word this one has not
// heard yet: whoever reads that they are open is let in.
func TestOpenedByAnotherServer(t *testing.T) {
	w := planned(t)
	w.organizations(t, 2)
	w.personal(t, 2)
	w.customer(t, 2, "cus_1", model.StatusUnpaid)
	if got, err := w.ClosedAccounts(ctx); err != nil || len(got) != 1 {
		t.Fatalf("closed are %v, %v", got, err)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, subscription_id = 'sub_1'", model.StatusActive).Error)
	w.stripe.Hold("cus_1", sub("active"))
	who := entity.Buyer{UserID: 2, AccountID: 2}
	read := func(want int) {
		t.Helper()
		was := w.opened
		if b, err := w.RefreshBilling(ctx, who); err != nil || b.Closed || w.opened-was != want {
			t.Errorf("closed %v, %v, and the servers read it %d times, want %d", b.Closed, err, w.opened-was, want)
		}
	}
	read(1)
	if _, err := w.ClosedAccounts(ctx); err != nil {
		t.Fatal(err)
	}
	read(0)
}

// A price of Stripe's own keeps nobody out either.
func TestReadClosedAtAnUnknownPrice(t *testing.T) {
	w := start(t)
	w.customer(t, 1, "cus_1", model.StatusNone)
	s := sub("active")
	s.Price = "price_other"
	w.stripe.Hold("cus_1", s)
	if is, err := w.Refresh(ctx, 1); err != nil || !is.UnknownPrice || w.opened != 1 {
		t.Errorf("unknown price %v, asked %d times: %v", is.UnknownPrice, w.opened, err)
	}
}
