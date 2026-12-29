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
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/addon"
)

func (b *broken) CountCanceled(ctx context.Context) (int64, error) {
	if err := b.fail("CountCanceled"); err != nil {
		return 0, err
	}
	return b.Repository.CountCanceled(ctx)
}

func (b *broken) ListCanceled(ctx context.Context, most int) ([]model.CanceledOrganization, error) {
	if err := b.fail("ListCanceled"); err != nil {
		return nil, err
	}
	return b.Repository.ListCanceled(ctx, most)
}

func (b *broken) ListAdminsOf(ctx context.Context, organizations []int64) ([]model.Admin, error) {
	if err := b.fail("ListAdminsOf"); err != nil {
		return nil, err
	}
	return b.Repository.ListAdminsOf(ctx, organizations)
}

func (b *broken) ListCanceledDue(ctx context.Context, now time.Time, most int) ([]model.Subscription, error) {
	if err := b.fail("ListCanceledDue"); err != nil {
		return nil, err
	}
	return b.Repository.ListCanceledDue(ctx, now, most)
}

func (b *broken) ClaimCanceled(ctx context.Context, was, is model.Subscription) (bool, error) {
	if err := b.fail("ClaimCanceled"); err != nil {
		return false, err
	}
	mine, err := b.Repository.ClaimCanceled(ctx, was, is)
	return mine && !b.claimed, err
}

func (b *broken) SaveCanceled(ctx context.Context, is, claim model.Subscription) error {
	if err := b.fail("SaveCanceled"); err != nil {
		return err
	}
	return b.Repository.SaveCanceled(ctx, is, claim)
}

func (b *broken) SaveCanceledDue(ctx context.Context, told []model.CanceledTold, now, after time.Time) error {
	if err := b.fail("SaveCanceledDue"); err != nil {
		return err
	}
	return b.Repository.SaveCanceledDue(ctx, told, now, after)
}

const (
	isEnded  = "10: Your subscription has ended"
	isStayed = "10: Your data is not deleted"
)

func warned(at time.Time) string { return "10: Your data is deleted from " + whole(at) + " on" }

// canceled has organization 1, with 10 as its admin, whose subscription ended
// at now, as Stripe says too.
func canceled(t *testing.T, deletes bool) *world {
	t.Helper()
	w := planned(t)
	must(t, w.change(t, entity.PlanPro, onSale))
	w.Deletes = deletes
	w.organizations(t, 1)
	w.member(t, 1, 10, 1)
	w.customer(t, 1, "cus_1", model.StatusActive)
	w.endsAt(now)
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	return w
}

// endsAt has Stripe say that the subscription ended then.
func (w *world) endsAt(at time.Time) {
	s := sub("canceled")
	s.ID, s.Ended = "sub_"+at.Format("150405.0102"), at.Unix()
	w.stripe.Hold("cus_1", s)
}

// told sees to the canceled ones at a time after now, and is the emails that
// went.
func (w *world) told(t *testing.T, d time.Duration) []string {
	t.Helper()
	w.at, w.mails, w.bodies = now.Add(d), nil, nil
	must(t, w.seeToCanceled(ctx))
	return w.mails
}

func (w *world) tells(t *testing.T, d time.Duration, want ...string) {
	t.Helper()
	if got := w.told(t, d); !slices.Equal(got, want) {
		t.Errorf("after %v: told %q, want %q", d, got, want)
	}
}

// deletes checks when the data is deleted, zero for never.
func (w *world) deletes(t *testing.T, want time.Time) {
	t.Helper()
	s, err := w.Refresh(ctx, 1)
	must(t, err)
	if at := s.DeletesAt(); !at.Equal(want) {
		t.Errorf("deleted at %v, want %v", at, want)
	}
}

// inFull is the full hour a time after now.
func inFull(d time.Duration) time.Time { return fullHour(now.Add(d)) }

// The admins hear of it on the day that it ended and three days before the
// deletion, each once.
func TestCanceledIsTold(t *testing.T) {
	w := canceled(t, true)
	w.tells(t, 0, isEnded)
	if strings.Contains(w.bodies[0], "can't be used") {
		t.Errorf("the first says that it is stopped: %s", w.bodies[0])
	}
	for _, says := range []string{date(now), date(inFull(14 * day)), "cannot be undone", "https://app.example/settings", "export", `"Person 10’s organization"`} {
		if !strings.Contains(w.bodies[0], says) {
			t.Errorf("the first says nothing of %q: %s", says, w.bodies[0])
		}
	}
	w.deletes(t, inFull(14*day))
	w.tells(t, 0)
	w.tells(t, 11*day-time.Hour)
	w.tells(t, 11*day, warned(inFull(14*day)))
	if !strings.Contains(w.bodies[0], date(inFull(14*day))) || !strings.Contains(w.bodies[0], "https://app.example/settings") {
		t.Errorf("the second says %s", w.bodies[0])
	}
	w.tells(t, 14*day)
	w.deletes(t, inFull(14*day))

	plan, err := w.Canceled(ctx)
	if err != nil || plan.Count != 1 || !plan.Deletes || len(plan.Organizations) != 1 || !plan.Organizations[0].DeletesAt.Equal(inFull(14*day)) || !slices.Equal(plan.Organizations[0].Admins, []string{"10@example.com"}) {
		t.Errorf("an admin sees %+v, %v", plan, err)
	}
	plans, err := w.Plans(ctx)
	if err != nil || plans.Canceled != 1 {
		t.Errorf("the plans say %d, %v", plans.Canceled, err)
	}
	b, err := w.Billing(ctx, entity.Buyer{UserID: 10, AccountID: 10})
	if err != nil || !b.DeletesAt().Equal(inFull(14*day)) {
		t.Errorf("the Billing page says %v, %v", b.DeletesAt(), err)
	}
}

// Whoever is told late has as long as anybody, and nobody was told of a date
// that only passed.
func TestCanceledIsToldLate(t *testing.T) {
	w := canceled(t, true)
	w.unreachable = map[int64]bool{10: true}
	w.tells(t, 0)
	w.deletes(t, time.Time{})
	w.unreachable = nil
	w.tells(t, time.Hour-time.Second)
	w.tells(t, 5*day+time.Minute, isEnded)
	w.deletes(t, inFull(19*day+time.Minute))

	// The warning cannot be sent: three days after one was.
	w.unreachable = map[int64]bool{10: true}
	w.tells(t, 17*day)
	w.unreachable = nil
	w.tells(t, 18*day, warned(now.Add(21*day)))
	w.deletes(t, inFull(21*day))

	// Nobody saw to it at its date, as the add-on was off: they are told anew.
	w.tells(t, 60*day, warned(now.Add(63*day)))
	w.deletes(t, inFull(63*day))
	if len(w.emptied) != 0 {
		t.Errorf("deleted %v", w.emptied)
	}
}

func TestCanceledSubscribesAgain(t *testing.T) {
	w := canceled(t, true)
	w.tells(t, 0, isEnded)
	w.stripe.Hold("cus_1", sub("active"))
	w.deletes(t, time.Time{})
	w.tells(t, 11*day)
	if row := w.row(t, 1); row.CanceledEndedAt != nil || row.CanceledNoticeAt != 0 {
		t.Errorf("what was told stays: %+v", row)
	}

	// Ended once more, it has all its days, though nobody here saw it run.
	w = canceled(t, true)
	w.tells(t, 0, isEnded)
	w.tells(t, 11*day, warned(inFull(14*day)))
	w.endsAt(now.Add(13 * day))
	w.at = now.Add(13 * day)
	w.deletes(t, time.Time{})
	if plan, err := w.Canceled(ctx); err != nil || len(plan.Organizations) != 1 || !plan.Organizations[0].DeletesAt.IsZero() {
		t.Errorf("an admin sees the date of another end: %+v, %v", plan, err)
	}
	w.tells(t, 13*day, isEnded)
	w.deletes(t, inFull(27*day))

	// Subscribed right before the warning, with no word of it here so far.
	w = canceled(t, true)
	w.tells(t, 0, isEnded)
	w.stripe.Hold("cus_1", sub("past_due"))
	w.tells(t, 11*day)
	w.deletes(t, time.Time{})
}

// Where the setting is off nobody is told a date, and who was is told that it
// does not come.
func TestCanceledWithoutDeletion(t *testing.T) {
	w := canceled(t, false)
	w.tells(t, 0, isEnded)
	if !strings.Contains(w.bodies[0], "still there") || strings.Contains(w.bodies[0], "is deleted") {
		t.Errorf("told %s", w.bodies[0])
	}
	w.deletes(t, time.Time{})
	w.canceledAnew(ctx)
	w.tells(t, 30*day)

	w.Deletes = true
	w.canceledAnew(ctx)
	w.tells(t, 30*day, isEnded)
	w.deletes(t, inFull(44*day))
	w.canceledAnew(ctx)
	w.tells(t, 31*day)

	w.Deletes = false
	b, err := w.Billing(ctx, entity.Buyer{UserID: 10, AccountID: 10})
	plan, err2 := w.Canceled(ctx)
	if must(t, err, err2); !b.DeletesAt().IsZero() || plan.Deletes || !plan.Organizations[0].DeletesAt.IsZero() {
		t.Errorf("before they are told: %v, %+v", b.DeletesAt(), plan)
	}
	w.canceledAnew(ctx)
	w.tells(t, 32*day, isStayed)
	if !strings.Contains(w.bodies[0], "it stays") {
		t.Errorf("told %s", w.bodies[0])
	}
	w.deletes(t, time.Time{})
	w.tells(t, 60*day)

	// Off and on again before anybody was told of it, they have the full time.
	w = canceled(t, true)
	w.tells(t, 0, isEnded)
	w.Deletes = false
	w.canceledAnew(ctx)
	w.Deletes = true
	w.tells(t, day, isEnded)
	w.deletes(t, inFull(15*day))
	w.tells(t, 12*day, warned(inFull(15*day)))
}

// Who worked on while the add-on was off has no date, and once an admin has
// decided on them they are told anew, with the full time.
func TestCanceledWhileItWasOff(t *testing.T) {
	w := canceled(t, true)
	w.tells(t, 0, isEnded)
	w.deletes(t, inFull(14*day))
	must(t, w.repo.SaveSeen(ctx, entity.PlanFree, now))
	w.at = now.Add(30 * day)
	must(t, w.reopen(ctx))
	w.deletes(t, time.Time{})
	w.tells(t, 30*day)
	if plan, err := w.Canceled(ctx); err != nil || plan.Count != 0 || len(plan.Organizations) != 0 {
		t.Errorf("an admin sees %+v, %v", plan, err)
	}
	if n, err := w.Decide(ctx, entity.Decision{Selling: true}); err != nil || n != 1 {
		t.Fatalf("decided on %d, %v", n, err)
	}
	w.tells(t, 31*day, isEnded)
	w.deletes(t, inFull(45*day))
}

// Everything works while no plan is on sale, and nobody could keep their data by
// choosing one: they are told once there is one, with the full time.
func TestCanceledWithNothingOnSale(t *testing.T) {
	offSale := func(p *entity.Plan) { p.State = entity.PlanOffSale }
	for _, deletes := range []bool{false, true} {
		w := canceled(t, deletes)
		must(t, w.change(t, entity.PlanPro, offSale))
		w.tells(t, 0)
		w.tells(t, 5*day)
		w.deletes(t, time.Time{})
		must(t, w.change(t, entity.PlanPro, onSale))
		w.tells(t, 5*day, isEnded)
		if !deletes {
			continue
		}
		w.deletes(t, inFull(19*day))
		// Then the date does not count, and they have the full time anew.
		must(t, w.change(t, entity.PlanPro, offSale))
		w.tells(t, 17*day)
		w.tells(t, 30*day)
		must(t, w.change(t, entity.PlanPro, onSale))
		w.tells(t, 31*day, isEnded)
		w.deletes(t, inFull(45*day))
	}

	w := canceled(t, true)
	w.repo.fails = "ListPlans"
	w.tells(t, 0)
}

// While nothing is deleted, an admin of the server sees when it would have been,
// and Stripe is asked then as if it counted. Nobody else hears of that date.
func TestCanceledWouldBeDeleted(t *testing.T) {
	log := logged(t)
	// is checks what an admin sees of organization 1, and what its own page says.
	is := func(w *world, date time.Time, confirmed bool) {
		t.Helper()
		plan, err := w.Canceled(ctx)
		must(t, err)
		if len(plan.Organizations) != 1 {
			t.Fatalf("an admin sees %+v", plan)
		}
		if o := plan.Organizations[0]; !o.WouldDeleteAt.Equal(date) || o.ConfirmedAt.IsZero() == confirmed || !o.DeletesAt.IsZero() {
			t.Errorf("an admin sees %+v, want %v and confirmed %v", o, date, confirmed)
		}
		if b, err := w.Billing(ctx, entity.Buyer{UserID: 10, AccountID: 10}); err != nil || !b.DeletesAt().IsZero() {
			t.Errorf("their page says %v, %v", b.DeletesAt(), err)
		}
	}
	// ended is an organization that was told of its end now.
	ended := func() *world {
		t.Helper()
		w := canceled(t, false)
		is(w, time.Time{}, false)
		w.tells(t, 0, isEnded)
		if strings.Contains(w.bodies[0], date(inFull(14*day))) {
			t.Errorf("told %s", w.bodies[0])
		}
		is(w, inFull(14*day), false)
		return w
	}
	const said = "its data would be deleted now"

	w := ended()
	w.tells(t, 11*day)
	w.tells(t, 14*day-time.Hour)
	is(w, inFull(14*day), false)
	// Stripe gives no answer, so nothing is said. Then it does.
	w.stripe.Fail(500)
	w.tells(t, 14*day+time.Hour)
	if is(w, inFull(14*day), false); strings.Contains(log.String(), said) {
		t.Errorf("said without an answer: %s", log)
	}
	w.stripe.Fail(0)
	w.tells(t, 14*day+3*time.Hour)
	w.tells(t, 40*day)
	w.canceledAnew(ctx)
	w.tells(t, 41*day)
	if is(w, inFull(14*day), true); strings.Count(log.String(), said) != 1 {
		t.Errorf("the log says %s", log)
	}
	// Once it is on, they are told, and have the full time.
	w.Deletes = true
	if plan, err := w.Canceled(ctx); err != nil || !plan.Organizations[0].WouldDeleteAt.IsZero() || !plan.Organizations[0].ConfirmedAt.IsZero() {
		t.Errorf("turned on: %+v, %v", plan, err)
	}
	w.canceledAnew(ctx)
	w.tells(t, 41*day, isEnded)
	w.deletes(t, inFull(55*day))
	if row := w.row(t, 1); row.CanceledWouldDeleteAt != nil || row.CanceledConfirmedAt != nil {
		t.Errorf("kept as %+v", row)
	}

	// Somebody subscribed, and nobody here heard of it.
	w = ended()
	w.tells(t, 11*day)
	w.stripe.Hold("cus_1", sub("active"))
	w.tells(t, 14*day+time.Hour)
	if row := w.row(t, 1); row.CanceledConfirmedAt != nil || row.CanceledWouldDeleteAt != nil || row.CanceledNoticeAt != 0 {
		t.Errorf("subscribed again: %+v", row)
	}
	// Nor for one of another account in Stripe, which cannot be asked.
	w = ended()
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = 'acct_other sandbox'").Error)
	w.tells(t, 15*day)
	is(w, inFull(14*day), false)

	// Stripe knows no such customer, which is no clear answer.
	w = ended()
	w.tells(t, 11*day)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET customer_id = 'cus_none' WHERE organization_id = 1").Error)
	w.tells(t, 14*day+time.Hour)
	is(w, inFull(14*day), false)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET customer_id = 'cus_1' WHERE organization_id = 1").Error)
	w.tells(t, 14*day+3*time.Hour)
	is(w, inFull(14*day), true)

	// While no plan is on sale nobody could have kept it, and they would have
	// had the full time anew.
	w = ended()
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
	w.tells(t, 11*day)
	w.tells(t, 13*day)
	must(t, w.change(t, entity.PlanPro, onSale))
	w.tells(t, 14*day+10*time.Hour)
	is(w, inFull(28*day+10*time.Hour), false)
	w.tells(t, 25*day+10*time.Hour)
	w.tells(t, 28*day+11*time.Hour)
	is(w, inFull(28*day+10*time.Hour), true)

	// Nobody saw to it for long, as the add-on was off.
	w = ended()
	w.tells(t, 30*day)
	is(w, inFull(33*day), false)
	w.tells(t, 40*day)
	is(w, inFull(43*day), false)
	w.tells(t, 43*day+time.Hour)
	is(w, inFull(43*day), true)

	// One that was told by the release before has a date from now on, and hears
	// nothing. Email may be off by now, and the mail server away.
	w = ended()
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_would_delete_at = NULL, canceled_notice_at = 0").Error)
	w.noMail, w.at = true, now.Add(day)
	must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
	w.canceledAnew(ctx)
	w.tells(t, day)
	is(w, time.Time{}, false)
	must(t, w.change(t, entity.PlanPro, onSale))
	w.tells(t, 2*day)
	is(w, inFull(16*day), false)
	w.tells(t, 13*day)
	w.tells(t, 16*day+time.Hour)
	is(w, inFull(16*day), true)

	// What was confirmed stays so, whenever it is looked at.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 1").Error)
	w.tells(t, 30*day)
	is(w, inFull(16*day), true)

	// An older server that still ran left it with nobody to look again. Then it
	// told of a second end, and left what is of the first.
	w = ended()
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 0").Error)
	w.canceledAnew(ctx)
	w.tells(t, 5*day)
	w.tells(t, 11*day)
	w.tells(t, 14*day+time.Hour)
	is(w, inFull(14*day), true)
	w.endsAt(now.Add(20 * day))
	w.at = now.Add(20 * day)
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_ended_at = ended_at, canceled_told = 1, canceled_notice_at = 0").Error)
	is(w, time.Time{}, false)
	w.canceledAnew(ctx)
	w.tells(t, 20*day)
	is(w, inFull(34*day), false)

	// Root's never would be, also once it joins one that has a date.
	must(t, w.db.Exec("UPDATE addon_authn_members SET user_id = 1 WHERE user_id = 10").Error)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 1").Error)
	w.tells(t, 31*day)
	if row := w.row(t, 1); row.CanceledWouldDeleteAt != nil || row.CanceledConfirmedAt != nil || row.CanceledNoticeAt != 0 {
		t.Errorf("root's: %+v", row)
	}
	w = canceled(t, false)
	must(t, w.db.Exec("UPDATE addon_authn_members SET user_id = 1 WHERE user_id = 10").Error)
	w.tells(t, 0, "1: Your subscription has ended")
	if plan, err := w.Canceled(ctx); err != nil || len(plan.Organizations) != 1 || !plan.Organizations[0].WouldDeleteAt.IsZero() {
		t.Errorf("root's: %+v, %v", plan, err)
	}
}

// Without an email there is no date.
func TestCanceledThatNobodyHearsOf(t *testing.T) {
	w := canceled(t, true)
	w.homeless = map[int64]bool{10: true}
	w.tells(t, 0)
	w.deletes(t, time.Time{})
	if plan, err := w.Canceled(ctx); err != nil || plan.Organizations[0].Admins != nil {
		t.Errorf("an admin without an address: %+v, %v", plan, err)
	}
	w.homeless, w.noMail = nil, true
	asked := w.stripe.Asked()
	w.tells(t, day)
	w.tells(t, 30*day)
	if n := w.stripe.Asked() - asked; n != 0 {
		t.Errorf("Stripe was asked %d times for no email", n)
	}
	w.deletes(t, time.Time{})

	// It is not left waiting for the next day once the server sends email.
	w.noMail, w.at = false, now.Add(30*day+time.Hour)
	w.canceledAnew(ctx)
	w.tells(t, 30*day+time.Hour, isEnded)
	w.deletes(t, inFull(44*day+time.Hour))
}

// What is not known is no end.
func TestCanceledIsNotClear(t *testing.T) {
	log := logged(t)
	w := canceled(t, true)
	w.stripe.Fail(500)
	w.tells(t, 0)
	w.stripe.Fail(0)
	w.deletes(t, time.Time{})
	if !strings.Contains(log.String(), "nothing of it is deleted") {
		t.Errorf("the log says %s", log)
	}

	for name, change := range map[string]string{
		"another account in Stripe": "stripe_account = 'acct_other sandbox'",
		"a later release's status":  "status = 99",
		"a price made in Stripe":    "unknown_price = true",
	} {
		w = canceled(t, true)
		w.tells(t, 0, isEnded)
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET "+change).Error)
		w.tells(t, 11*day)
		if name != "a price made in Stripe" {
			if row := w.row(t, 1); name == "a later release's status" && (row.CanceledDeletesAt == nil || row.CanceledTold != model.CanceledToldDate) {
				t.Errorf("%s: what was told is gone: %+v", name, row)
			}
			continue
		}
		if row := w.row(t, 1); row.CanceledDeletesAt != nil {
			t.Errorf("%s: deleted at %v", name, row.CanceledDeletesAt)
		}
	}
}

// A round ends, however many wait: neither Stripe nor the mail server holds up
// the emails about Free for good.
func TestCanceledWhileOthersAreAway(t *testing.T) {
	many := func() *world {
		w := canceled(t, true)
		for id := int64(2); id <= 4; id++ {
			w.organizations(t, id)
			w.member(t, id, 10*id, 1)
			w.customer(t, id, fmt.Sprintf("cus_%d", id), model.StatusEnded)
		}
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET ended_at = ?", now).Error)
		return w
	}
	seen := func(w *world) (n int) {
		for id := int64(1); id <= 4; id++ {
			if w.row(t, id).CanceledEndedAt != nil {
				n++
			}
		}
		return n
	}
	// Once two in a row fail as Stripe is away, the others wait too.
	w := many()
	w.stripe.Fail(500)
	if err := w.seeToCanceled(ctx); !errors.Is(err, service.ErrAway) || seen(w) != 2 {
		t.Errorf("%v, and %d were seen to", err, seen(w))
	}
	// One that Stripe says nothing clear of holds up no other.
	w = many()
	w.stripe.Fail(400)
	if err := w.seeToCanceled(ctx); err != nil || seen(w) != 4 {
		t.Errorf("%v, and %d were seen to", err, seen(w))
	}
	// While the mail server hangs, Stripe is not asked for nothing.
	w = many()
	w.mailTime = 20 * time.Millisecond
	hangs := make(chan struct{})
	defer close(hangs)
	w.Email = func(context.Context, int64, string, string) error { <-hangs; return nil }
	asked := 0
	w.stripe.BeforeAnswer(func() { asked++ })
	must(t, w.seeToCanceled(ctx))
	first := asked
	if must(t, w.seeToCanceled(ctx)); seen(w) != 4 || asked != first {
		t.Errorf("%d seen to, Stripe asked %d times and %d", seen(w), first, asked)
	}
	// What hung may have gone all the same, and does not go again each hour.
	var next []int64
	must(t, w.db.Model(&model.Subscription{}).Distinct("canceled_notice_at").Where("canceled_notice_at >= ?", w.at.Add(day).Unix()).Pluck("canceled_notice_at", &next).Error)
	if len(next) != 1 {
		t.Errorf("tried again at %v", next)
	}
	// A claim that ran out during the round is of the next one.
	w = many()
	w.stripe.Fail(400)
	w.stripe.BeforeAnswer(func() { w.at = w.at.Add(2 * later) })
	must(t, w.seeToCanceled(ctx))

	stopped, cancel := context.WithCancel(ctx)
	w = canceled(t, true)
	w.stripe.BeforeAnswer(cancel)
	w.Pause = time.Hour
	if err := w.seeToCanceled(stopped); !errors.Is(err, context.Canceled) || w.mails != nil {
		t.Errorf("a server that stops told %q", w.mails)
	}
}

// A server that finds another end than the one it claimed leaves it to whoever
// claims that one.
func TestCanceledAnewWhileItIsTold(t *testing.T) {
	w := canceled(t, true)
	w.tells(t, 0, isEnded)
	w.tells(t, 11*day, warned(inFull(14*day)))
	w.at, w.mails = now.Add(16*day), nil
	w.endsAt(now.Add(15 * day))
	// The other server comes between this one's reading and its email.
	w.repo.telling = func() { must(t, w.seeToCanceled(ctx)) }
	must(t, w.seeToCanceled(ctx))
	if !slices.Equal(w.mails, []string{isEnded}) {
		t.Errorf("told %q", w.mails)
	}
}

// However late the first email goes, it leaves the full time.
func TestCanceledLeavesTheFullTime(t *testing.T) {
	for _, late := range []time.Duration{0, time.Minute, 23 * time.Hour, 25 * time.Hour, 40 * day} {
		at := now.Add(late)
		s, says, next := stepCanceled(entity.Subscription{Status: entity.StatusEnded, EndedAt: now, Canceled: entity.Canceled{EndedAt: now}}, at, terms{deletes: true, selling: true})
		if says == nil || s.Canceled.DeletesAt.Before(at.Add(keeps)) || !s.Canceled.DeletesAt.Before(at.Add(keeps+time.Hour)) || !next.Equal(s.Canceled.DeletesAt.Add(-warningDue)) {
			t.Errorf("told after %v: deleted at %v, seen to again at %v", late, s.Canceled.DeletesAt, next)
		}
		// The second one names the same date, though it goes a while later.
		if warned, says, _ := stepCanceled(s, next.Add(59*time.Minute), terms{deletes: true, selling: true}); says == nil || !warned.Canceled.DeletesAt.Equal(s.Canceled.DeletesAt) {
			t.Errorf("told after %v: first %v, then %v", late, s.Canceled.DeletesAt, warned.Canceled.DeletesAt)
		}
	}
}

// What breaks one organization stops no other, and not the server.
func TestCanceledSurvivesAPanic(t *testing.T) {
	log := logged(t)
	w := canceled(t, true)
	w.organizations(t, 2)
	w.member(t, 2, 20, 1)
	w.customer(t, 2, "cus_2", model.StatusEnded)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET ended_at = ?", now).Error)
	s := sub("canceled")
	s.ID, s.Ended = "sub_2", now.Unix()
	w.stripe.Hold("cus_2", s)
	w.repo.telling = func() { panic("broken") }
	w.tells(t, 0, "20: Your subscription has ended")
	if !strings.Contains(log.String(), "recovered from a panic") {
		t.Errorf("the log says %s", log)
	}
	w.tells(t, time.Hour, isEnded)
}

// While the mail server hangs, Stripe is not asked for those who cannot be told.
func TestCanceledWhileNoMailGoes(t *testing.T) {
	w := canceled(t, true)
	s, err := w.Refresh(ctx, 1)
	must(t, err)
	if err := w.tellCanceled(ctx, ofThisEnd(s), model.Subscription{}, &round{hung: 2}); !errors.Is(err, errSilent) || w.mails != nil {
		t.Errorf("%v, told %q", err, w.mails)
	}
}

// Root is never closed out, and what is root's is never deleted.
func TestCanceledOfRoot(t *testing.T) {
	w := canceled(t, true)
	must(t, w.db.Exec("UPDATE addon_authn_members SET user_id = 1 WHERE user_id = 10").Error)
	w.tells(t, 0, "1: Your subscription has ended")
	w.deletes(t, time.Time{})
	w.canceledAnew(ctx)
	w.tells(t, 30*day)

	w = canceled(t, true)
	w.repo.fails = "ListAdmins"
	w.tells(t, 0)
	w.deletes(t, time.Time{})
}

func TestCanceledOnTwoServers(t *testing.T) {
	w := canceled(t, true)
	w.repo.claimed = true
	w.tells(t, 0)
	w.repo.claimed = false

	for _, call := range []string{"ListCanceledDue", "ClaimCanceled"} {
		w = canceled(t, true)
		w.repo.fails = call
		if err := w.seeToCanceled(ctx); err == nil || w.mails != nil {
			t.Errorf("%s: %v, told %q", call, err, w.mails)
		}
	}
	for _, call := range []string{"CountCanceled", "ListCanceled", "ListAdminsOf", "ListAccountsOf"} {
		w = canceled(t, true)
		w.repo.fails = call
		if _, err := w.Canceled(ctx); err == nil {
			t.Errorf("%s: no error", call)
		}
	}
	w.repo.fails, w.nobody = "", down
	if _, err := w.Canceled(ctx); !errors.Is(err, down) {
		t.Errorf("without the addresses: %v", err)
	}
	w.nobody, w.nameless = nil, down
	if _, err := w.Canceled(ctx); !errors.Is(err, down) {
		t.Errorf("without the names: %v", err)
	}
	w.nameless = nil
	if got, err := w.Canceled(ctx); err != nil || got.Organizations[0].Name != "Person 10’s organization" {
		t.Errorf("%+v, %v", got, err)
	}
	w.repo.fails = "CountCanceled"
	if _, err := w.Plans(ctx); err == nil {
		t.Error("the plans without the canceled ones")
	}
}

// Whoever cancels at once in Stripe is told at once, not at the next round.
func TestCanceledIsToldAtOnce(t *testing.T) {
	log := logged(t)
	w := canceled(t, true)
	<-w.notices // of the end above
	w.stripe.Hold("cus_1", sub("active"))
	_, err := w.Refresh(ctx, 1)
	must(t, err)
	told := make(chan string, 4)
	w.Email = func(_ context.Context, _ int64, subject, _ string) error { told <- subject; return nil }
	w.repo.fails = "SaveCanceledDue"
	running, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); w.runNotices(running) }()
	w.endsAt(now.Add(time.Second))
	must(t, w.webhook(t, "cus_1"))
	select {
	case <-told:
	case <-time.After(10 * time.Second):
		t.Error("nobody is told")
	}
	stop()
	<-done
	if !strings.Contains(log.String(), "it is tried again in a day") {
		t.Errorf("the log says %s", log)
	}

	w.repo.fails, w.Every = "ListCanceledDue", time.Millisecond
	running, stop = context.WithCancel(ctx)
	done = make(chan struct{})
	go func() { defer close(done); w.runNotices(running) }()
	w.repo.twice(t)
	stop()
	<-done
	if n := strings.Count(log.String(), "those whose subscription ended could not all be seen to"); n < 2 {
		t.Errorf("tried %d times: %s", n, log)
	}
}

// What would be deleted is counted for those whose subscription is over, and
// never for root's.
func TestCanceledContents(t *testing.T) {
	w := canceled(t, false)
	want := entity.Contents{Workspaces: 1, Tasks: 2, Files: 3, Others: 9}
	account, err := w.repo.AccountOf(ctx, 1)
	must(t, err)
	want.Workspaces = account
	if got, err := w.CanceledContents(ctx, 1); account == 0 || err != nil || got != want {
		t.Errorf("%+v, %v", got, err)
	}
	for why, want := range map[error]error{down: down, addon.ErrNotFound: entity.ErrNotFound} {
		w.uncounted = why
		if _, err := w.CanceledContents(ctx, 1); !errors.Is(err, want) {
			t.Errorf("uncounted for %v: %v", why, err)
		}
	}
	for _, call := range []string{"GetByOrganization", "AccountOf"} {
		w.repo.fails = call
		if _, err := w.CanceledContents(ctx, 1); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.repo.fails, w.uncounted = "", nil
	if _, err := w.CanceledContents(ctx, 99); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("of nobody: %v", err)
	}
	// Whoever subscribed again is not over any more.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = 1", model.StatusActive).Error)
	if _, err := w.CanceledContents(ctx, 1); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("of one that runs: %v", err)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = 1", model.StatusEnded).Error,
		w.db.Exec("UPDATE addon_authn_members SET id = ?, user_id = ? WHERE id = ?", addon.RootAccountID, addon.RootAccountID, account).Error)
	if _, err := w.CanceledContents(ctx, 1); !errors.Is(err, entity.ErrNotFound) {
		t.Errorf("of root's: %v", err)
	}
}
