// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
)

// theEnd and thenGone are when Free ends and when the data is deleted after it.
var theEnd, thenGone = now.Add(33 * day), now.Add(47 * day)

const (
	freeOver     = "10: Your Free plan has ended"
	neverDeleted = "10: Your data is not deleted"
)

// bothDates is the subject that names them.
func bothDates(prefix string, ends, deletes time.Time) string {
	return prefix + whole(ends) + ", your data is deleted from " + whole(deletes) + " on"
}

// sold is onFree with a plan on sale. The setting that deletes after a
// subscription is off: nothing here depends on it.
func sold(t *testing.T, ids ...int64) *world {
	t.Helper()
	w := onFree(t, ids...)
	must(t, w.change(t, entity.PlanPro, onSale))
	w.Count = func(context.Context, addon.Count) {}
	return w
}

// leaving is sold with both dates set and told, at the end of Free.
func leaving(t *testing.T, ids ...int64) *world {
	t.Helper()
	w := sold(t, ids...)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	for _, d := range []time.Duration{0, 26 * day, 32 * day, 33 * day} {
		w.after(t, d)
	}
	if got := w.row(t, ids[0]); got.Status != model.StatusFreeEnded {
		t.Fatalf("Free goes on: %+v", got)
	}
	return w
}

// lastDay is leaving once the admins were reminded, right before the day.
func lastDay(t *testing.T, ids ...int64) *world {
	t.Helper()
	w := leaving(t, ids...)
	w.told(t, thenGone.Sub(now)-warnsAhead)
	return w
}

func (w *world) gone(t *testing.T, id int64) bool {
	t.Helper()
	return w.row(t, id).CanceledDeletedAt != nil
}

func (w *world) deleteFree(t *testing.T, d entity.DeleteFree) int64 {
	t.Helper()
	n, err := w.DeleteFree(ctx, d)
	must(t, err)
	return n
}

func (w *world) keep(t *testing.T, id int64, keep bool) bool {
	t.Helper()
	changed, err := w.KeepFree(ctx, entity.KeepFree{OrganizationID: id, Keep: keep})
	must(t, err)
	return changed
}

// The admins hear of both dates while they have the plan, are reminded three
// days before the deletion, and the data goes on the day: once, with one line in
// the audit log.
func TestFreeEndsAndTheDataIsDeleted(t *testing.T) {
	w := sold(t, 1)
	lines, counted := logged(t), []addon.Count{}
	w.Count = func(_ context.Context, c addon.Count) { counted = append(counted, c) }
	if n := w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone.Add(time.Millisecond)}); n != 1 {
		t.Errorf("set for %d", n)
	}
	before := entity.FreePlan{Organizations: 1, Mail: true, Selling: true, Endings: []entity.FreeEnding{{EndsAt: theEnd, DeletesAt: thenGone, Organizations: 1, Untold: 1}}}
	if p, err := w.FreePlan(ctx); err != nil || !reflect.DeepEqual(p, before) {
		t.Errorf("shown as %+v, %v", p, err)
	}
	for _, tc := range []struct {
		after time.Duration
		want  []string
	}{
		{0, []string{bothDates("10: "+first, theEnd, thenGone)}}, {day, nil},
		{26 * day, []string{bothDates("10: "+reminder, theEnd, thenGone)}},
		{32 * day, []string{bothDates("10: "+reminder, theEnd, thenGone)}},
	} {
		w.bodies = nil
		if got := w.after(t, tc.after); !slices.Equal(got, tc.want) {
			t.Errorf("after %v: %q", tc.after, got)
		}
		for _, body := range w.bodies {
			for _, says := range []string{date(theEnd), "If it has no plan by " + date(thenGone), "cannot be undone", "everything is there as it was", "If you have teams"} {
				if !strings.Contains(body, says) {
					t.Errorf("does not say %q: %s", says, body)
				}
			}
			if strings.Contains(body, "stays for as long as") {
				t.Errorf("says that it stays: %s", body)
			}
		}
	}
	if b, err := w.Billing(ctx, ten); err != nil || !b.DeletesAt().Equal(thenGone) || b.Closed {
		t.Errorf("on Free they see %v, %v", b.DeletesAt(), err)
	}
	w.after(t, 33*day)
	w.tells(t, 33*day)
	if b, err := w.Billing(ctx, ten); err != nil || !b.DeletesAt().Equal(thenGone) || !b.Closed {
		t.Errorf("after it they see %v, closed %v, %v", b.DeletesAt(), b.Closed, err)
	}
	gone := thenGone.Sub(now)
	w.tells(t, gone-warningDue-time.Second)
	w.tells(t, gone-warningDue, warned(thenGone))
	if !strings.Contains(w.bodies[0], `The Free plan of your organization`) {
		t.Errorf("wrote %s", w.bodies[0])
	}
	w.spared(t, "a second before", gone-time.Second)
	w.dies(t, "on the day", gone)
	w.tells(t, gone+30*day)
	if len(w.emptied) != 1 || !reflect.DeepEqual(counted, []addon.Count{{Action: ActionFreeDeletion, UserID: 10}}) {
		t.Errorf("deleted %v, counted %+v", w.emptied, counted)
	}
	said := lines.String()
	if strings.Count(said, string(AuditDelete)) != 1 || !strings.Contains(said, "whose Free plan is over was deleted") || !strings.Contains(said, `"deletes_at":"`+thenGone.Format(time.RFC3339)) {
		t.Errorf("logged %s", said)
	}
	p, err := w.FreePlan(ctx)
	if want := (entity.FreePlan{Mail: true, Selling: true, Deleted: 1}); err != nil || !reflect.DeepEqual(p, want) {
		t.Errorf("shown as %+v, %v", p, err)
	}
	if b, err := w.Billing(ctx, ten); err != nil || !b.DataDeletedAt().Equal(thenGone) || !b.DeletesAt().IsZero() {
		t.Errorf("then they see %v, %v, %v", b.DataDeletedAt(), b.DeletesAt(), err)
	}
}

// Without a date for the data everything is said as before there could be one.
func TestFreeEndsAndTheDataStays(t *testing.T) {
	w := sold(t, 1)
	w.Deletes = true // is of subscriptions alone
	w.end(t, entity.EndFree{EndsAt: theEnd})
	w.bodies = nil
	if got := w.after(t, 0); !slices.Equal(got, []string{"10: " + first + whole(theEnd)}) {
		t.Errorf("told %q", got)
	}
	want := `The Free plan of your organization "Person 10’s organization" on https://app.example ends on ` + date(theEnd) + `.

Until then everything works as before.

After that, your organization can't be used until it has a plan. Choose one here:
https://app.example/settings?tab=addon-stripe-billing&organization=00000000001

Your data stays for as long as you have no plan. Each person in it can export their own data in the settings of their account, and the person who created the organization can delete it there. A plan can keep finished tasks for a limited time; the page says so before you choose.
`
	if w.bodies[0] != want {
		t.Errorf("wrote %s", w.bodies[0])
	}
	w.after(t, 26*day)
	w.after(t, 32*day)
	w.after(t, 33*day)
	w.canceledAnew(ctx)
	w.spared(t, "without a date", 400*day)
	if len(w.mails) != 0 || w.row(t, 1).Status != model.StatusFreeEnded {
		t.Errorf("told %q, %+v", w.mails, w.row(t, 1))
	}
	// While it has no date the Plans page has Free still, to set one.
	if p := w.get(t, entity.PlanFree); p.ID != entity.PlanFree {
		t.Error("the plan is gone from the page")
	}
}

// What an admin of the server cannot set.
func TestFreeDeletionIsRefused(t *testing.T) {
	w := sold(t, 1)
	refuses := func(why, field string, e entity.EndFree) {
		t.Helper()
		var wrong entity.WrongError
		if _, err := w.EndFree(ctx, e); !errors.As(err, &wrong) || wrong.Field != field {
			t.Errorf("%s: %v", why, err)
		}
	}
	refuses("within two weeks", "deletesAt", entity.EndFree{EndsAt: now.Add(8 * day), DeletesAt: now.Add(keeps - time.Second)})
	refuses("before the end", "deletesAt", entity.EndFree{EndsAt: theEnd, DeletesAt: theEnd.Add(-time.Second)})
	w.noMail = true
	refuses("without email", "deletesAt", entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	if _, err := w.DeleteFree(ctx, entity.DeleteFree{DeletesAt: thenGone}); err == nil {
		t.Error("without email, after the end")
	}
	w.noMail = false
	w.repo.fails = "ListPlans"
	if _, err := w.EndFree(ctx, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone}); !errors.Is(err, down) {
		t.Errorf("the plans are not read: %v", err)
	}
	w.repo.fails = ""
	if got := w.row(t, 1); got.FreeEndsAt != nil || got.FreeDeletesAt != nil {
		t.Errorf("set all the same: %+v", got)
	}
	w = onFree(t, 1)
	refuses("with nothing on sale", "deletesAt", entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	// Taking the end back takes the other with it, whatever is asked.
	w = sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	if n := w.end(t, entity.EndFree{DeletesAt: thenGone}); n != 1 {
		t.Errorf("taken back for %d", n)
	}
	if got := w.row(t, 1); got.FreeEndsAt != nil || got.FreeDeletesAt != nil {
		t.Errorf("a date is left: %+v", got)
	}
}

// The end moves by itself while the date for the data is near, which stays. Only
// of those that have it: nobody else gets one so near.
func TestFreeEndMovesWithTheDeletionNear(t *testing.T) {
	w := sold(t, 1, 2)
	ends, gone := now.Add(20*day), now.Add(27*day)
	w.end(t, entity.EndFree{EndsAt: ends, DeletesAt: gone, OrganizationID: 1})
	w.after(t, 0)
	w.at = now.Add(15 * day)
	moved := now.Add(23 * day)
	var wrong entity.WrongError
	if _, err := w.EndFree(ctx, entity.EndFree{EndsAt: moved, DeletesAt: gone, WasDeletes: gone}); !errors.As(err, &wrong) || wrong.Field != "deletesAt" {
		t.Errorf("for all: %v", err)
	}
	if n := w.end(t, entity.EndFree{EndsAt: moved, DeletesAt: gone, Was: ends, WasDeletes: gone}); n != 1 {
		t.Errorf("moved for %d", n)
	}
	w.after(t, 15*day)
	if got := w.row(t, 1); !got.FreeEndsAt.Equal(moved) || !got.FreeDeletesAt.Equal(gone) || !got.FreeDeletesTold.Equal(gone) {
		t.Errorf("it ends at %v, and the data goes at %v, told %v", got.FreeEndsAt, got.FreeDeletesAt, got.FreeDeletesTold)
	}
}

// The date for the data can be set, moved and taken back by itself, also when the
// end is near: each is told, and the end stands.
func TestFreeDeletionMoves(t *testing.T) {
	w := sold(t, 1)
	near := now.Add(8 * day)
	w.end(t, entity.EndFree{EndsAt: near})
	w.after(t, 0)
	set := func(deletes, was time.Time) {
		t.Helper()
		if n := w.end(t, entity.EndFree{EndsAt: near, DeletesAt: deletes, Was: near, WasDeletes: was}); n != 1 {
			t.Errorf("set for %d", n)
		}
	}
	w.at = now.Add(3 * day)
	a, b := now.Add(20*day), now.Add(25*day)
	set(a, time.Time{})
	if got := w.after(t, 3*day); !slices.Equal(got, []string{bothDates("10: "+first, near, a)}) {
		t.Errorf("set: %q", got)
	}
	set(b, a)
	if got := w.after(t, 4*day); !slices.Equal(got, []string{bothDates("10: "+first, near, b)}) {
		t.Errorf("moved: %q", got)
	}
	set(time.Time{}, b)
	w.bodies = nil
	if got := w.after(t, 5*day); !slices.Equal(got, []string{"10: " + first + whole(near)}) || !strings.Contains(w.bodies[0], "That does not happen.") {
		t.Errorf("taken back: %q, %q", got, w.bodies)
	}
	if got := w.row(t, 1); !got.FreeEndsAt.Equal(near) {
		t.Errorf("the end moved to %v", got.FreeEndsAt)
	}
	// It goes on after all: then they hear of the data only if they were told.
	set(a, time.Time{})
	w.after(t, 5*day)
	w.end(t, entity.EndFree{OrganizationID: 1})
	w.bodies = nil
	if got := w.after(t, 6*day); !slices.Equal(got, []string{"10: " + stays}) || !strings.Contains(w.bodies[0], "Your data is not deleted.") {
		t.Errorf("both taken back: %q, %q", got, w.bodies)
	}
}

// Nobody loses their data on a date that no email named: whoever is told late
// has two weeks from then.
func TestFreeDeletionWaitsForTheEmail(t *testing.T) {
	w := sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd})
	w.after(t, 0)
	a, b := now.Add(35*day), now.Add(60*day)
	w.unreachable = map[int64]bool{10: true}
	set := func(deletes time.Time) {
		t.Helper()
		w.end(t, entity.EndFree{EndsAt: theEnd, Was: theEnd, DeletesAt: deletes, OrganizationID: 1})
	}
	set(a)
	w.after(t, day)
	// Another one and back again: the first may never have arrived.
	set(b)
	set(a)
	delete(w.unreachable, 10)
	late := fullHour(now.Add(30*day + keeps))
	if got := w.after(t, 30*day); !slices.Equal(got, []string{bothDates("10: "+reminder, theEnd, late)}) && !slices.Equal(got, []string{bothDates("10: "+first, theEnd, late)}) {
		t.Errorf("told late: %q", got)
	}
	if got := w.row(t, 1); !got.FreeDeletesAt.Equal(late) || !got.FreeDeletesTold.Equal(late) {
		t.Errorf("stands at %v, told %v", got.FreeDeletesAt, got.FreeDeletesTold)
	}

	// Free ends while nobody heard of the other date: they hear of it then.
	for name, silence := range map[string]func(w *world, on bool){
		"no email at all": func(w *world, on bool) { w.noMail = on },
		"no address":      func(w *world, on bool) { w.homeless = map[int64]bool{10: on} },
	} {
		w = sold(t, 1)
		w.end(t, entity.EndFree{EndsAt: theEnd})
		w.after(t, 0)
		w.after(t, 26*day)
		w.after(t, 32*day)
		set(now.Add(47 * day))
		silence(w, true)
		w.after(t, 32*day)
		w.after(t, 33*day)
		w.spared(t, name, 47*day)
		w.spared(t, name, 60*day)
		if got := w.row(t, 1); got.Status != model.StatusFreeEnded || got.CanceledDeletesAt != nil {
			t.Errorf("%s: %+v", name, got)
		}
		if p, err := w.FreePlan(ctx); err != nil || p.Ended[0].Untold != 1 {
			t.Errorf("%s: shown as %+v, %v", name, p, err)
		}
		silence(w, false)
		w.tells(t, 61*day, freeOver)
		w.deletes(t, inFull(61*day+keeps))
		if !strings.Contains(w.bodies[0], "The Free plan of your organization") || !strings.Contains(w.bodies[0], "Its data is deleted from "+date(inFull(61*day+keeps))) {
			t.Errorf("%s: wrote %s", name, w.bodies[0])
		}
		w.spared(t, name+", told", 61*day+keeps-time.Hour)
	}

	// The end goes first where nobody was told of either: the data never goes
	// before it.
	w = sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(week), DeletesAt: now.Add(keeps)})
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET free_deletes_told = free_deletes_at").Error)
	w.after(t, 30*day)
	if got := w.row(t, 1); got.FreeEndsAt.After(*got.FreeDeletesAt) || got.FreeEndsAt.Before(now.Add(37*day)) {
		t.Errorf("ends at %v, deleted at %v", got.FreeEndsAt, got.FreeDeletesAt)
	}
}

// An email that the mail server gave no answer for is sent again, and does not
// count as told.
func TestFreeDeletionWithoutAnAnswer(t *testing.T) {
	w := sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd})
	w.after(t, 0)
	email := w.Email
	w.Email = func(context.Context, int64, string, string) error { return errSilent }
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone, OrganizationID: 1})
	w.after(t, time.Hour)
	if got := w.row(t, 1); got.FreeDeletesTold != nil || got.FreeTold != model.ToldFirst {
		t.Errorf("told %v, %d", got.FreeDeletesTold, got.FreeTold)
	}
	w.Email = email
	if got := w.after(t, 26*time.Hour); !slices.Equal(got, []string{bothDates("10: "+first, theEnd, thenGone)}) {
		t.Errorf("a day later: %q", got)
	}
}

// Without email nobody hears of a date, whatever falls due: they are told of it
// once there is email again, and have the full time from then on.
func TestFreeDeletionIsUntoldWithoutEmail(t *testing.T) {
	w := sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd})
	w.after(t, 0)
	soon := theEnd.Add(day)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: soon, Was: theEnd})
	w.noMail = true
	for _, d := range []time.Duration{26 * day, 32 * day, 33 * day} {
		if got := w.after(t, d); len(got) != 0 {
			t.Errorf("after %v: %q", d, got)
		}
		if got := w.row(t, 1); got.FreeDeletesTold != nil || got.CanceledDeletesAt != nil {
			t.Errorf("after %v it counts as told: %v, %v", d, got.FreeDeletesTold, got.CanceledDeletesAt)
		}
	}
	w.noMail = false
	w.tells(t, 60*day, freeOver)
	w.deletes(t, fullHour(now.Add(60*day+keeps)))
}

// They went on with a subscription that was made in Stripe by hand after Free.
// Once that is over they are told anew, with the full time.
func TestFreeDeletionAfterAHandMadeSubscription(t *testing.T) {
	w := leaving(t, 1)
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(map[string]any{"customer_id": "cus_1", "stripe_account": stripetest.Account + " sandbox"}).Error)
	theirs := sub("active")
	theirs.ID, theirs.Price = "sub_hand", "price_hand"
	w.stripe.Hold("cus_1", theirs)
	w.at = now.Add(35 * day)
	if s, err := w.Refresh(ctx, 1); err != nil || !s.UnknownPrice {
		t.Fatalf("read as %+v, %v", s, err)
	}
	w.stripe.Hold("cus_1")
	at := thenGone.Add(-day).Sub(now)
	w.at = now.Add(at)
	if s, err := w.Refresh(ctx, 1); err != nil || !s.IsFreeOver() {
		t.Fatalf("then as %+v, %v", s, err)
	}
	w.tells(t, at, freeOver)
	w.spared(t, "on the old day", thenGone.Sub(now))
	w.deletes(t, fullHour(now.Add(at+keeps)))
}

// After the end the date is set, moved and taken back for all that have the same
// one, and each time they have two weeks.
func TestDeleteFree(t *testing.T) {
	w := sold(t, 1, 2)
	w.end(t, entity.EndFree{EndsAt: theEnd})
	for _, d := range []time.Duration{0, 26 * day, 32 * day, 33 * day} {
		w.after(t, d)
	}
	lines := logged(t)
	ended := func(want ...entity.FreeEnding) {
		t.Helper()
		if p, err := w.FreePlan(ctx); err != nil || !reflect.DeepEqual(p.Ended, want) {
			t.Errorf("shown as %+v, %v", p.Ended, err)
		}
	}
	ended(entity.FreeEnding{Organizations: 2})
	if _, err := w.DeleteFree(ctx, entity.DeleteFree{DeletesAt: w.at.Add(keeps - time.Second)}); err == nil {
		t.Error("a date within two weeks is set")
	}
	a, b := now.Add(60*day), now.Add(70*day)
	if n := w.deleteFree(t, entity.DeleteFree{DeletesAt: a}); n != 2 {
		t.Errorf("set for %d", n)
	}
	ended(entity.FreeEnding{DeletesAt: a, Organizations: 2, Untold: 2})
	other := "20: Your Free plan has ended"
	w.tells(t, 34*day, freeOver, other)
	w.deletes(t, a)
	ended(entity.FreeEnding{DeletesAt: a, Organizations: 2})
	for _, d := range []entity.DeleteFree{{DeletesAt: a, Was: a}, {DeletesAt: b, Was: b.Add(day)}} {
		if n := w.deleteFree(t, d); n != 0 {
			t.Errorf("%+v changes %d", d, n)
		}
	}
	w.deleteFree(t, entity.DeleteFree{DeletesAt: b, Was: a})
	w.tells(t, 35*day, freeOver, other)
	w.deletes(t, b)
	// Also of those who were reminded, right before.
	w.told(t, 67*day)
	w.deleteFree(t, entity.DeleteFree{Was: b})
	w.tells(t, 69*day, neverDeleted, "20: Your data is not deleted")
	w.deletes(t, time.Time{})
	w.spared(t, "taken back", 90*day)
	ended(entity.FreeEnding{Organizations: 2})
	// One that is on its way as it is taken back counts as told.
	w.deleteFree(t, entity.DeleteFree{DeletesAt: now.Add(120 * day)})
	w.repo.telling = func() { w.deleteFree(t, entity.DeleteFree{Was: now.Add(120 * day)}) }
	w.told(t, 91*day)
	w.tells(t, 91*day)
	if got := w.told(t, 92*day); len(got) != 0 {
		t.Errorf("told again: %q", got)
	}
	if said := lines.String(); strings.Count(said, string(AuditDeleteFree)) != 5 || !strings.Contains(said, `"before":"`+a.Format(time.RFC3339)) || !strings.Contains(said, "stays after all") {
		t.Errorf("logged %s", said)
	}
	w.repo.fails = "SaveFreeDeletion"
	if _, err := w.DeleteFree(ctx, entity.DeleteFree{Was: a}); !errors.Is(err, down) {
		t.Errorf("not saved: %v", err)
	}
}

// Nothing goes while there is a plan, a trial, a payment page, an unpaid invoice
// or no clear answer, nor of whom nothing is decided, that an admin exempted, or
// that is root's.
func TestFreeDeletionSpares(t *testing.T) {
	gone := thenGone.Sub(now)
	over := sub("canceled")
	over.Ended = now.Unix()
	bought := func(w *world, subs ...stripetest.Subscription) {
		must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(map[string]any{"customer_id": "cus_1", "stripe_account": stripetest.Account + " sandbox", "subscription_id": "sub_1"}).Error)
		w.stripe.Hold("cus_1", subs...)
	}
	owes := over
	// Behind the newest one, which nobody has to pay.
	owes.Paid = []stripetest.Invoice{{At: 9, Void: true}, {At: 8}, {At: 7, PaidAt: 7}}
	for why, tc := range map[string]struct {
		change func(w *world)
		// clear has it go an hour later; nil where it never does.
		clear func(w *world)
	}{
		"they have a plan":          {func(w *world) { bought(w, sub("active")) }, nil},
		"they are on a trial":       {func(w *world) { bought(w, sub("trialing")) }, nil},
		"a payment is late":         {func(w *world) { bought(w, sub("past_due")) }, nil},
		"it is unpaid":              {func(w *world) { bought(w, sub("unpaid")) }, nil},
		"another product's runs":    {func(w *world) { s := sub("active"); s.Foreign = true; bought(w, s) }, nil},
		"one is unfinished":         {func(w *world) { bought(w, sub("incomplete")) }, func(w *world) { w.stripe.Hold("cus_1") }},
		"an invoice is open":        {func(w *world) { bought(w, owes) }, nil},
		"the invoices are not read": {func(w *world) { bought(w, over); w.stripe.BreakRead("/v1/invoices", 503) }, func(*world) {}},
		"Stripe is away":            {func(w *world) { bought(w); w.stripe.Fail(500) }, func(w *world) { w.stripe.Fail(0) }},
		"another account's": {func(w *world) {
			bought(w)
			must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = 'acct_other'").Error)
		}, nil},
		"nothing is decided": {func(w *world) { must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET reopened = ?", true).Error) }, nil},
		"a page is open": {func(w *world) {
			must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET checkout_plan_id = 2, payable_until = ?", w.at.Add(100*day)).Error)
		}, nil},
		"it is exempt":    {func(w *world) { w.keep(t, 1, true) }, nil},
		"the date is off": {func(w *world) { w.deleteFree(t, entity.DeleteFree{Was: thenGone}) }, nil},
		"nothing is on sale": {func(w *world) {
			must(t, w.change(t, entity.PlanPro, func(p *entity.Plan) { p.State = entity.PlanOffSale }))
		}, nil},
		"root is an admin":    {func(w *world) { w.member(t, 1, addon.RootAccountID, 1) }, nil},
		"there is no email":   {func(w *world) { w.noMail = true }, nil},
		"no account is known": {func(w *world) { w.repo.fails = "AccountOf" }, func(w *world) { w.repo.fails = "" }},
	} {
		w := lastDay(t, 1)
		tc.change(w)
		w.at = now.Add(gone)
		_ = w.seeToCanceled(ctx)
		if w.gone(t, 1) || len(w.emptied) != 0 {
			t.Errorf("%s: deleted", why)
		}
		if tc.clear == nil {
			w.at = now.Add(gone + time.Hour)
			_ = w.seeToCanceled(ctx)
			if w.gone(t, 1) {
				t.Errorf("%s: deleted an hour later", why)
			}
			continue
		}
		tc.clear(w)
		w.dies(t, "once clear after "+why, gone+time.Hour)
	}
	// One that had a subscription long before, and nothing is open of it.
	w := lastDay(t, 1)
	bought(w, over)
	w.dies(t, "an old subscription", gone)
}

// Nobody is exempt by halves: what is under way when an admin exempts one stops.
func TestFreeIsKeptWhileItIsDeleted(t *testing.T) {
	w := lastDay(t, 1)
	w.emptying = func() { w.emptying = nil; w.keep(t, 1, true) }
	w.spared(t, "exempted at the last moment", thenGone.Sub(now))
	if got := w.row(t, 1); got.Status != model.StatusFree || !got.FreeKept {
		t.Errorf("left %+v", got)
	}
	// Once a part is deleted it is too late, and nothing is changed.
	w = lastDay(t, 1)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_emptied_at = ?", now).Error)
	if changed, err := w.KeepFree(ctx, entity.KeepFree{OrganizationID: 1, Keep: true}); changed || !errors.Is(err, entity.ErrEmptying) {
		t.Errorf("exempted %v, %v", changed, err)
	}
	if got := w.row(t, 1); got.FreeKept || got.Status != model.StatusFreeEnded {
		t.Errorf("left %+v", got)
	}
}

func TestKeepFree(t *testing.T) {
	w := sold(t, 1, 2, 3, 4)
	lines := logged(t)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	w.after(t, 0)
	if !w.keep(t, 1, true) || w.keep(t, 1, true) {
		t.Error("exempt twice, or not at all")
	}
	if got := w.after(t, day); !slices.Equal(got, []string{"10: " + stays}) {
		t.Errorf("told %q", got)
	}
	// No date for all reaches it, nor one for it alone.
	for _, e := range []entity.EndFree{{EndsAt: theEnd.Add(day), DeletesAt: thenGone.Add(day)}, {EndsAt: theEnd, OrganizationID: 1}} {
		w.end(t, e)
	}
	if got := w.row(t, 1); got.FreeEndsAt != nil || got.FreeDeletesAt != nil || !got.FreeKept {
		t.Errorf("it ends: %+v", got)
	}
	p, err := w.FreePlan(ctx)
	if err != nil || p.Kept != 1 || p.Organizations != 3 {
		t.Errorf("shown as %+v, %v", p, err)
	}
	if got := w.get(t, entity.PlanFree); got.Organizations != 4 {
		t.Errorf("%d have Free", got.Organizations)
	}
	// Whose plan is over gets it back, and hears so; so does one that never had
	// a plan or whose subscription ended, which knows of nothing.
	for _, d := range []time.Duration{day, 27 * day, 33 * day, 34 * day} {
		w.after(t, d)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, canceled_told = 0, canceled_deletes_at = NULL, free_deletes_at = NULL WHERE organization_id = 3", model.StatusNone).Error,
		w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, canceled_told = 0, canceled_deletes_at = NULL, free_deletes_at = NULL WHERE organization_id = 4", model.StatusEnded).Error)
	opened := w.opened
	for _, id := range []int64{2, 3, 4} {
		if !w.keep(t, id, true) {
			t.Errorf("%d is not exempt", id)
		}
		if got := w.row(t, id); got.Status != model.StatusFree || got.PlanID != entity.PlanFree || !got.FreeKept || got.EndedAt != nil || got.CanceledTold != model.CanceledUntold || got.CanceledNoticeAt != 0 {
			t.Errorf("%d is left as %+v", id, got)
		}
	}
	if w.opened == opened {
		t.Error("they are closed still")
	}
	w.bodies = nil
	if got := w.after(t, 35*day); !slices.Equal(got, []string{"20: " + stays}) || !strings.Contains(w.bodies[0], "Your data is not deleted.") {
		t.Errorf("told %q, %q", got, w.bodies)
	}
	w.spared(t, "they are exempt", 100*day)
	// Exempt no more, it is on Free like any other.
	if !w.keep(t, 2, false) || w.keep(t, 2, false) {
		t.Error("exempt no more twice, or not at all")
	}
	if n := w.end(t, entity.EndFree{EndsAt: now.Add(200 * day)}); n != 1 {
		t.Errorf("an end is for %d", n)
	}
	// One whose subscription ended since is exempt still, and gets Free again.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = 4", model.StatusEnded).Error)
	if !w.keep(t, 4, true) || w.row(t, 4).Status != model.StatusFree {
		t.Errorf("without a plan: %+v", w.row(t, 4))
	}
	// Whoever pays keeps what they have.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, free_kept = ? WHERE organization_id = 4", model.StatusActive, false).Error)
	if w.keep(t, 4, true) || w.keep(t, 99, true) {
		t.Error("one with a subscription, or nobody, is exempt")
	}
	if said := lines.String(); strings.Count(said, string(AuditKeepFree)) != 6 || strings.Count(said, `"keep":false`) != 1 {
		t.Errorf("logged %s", said)
	}
	for _, fails := range []string{"GetByOrganization", "SaveFreeEnd", "SaveFreeKept"} {
		w := sold(t, 1)
		w.repo.fails = fails
		if changed, err := w.KeepFree(ctx, entity.KeepFree{OrganizationID: 1, Keep: true}); changed || !errors.Is(err, down) {
			t.Errorf("%s: %v, %v", fails, changed, err)
		}
	}
	for _, fails := range []string{"SaveFreeGiven", "ForgetCanceled"} {
		w := leaving(t, 1)
		w.repo.fails = fails
		if changed, err := w.KeepFree(ctx, entity.KeepFree{OrganizationID: 1, Keep: true}); changed || !errors.Is(err, down) {
			t.Errorf("%s: %v, %v", fails, changed, err)
		}
	}
}

// Root's organization is never closed, and nothing of it is deleted: no email
// says so.
func TestFreeEndsForRoot(t *testing.T) {
	w := sold(t, 1)
	w.member(t, 1, addon.RootAccountID, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	for _, mail := range w.after(t, 0) {
		if !strings.HasSuffix(mail, first+whole(theEnd)) {
			t.Errorf("told %q", mail)
		}
	}
	if got := w.row(t, 1); got.FreeDeletesAt != nil {
		t.Errorf("deleted at %v", got.FreeDeletesAt)
	}
	for _, d := range []time.Duration{26 * day, 32 * day, 33 * day} {
		w.after(t, d)
	}
	if n := w.deleteFree(t, entity.DeleteFree{DeletesAt: now.Add(60 * day)}); n != 0 {
		t.Errorf("a date for %d", n)
	}
	w.end(t, entity.EndFree{})
	w = sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	w.repo.fails = "ListAdmins"
	if got := w.after(t, 0); got != nil {
		t.Errorf("who its admins are is not known, and told %q", got)
	}
}

// Many have the same day. They go four at a time, each five minutes, and what
// else is due goes on in between; those that a subscription's end is of have
// their own pace.
func TestFreeDeletionPace(t *testing.T) {
	ids := []int64{}
	for id := range int64(11) {
		ids = append(ids, id+1)
	}
	w := lastDay(t, ids...)
	lines := logged(t)
	day0 := thenGone.Sub(now)
	for i, want := range []int{4, 4, 8, 11, 11} {
		at := day0 + []time.Duration{0, time.Minute, 5 * time.Minute, 10 * time.Minute, day}[i]
		if got := w.told(t, at); len(w.emptied) != want || len(got) != 0 {
			t.Errorf("after %v: deleted %v, told %q", at, w.emptied, got)
		}
	}
	if said := lines.String(); !strings.Contains(said, `"organizations":7,"most_at_once":4`) || strings.Count(said, string(AuditDelete)) != 11 {
		t.Errorf("logged %s", said)
	}
	for _, id := range ids {
		if !w.gone(t, id) {
			t.Errorf("%d is left", id)
		}
	}

	// While another server is at one, this one asks again for a moment, and
	// then waits for the next time.
	busy := func(w *world, until time.Time) {
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_deleting_at = ?, canceled_notice_at = ? WHERE organization_id = 2", w.at, until.Unix()).Error)
	}
	w = lastDay(t, 1, 2, 3)
	w.at = now.Add(day0)
	busy(w, w.at.Add(later))
	w.told(t, day0)
	if len(w.emptied) != 0 {
		t.Errorf("beside another: deleted %v", w.emptied)
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_deleting_at = NULL WHERE organization_id = 2").Error)
	w.told(t, day0+5*time.Minute)
	if len(w.emptied) != 2 {
		t.Errorf("then: deleted %v", w.emptied)
	}
	w = lastDay(t, 1, 2, 3)
	w.at = now.Add(day0)
	busy(w, w.at.Add(later))
	w.Pause = time.Hour
	stopped, stop := context.WithCancel(ctx)
	time.AfterFunc(50*time.Millisecond, stop)
	if err := w.seeToCanceled(stopped); err == nil && len(w.emptied) != 0 {
		t.Errorf("a server that stops: %v, deleted %v", err, w.emptied)
	}
}

func TestFreeOrganizations(t *testing.T) {
	w := sold(t, 1, 2, 3)
	w.keep(t, 3, true)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone, OrganizationID: 2})
	got, err := w.FreeOrganizations(ctx, 0)
	want := entity.FreeOrganizations{Count: 3, Organizations: []entity.FreeOrganization{
		{ID: 2, Name: "Person 20’s organization", Admins: []string{"20@example.com"}, Status: entity.StatusFree, EndsAt: theEnd, DeletesAt: thenGone},
		{ID: 1, Name: "Person 10’s organization", Admins: []string{"10@example.com"}, Status: entity.StatusFree},
		{ID: 3, Name: "Person 30’s organization", Admins: []string{"30@example.com"}, Status: entity.StatusFree, Kept: true},
	}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := w.FreeOrganizations(ctx, 2); err != nil || got.Count != 3 || len(got.Organizations) != 2 || got.Organizations[1].ID != 1 {
		t.Errorf("the first two: %+v, %v", got, err)
	}
	for _, fails := range []string{"ListFree", "ListAdminsOf"} {
		w.repo.fails = fails
		if _, err := w.FreeOrganizations(ctx, 0); !errors.Is(err, down) {
			t.Errorf("%s: %v", fails, err)
		}
	}
	for _, fails := range []string{"ListFreeDeletions", "ListPlans"} {
		w.repo.fails = fails
		if _, err := w.FreePlan(ctx); !errors.Is(err, down) {
			t.Errorf("%s: %v", fails, err)
		}
	}
	w.repo.fails, w.nobody = "", down
	if _, err := w.FreeOrganizations(ctx, 0); !errors.Is(err, down) {
		t.Errorf("without the addresses: %v", err)
	}
	w.nobody, w.nameless = nil, down
	if _, err := w.FreeOrganizations(ctx, 0); !errors.Is(err, down) {
		t.Errorf("without the names: %v", err)
	}
}

// Whatever was deleted before is looked at when Free ends: they may have worked
// since.
func TestFreeEndsAfterADeletion(t *testing.T) {
	for has, want := range map[bool]model.CanceledTold{true: model.CanceledToldDate, false: model.CanceledDeleted} {
		w := sold(t, 1)
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET canceled_deleted_at = ?", now.Add(-day)).Error)
		w.nothing = !has
		w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
		for _, d := range []time.Duration{0, 26 * day, 32 * day, 33 * day} {
			w.after(t, d)
		}
		w.tells(t, 33*day)
		if got := w.row(t, 1); got.CanceledTold != want || (got.CanceledDeletedAt == nil) != has {
			t.Errorf("with data %v: %+v", has, got)
		}
	}
	// The date was taken back as Free ended, and nobody could be told before.
	w := sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	w.after(t, 0)
	w.after(t, 26*day)
	w.after(t, 32*day)
	w.noMail = true
	w.end(t, entity.EndFree{EndsAt: theEnd, Was: theEnd, WasDeletes: thenGone})
	w.after(t, 33*day)
	w.noMail = false
	w.tells(t, 34*day, neverDeleted)
	w.spared(t, "taken back", 60*day)
}

const otherName = "If an earlier email has another name for this plan, it is the same one."

// called has an admin give the plan another name.
func (w *world) called(t *testing.T, name string) {
	t.Helper()
	must(t, w.change(t, entity.PlanFree, func(p *entity.Plan) { p.Name = name }))
}

// A plan that was named anew before anybody was told goes by that name in every
// email, and in none by the first one.
func TestFreeByAnotherName(t *testing.T) {
	w := sold(t, 1)
	w.called(t, "Beta")
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	w.after(t, 0)
	// Moving the dates is no other name either.
	w.bodies = nil
	theEnd, thenGone := theEnd.Add(day), thenGone.Add(day)
	w.end(t, entity.EndFree{EndsAt: theEnd, DeletesAt: thenGone})
	var subjects, bodies []string
	keep := func() { subjects, bodies = append(subjects, w.mails...), append(bodies, w.bodies...) }
	for _, d := range []time.Duration{time.Hour, 27 * day, 33 * day, 34 * day} {
		w.bodies = nil
		w.after(t, d)
		keep()
	}
	if b, err := w.Billing(ctx, ten); err != nil || b.Status != entity.StatusFreeEnded || b.Plan.Name != "Beta" {
		t.Errorf("after it they see %+v, %v", b.Plan, err)
	}
	w.bodies = nil
	w.told(t, thenGone.Sub(now)-warningDue)
	keep()
	if want := []string{
		bothDates("10: Your Beta plan ends on ", theEnd, thenGone), bothDates("10: Reminder: your Beta plan ends on ", theEnd, thenGone), bothDates("10: Reminder: your Beta plan ends on ", theEnd, thenGone), warned(thenGone),
	}; !slices.Equal(subjects, want) {
		t.Errorf("told %q", subjects)
	}
	for _, body := range bodies {
		if !strings.HasPrefix(body, "The Beta plan of your organization ") || strings.Contains(body, "Free") || strings.Contains(body, otherName) {
			t.Errorf("wrote %s", body)
		}
	}
}

// Whoever was told by the old name hears in each later email that it is the same
// plan, also when its date is taken back or it is over.
func TestFreeNamedAnewAfterTheFirstEmail(t *testing.T) {
	w := sold(t, 1, 2)
	w.end(t, entity.EndFree{EndsAt: theEnd})
	w.after(t, 0)
	w.at = now.Add(day)
	w.called(t, "Beta")
	says := func(when string, got []string, want string) {
		t.Helper()
		if len(got) == 0 || !strings.Contains(got[0], want) || !strings.Contains(w.bodies[0], otherName) {
			t.Errorf("%s: %q, %s", when, got, w.bodies)
		}
		w.bodies = nil
	}
	w.bodies = nil
	w.end(t, entity.EndFree{OrganizationID: 2})
	says("taken back", w.after(t, 2*day), "20: Your Beta plan goes on")
	// Whoever hears of an end for the first time after it knows no other name.
	w.organizations(t, 3)
	w.member(t, 3, 30, 1)
	_, err := w.Decide(ctx, entity.Decision{Free: true})
	must(t, err)
	w.end(t, entity.EndFree{EndsAt: theEnd, OrganizationID: 3})
	if got := w.after(t, 2*day); len(got) != 1 || strings.Contains(w.bodies[0], otherName) {
		t.Errorf("for the first time: %q, %s", got, w.bodies)
	}
	w.end(t, entity.EndFree{OrganizationID: 3})
	w.after(t, 2*day)
	w.bodies = nil
	says("a new end after it", func() []string {
		w.end(t, entity.EndFree{EndsAt: theEnd, OrganizationID: 2})
		return w.after(t, 2*day)
	}(), "20: Your Beta plan ends on ")
	w.end(t, entity.EndFree{OrganizationID: 2})
	w.after(t, 2*day)
	moved := theEnd.Add(day)
	w.end(t, entity.EndFree{EndsAt: moved, OrganizationID: 1})
	w.bodies = nil
	says("moved", w.after(t, 3*day), "10: Your Beta plan ends on ")
	says("a week before", w.after(t, 27*day), "10: Reminder: your Beta plan ends on ")
	says("a day before", w.after(t, 33*day), "10: Reminder: your Beta plan ends on ")
	w.after(t, 34*day)
	w.deleteFree(t, entity.DeleteFree{DeletesAt: thenGone.Add(week)})
	says("over", w.told(t, 34*day), "10: Your Beta plan has ended")
	says("before the deletion", w.told(t, thenGone.Add(week).Sub(now)-warningDue), "10: Your data is deleted from ")
	w.keep(t, 1, true)
	says("given back", w.after(t, thenGone.Add(week).Sub(now)-day), "10: Your Beta plan goes on")
}

// An email that the mail server took without an answer may have gone, with the
// old name in it.
func TestFreeNamedAnewAfterASilentEmail(t *testing.T) {
	w := sold(t, 1)
	send, forever := w.Email, make(chan struct{})
	t.Cleanup(func() { close(forever) })
	w.Email = func(context.Context, int64, string, string) error { <-forever; return nil }
	w.mailTime = 20 * time.Millisecond
	w.end(t, entity.EndFree{EndsAt: theEnd})
	w.after(t, 0)
	w.Email, w.mailTime = send, time.Minute
	w.at = now.Add(time.Hour)
	w.called(t, "Beta")
	if got := w.after(t, 2*day); len(got) != 1 || !strings.HasPrefix(got[0], "10: Your Beta plan ends on ") || !strings.Contains(w.bodies[0], otherName) {
		t.Errorf("told %q, %s", got, w.bodies)
	}
}

// Whoever heard of the end only after it is told of the new name as well.
func TestFreeNamedAnewAfterTheEnd(t *testing.T) {
	w := sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd})
	w.after(t, 0)
	w.after(t, 26*day)
	w.after(t, 32*day)
	w.after(t, 33*day)
	// As if the server had sent no email until here.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET free_told_at = NULL").Error)
	w.deleteFree(t, entity.DeleteFree{DeletesAt: thenGone.Add(week)})
	w.bodies = nil
	if got := w.told(t, 34*day); len(got) != 1 || strings.Contains(w.bodies[0], otherName) {
		t.Errorf("for the first time: %q, %s", got, w.bodies)
	}
	w.at = now.Add(35 * day)
	w.called(t, "Beta")
	w.bodies = nil
	if got := w.told(t, thenGone.Add(week).Sub(now)-warningDue); len(got) != 1 || !strings.Contains(w.bodies[0], otherName) {
		t.Errorf("before the deletion: %q, %s", got, w.bodies)
	}
}

// A server that saves the plan and leaves its name as it was says nothing of
// names.
func TestFreeSavedUnderItsFirstName(t *testing.T) {
	w := sold(t, 1)
	w.end(t, entity.EndFree{EndsAt: theEnd})
	w.after(t, 0)
	w.at = now.Add(day)
	must(t, w.change(t, entity.PlanFree, func(p *entity.Plan) { p.Description = "For now." }))
	w.bodies = nil
	if got := w.after(t, 26*day); !slices.Equal(got, []string{"10: " + reminder + whole(theEnd)}) || strings.Contains(w.bodies[0], otherName) {
		t.Errorf("told %q, %s", got, w.bodies)
	}
}
