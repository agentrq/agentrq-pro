// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

func (b *broken) ListFreeEndings(ctx context.Context) ([]model.FreeEnding, error) {
	if err := b.fail("ListFreeEndings"); err != nil {
		return nil, err
	}
	return b.Repository.ListFreeEndings(ctx)
}

func (b *broken) ListFreeOf(ctx context.Context, userID int64) ([]model.FreeOrganization, error) {
	if err := b.fail("ListFreeOf"); err != nil {
		return nil, err
	}
	return b.Repository.ListFreeOf(ctx, userID)
}

func (b *broken) SaveFreeEnd(ctx context.Context, which model.FreeWhich, dates model.FreeDates, now time.Time) (int64, error) {
	if err := b.fail("SaveFreeEnd"); err != nil {
		return 0, err
	}
	return b.Repository.SaveFreeEnd(ctx, which, dates, now)
}

func (b *broken) ListFreeDeletions(ctx context.Context) ([]model.FreeDeletion, error) {
	if err := b.fail("ListFreeDeletions"); err != nil {
		return nil, err
	}
	return b.Repository.ListFreeDeletions(ctx)
}

func (b *broken) ListFree(ctx context.Context, offset, most int) ([]model.FreeOrganization, int64, error) {
	if err := b.fail("ListFree"); err != nil {
		return nil, 0, err
	}
	return b.Repository.ListFree(ctx, offset, most)
}

func (b *broken) SaveFreeDeletion(ctx context.Context, was, deletesAt *time.Time, now time.Time) (int64, error) {
	if err := b.fail("SaveFreeDeletion"); err != nil {
		return 0, err
	}
	return b.Repository.SaveFreeDeletion(ctx, was, deletesAt, now)
}

func (b *broken) SaveFreeKept(ctx context.Context, organizationID int64, kept bool, now time.Time) (bool, error) {
	if err := b.fail("SaveFreeKept"); err != nil {
		return false, err
	}
	return b.Repository.SaveFreeKept(ctx, organizationID, kept, now)
}

func (b *broken) SaveFreeGiven(ctx context.Context, organizationID int64, free model.Subscription, now time.Time) (bool, error) {
	if err := b.fail("SaveFreeGiven"); err != nil {
		return false, err
	}
	return b.Repository.SaveFreeGiven(ctx, organizationID, free, now)
}

func (b *broken) ListFreeDue(ctx context.Context, now time.Time, most int) ([]model.Subscription, error) {
	if err := b.fail("ListFreeDue"); err != nil {
		return nil, err
	}
	return b.Repository.ListFreeDue(ctx, now, most)
}

func (b *broken) SaveFreeUntoldDue(ctx context.Context, now, after time.Time) error {
	if err := b.fail("SaveFreeUntoldDue"); err != nil {
		return err
	}
	b.anew = after
	return b.Repository.SaveFreeUntoldDue(ctx, now, after)
}

func (b *broken) ClaimFree(ctx context.Context, s model.Subscription, until time.Time) (bool, error) {
	if err := b.fail("ClaimFree"); err != nil {
		return false, err
	}
	mine, err := b.Repository.ClaimFree(ctx, s, until)
	return mine && !b.claimed, err
}

func (b *broken) SaveFreeTold(ctx context.Context, s model.Subscription, claimed time.Time) error {
	if err := b.fail("SaveFreeTold"); err != nil {
		return err
	}
	return b.Repository.SaveFreeTold(ctx, s, claimed)
}

func (b *broken) SaveFreeEnded(ctx context.Context, s model.Subscription, claimed time.Time) (bool, error) {
	if err := b.fail("SaveFreeEnded"); err != nil {
		return false, err
	}
	return b.Repository.SaveFreeEnded(ctx, s, claimed)
}

func (b *broken) ListAdmins(ctx context.Context, id int64) ([]int64, error) {
	if err := b.fail("ListAdmins"); err != nil {
		return nil, err
	}
	return b.Repository.ListAdmins(ctx, id)
}

func (b *broken) OrganizationName(ctx context.Context, id int64) (string, error) {
	if telling := b.telling; telling != nil {
		b.telling = nil
		telling()
	}
	if err := b.fail("OrganizationName"); err != nil {
		return "", err
	}
	return b.Repository.OrganizationName(ctx, id)
}

// onFree has organizations on the Free plan, each with an admin whose id is
// ten times its own.
func onFree(t *testing.T, ids ...int64) *world {
	t.Helper()
	w := planned(t)
	w.organizations(t, ids...)
	for _, id := range ids {
		w.member(t, id, 10*id, 1)
	}
	_, err := w.Decide(ctx, entity.Decision{Free: true})
	must(t, err)
	return w
}

// after sees to the Free plans at a time after now, and is the emails that
// went.
func (w *world) after(t *testing.T, d time.Duration) []string {
	t.Helper()
	w.at, w.mails = now.Add(d), nil
	must(t, w.seeToFree(ctx))
	return w.mails
}

func (w *world) row(t *testing.T, id int64) (row model.Subscription) {
	t.Helper()
	must(t, w.db.Take(&row, id).Error)
	return row
}

func (w *world) end(t *testing.T, e entity.EndFree) int64 {
	t.Helper()
	n, err := w.EndFree(ctx, e)
	must(t, err)
	return n
}

const first, reminder, stays = "Your Free plan ends on ", "Reminder: your Free plan ends on ", "Your Free plan goes on"

// The admins hear of the end at once, a week and a day before, each once, and
// after it the organization has no plan, and keeps its data.
func TestFreeEnds(t *testing.T) {
	w := onFree(t, 1, 2)
	w.member(t, 1, 11, 1)
	w.member(t, 1, 12, 2)
	lines := logged(t)
	ends := now.Add(30*day + time.Millisecond)
	if n := w.end(t, entity.EndFree{EndsAt: ends}); n != 2 {
		t.Errorf("set for %d", n)
	}
	on := ends.Format("January 2, 2006")
	for _, tc := range []struct {
		after time.Duration
		want  []string
	}{
		{0, []string{"10: " + first + on, "11: " + first + on, "20: " + first + on}}, {time.Hour, nil}, {23*day - time.Second, nil},
		{23 * day, []string{"10: " + reminder + on, "11: " + reminder + on, "20: " + reminder + on}}, {24 * day, nil},
		{29 * day, []string{"10: " + reminder + on, "11: " + reminder + on, "20: " + reminder + on}}, {30*day - time.Second, nil},
	} {
		if got := w.after(t, tc.after); !slices.Equal(got, tc.want) {
			t.Errorf("after %v: %q", tc.after, got)
		}
		if got := w.rows(t)[1]; got != isFree {
			t.Errorf("after %v it stands at %v", tc.after, got)
		}
	}
	if !strings.Contains(w.bodies[0], `"Person 10’s organization" on https://app.example ends on `+date(ends)) || !strings.Contains(w.bodies[0], "https://app.example/settings?tab=addon-stripe-billing") || !strings.Contains(w.bodies[0], "Your data stays for as long as you have no plan") {
		t.Errorf("wrote %s", w.bodies[0])
	}
	if got := w.after(t, 30*day); got != nil {
		t.Errorf("at the end: %q", got)
	}
	row := w.row(t, 1)
	if row.Status != model.StatusFreeEnded || row.FreeEndsAt != nil || !row.EndedAt.Equal(w.at) || row.FreeNoticeAt != 0 {
		t.Errorf("ended as %+v", row)
	}
	if s, err := w.Billing(ctx, entity.Buyer{UserID: 10, AccountID: 10}); err != nil || s.Status != entity.StatusFreeEnded || s.TrialUsed {
		t.Errorf("they see %+v, %v", s, err)
	}
	if said := lines.String(); strings.Count(said, string(AuditFreeEnded)) != 2 || strings.Count(said, string(AuditEndFree)) != 1 || !strings.Contains(said, `"organizations":2`) {
		t.Errorf("logged %s", said)
	}
}

// Until it has come, a date can be moved and taken back, for all, for one, or
// for those that end then.
func TestFreeEndMoves(t *testing.T) {
	w := onFree(t, 1, 2, 3)
	lines := logged(t)
	d30, d40, d50 := now.Add(30*day), now.Add(40*day), now.Add(50*day)
	w.end(t, entity.EndFree{EndsAt: d30})
	w.after(t, 0)
	w.end(t, entity.EndFree{EndsAt: d40, OrganizationID: 2})
	if got := w.after(t, day); !slices.Equal(got, []string{"20: " + first + d40.Format("January 2, 2006")}) {
		t.Errorf("moved for one: %q", got)
	}
	if n := w.end(t, entity.EndFree{EndsAt: d50, Was: d30}); n != 2 {
		t.Errorf("moved for %d", n)
	}
	p, err := w.FreePlan(ctx)
	if want := (entity.FreePlan{Organizations: 3, Mail: true, Endings: []entity.FreeEnding{{EndsAt: d40, Organizations: 1}, {EndsAt: d50, Organizations: 2, Untold: 2}}}); err != nil || !reflect.DeepEqual(p, want) {
		t.Errorf("shown as %+v, %v", p, err)
	}
	w.after(t, day)
	if n := w.end(t, entity.EndFree{OrganizationID: 1}); n != 1 {
		t.Errorf("taken back for %d", n)
	}
	if got := w.after(t, 2*day); !slices.Equal(got, []string{"10: " + stays}) {
		t.Errorf("taken back: %q", got)
	}
	if n := w.end(t, entity.EndFree{OrganizationID: 1}); n != 0 {
		t.Errorf("taken back twice: %d", n)
	}
	// One that nobody was told of yet needs no other word.
	w.end(t, entity.EndFree{EndsAt: d50, OrganizationID: 1})
	w.end(t, entity.EndFree{OrganizationID: 1})
	if got := w.after(t, 2*day); got != nil {
		t.Errorf("nobody knew, and heard: %q", got)
	}
	for _, id := range []int64{2, 3} {
		w.end(t, entity.EndFree{OrganizationID: id})
	}
	w.after(t, 3*day)
	if got := w.after(t, 60*day); got != nil || w.rows(t)[2] != isFree {
		t.Errorf("after the old dates: %q, %v", got, w.rows(t))
	}
	if said := lines.String(); !strings.Contains(said, `"before":"`+d30.Format(time.RFC3339)) || !strings.Contains(said, `"ends_at":"`+d40.Format(time.RFC3339)) || !strings.Contains(said, "stays after all") {
		t.Errorf("logged %s", said)
	}
	var wrong entity.WrongError
	if _, err := w.EndFree(ctx, entity.EndFree{EndsAt: w.at.Add(week - time.Second)}); !errors.As(err, &wrong) || wrong.Field != "endsAt" {
		t.Errorf("too soon: %v", err)
	}
}

// While the first email cannot go, the date waits: the plan ends a week after
// one went. For one admin that cannot be told the others are not told twice.
func TestFreeWaitsForTheEmail(t *testing.T) {
	w := onFree(t, 1)
	w.member(t, 1, 11, 1)
	w.unreachable = map[int64]bool{10: true, 11: true}
	lines := logged(t)
	w.end(t, entity.EndFree{EndsAt: now.Add(week)})
	for _, d := range []time.Duration{0, time.Minute, day, week, 9 * day} {
		if got := w.after(t, d); got != nil || w.rows(t)[1] != isFree {
			t.Errorf("after %v: %q, %v", d, got, w.rows(t))
		}
	}
	if !strings.Contains(lines.String(), "tried again in an hour") {
		t.Errorf("logged %s", lines)
	}
	delete(w.unreachable, 11)
	ends := now.Add(16*day + 2*time.Hour).Truncate(time.Hour)
	if got := w.after(t, 9*day+time.Hour); !slices.Equal(got, []string{"11: " + first + ends.Format("January 2, 2006")}) {
		t.Errorf("then: %q", got)
	}
	if row := w.row(t, 1); row.FreeEndsAt.Before(w.at.Add(week)) || row.FreeEndsAt.After(w.at.Add(week+time.Hour)) || row.FreeTold != model.ToldWeek {
		t.Errorf("it ends at %v, told %d", row.FreeEndsAt, row.FreeTold)
	}
	if got := w.after(t, 15*day); got != nil {
		t.Errorf("a second one at once: %q", got)
	}
	if got := w.after(t, 15*day+3*time.Hour); len(got) != 1 || !strings.Contains(got[0], reminder) {
		t.Errorf("a day before: %q", got)
	}
	if w.after(t, 17*day); w.rows(t)[1][0] != int16(model.StatusFreeEnded) {
		t.Errorf("at the end: %v", w.rows(t))
	}
}

// Without email nobody is told, and the date stands.
func TestFreeEndsWithoutEmail(t *testing.T) {
	w := onFree(t, 1, 2)
	w.noMail = true
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
	w.after(t, 0)
	w.end(t, entity.EndFree{OrganizationID: 2})
	if got := w.after(t, 7*day+time.Hour); got != nil || w.rows(t)[1] != isFree {
		t.Errorf("before: %q, %v", got, w.rows(t))
	}
	if got := w.after(t, 8*day); got != nil || w.rows(t)[1][0] != int16(model.StatusFreeEnded) || w.rows(t)[2] != isFree {
		t.Errorf("at the date: %q, %v", got, w.rows(t))
	}
}

// Who subscribed meanwhile has nothing that could end.
func TestFreeEndOfASubscriber(t *testing.T) {
	w := onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
	w.after(t, 0)
	must(t, w.db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumn("status", model.StatusActive).Error)
	if got := w.after(t, 9*day); got != nil {
		t.Errorf("told %q", got)
	}
	if row := w.row(t, 1); row.Status != model.StatusActive || row.FreeEndsAt != nil || row.FreeNoticeAt != 0 || row.FreeTold != model.ToldNothing {
		t.Errorf("left %+v", row)
	}
}

func TestFindFree(t *testing.T) {
	w := onFree(t, 1, 2, 3)
	w.member(t, 1, ada.UserID, 1)
	w.member(t, 2, ada.UserID, 2)
	ends := now.Add(20 * day)
	w.end(t, entity.EndFree{EndsAt: ends, OrganizationID: 1})
	if got, err := w.FindFree(ctx, "ada@example.com"); err != nil || !reflect.DeepEqual(got, []entity.FreeOrganization{{ID: 1, Name: "Person 10’s organization", Status: entity.StatusFree, EndsAt: ends}}) {
		t.Errorf("found %+v, %v", got, err)
	}
	if _, err := w.FindFree(ctx, "eve@example.com"); !errors.Is(err, entity.ErrNobody) {
		t.Errorf("nobody: %v", err)
	}
}

// Whatever fails, nothing ends, and it is done later.
func TestFreeWithoutADatabase(t *testing.T) {
	see := func(w *world) error { return w.seeToFree(ctx) }
	for fails, do := range map[string]func(w *world) error{
		"ListFreeEndings": func(w *world) error { _, err := w.FreePlan(ctx); return err },
		"ListFreeOf":      func(w *world) error { _, err := w.FindFree(ctx, "ada@example.com"); return err },
		"SaveFreeEnd":     func(w *world) error { _, err := w.EndFree(ctx, entity.EndFree{}); return err },
		"ListFreeDue":     see, "ClaimFree": see,
	} {
		w := onFree(t, 1)
		w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
		w.repo.fails = fails
		if err := do(w); !errors.Is(err, down) || w.mails != nil {
			t.Errorf("%s: %v, %q", fails, err, w.mails)
		}
	}
	for _, fails := range []string{"ListAdmins", "OrganizationName", "SaveFreeTold"} {
		w := onFree(t, 1)
		w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
		w.repo.fails = fails
		w.after(t, 0)
		w.repo.fails = ""
		if got := w.after(t, time.Minute); got != nil {
			t.Errorf("%s: at once again: %q", fails, got)
		}
		if got := w.after(t, time.Hour); len(got) != 1 {
			t.Errorf("%s: an hour later: %q", fails, got)
		}
	}
	// An end that is not saved comes an hour later.
	w := onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
	w.after(t, 0)
	w.repo.fails = "SaveFreeEnded"
	w.after(t, 8*day)
	w.repo.fails = ""
	if w.after(t, 8*day+time.Minute); w.rows(t)[1] != isFree {
		t.Errorf("not saved: %v", w.rows(t))
	}
	if w.after(t, 8*day+time.Hour); w.rows(t)[1][0] != int16(model.StatusFreeEnded) {
		t.Errorf("an hour later: %v", w.rows(t))
	}
	// Another server sees to it.
	w = onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
	w.repo.claimed = true
	if got := w.after(t, 0); got != nil {
		t.Errorf("claimed by another, and told %q", got)
	}
	w = onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
	stopped, stop := context.WithCancel(ctx)
	rows, err := w.repo.ListFreeDue(ctx, now, 1)
	must(t, err)
	stop()
	if err := w.seeToFree(stopped); len(rows) != 1 || err == nil || w.mails != nil {
		t.Errorf("a server that stops: %v, %q", err, w.mails)
	}
}

// A date that is set is told of at once, not only at the next round.
func TestFreeIsToldAtOnce(t *testing.T) {
	w := onFree(t, 1)
	told := make(chan struct{}, 4)
	w.Email = func(context.Context, int64, string, string) error { told <- struct{}{}; return nil }
	lines := logged(t)
	running, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); w.runNotices(running) }()
	hears := func() {
		t.Helper()
		select {
		case <-told:
		case <-time.After(10 * time.Second):
			t.Fatal("nobody is told")
		}
	}
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	hears()
	w.end(t, entity.EndFree{EndsAt: now.Add(40 * day)})
	w.end(t, entity.EndFree{EndsAt: now.Add(50 * day)})
	hears()
	stop()
	<-done

	w.repo.fails, w.Every = "ListFreeDue", time.Millisecond
	running, stop = context.WithCancel(ctx)
	done = make(chan struct{})
	go func() { defer close(done); w.runNotices(running) }()
	w.repo.twice(t)
	stop()
	<-done
	if n := strings.Count(lines.String(), "could not be seen to"); n < 2 {
		t.Errorf("tried %d times: %s", n, lines)
	}
}

// Who was told of a date hears that it is off, also when it was moved in
// between and nobody was told of that.
func TestFreeStaysAfterAMove(t *testing.T) {
	w := onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	w.after(t, 0)
	w.end(t, entity.EndFree{EndsAt: now.Add(40 * day)})
	w.end(t, entity.EndFree{})
	// Set and taken back again before the word of it went.
	w.end(t, entity.EndFree{EndsAt: now.Add(50 * day)})
	if p, err := w.FreePlan(ctx); err != nil || p.Endings[0].Untold != 1 {
		t.Errorf("told of the new date: %+v, %v", p, err)
	}
	w.end(t, entity.EndFree{})
	if got := w.after(t, day); !slices.Equal(got, []string{"10: " + stays}) {
		t.Errorf("told %q", got)
	}
	if got := w.after(t, 2*day); got != nil {
		t.Errorf("told again: %q", got)
	}
	// Without email the last date stands, whatever was told of another.
	w.end(t, entity.EndFree{EndsAt: w.at.Add(30 * day)})
	w.after(t, 2*day)
	w.end(t, entity.EndFree{EndsAt: w.at.Add(8 * day)})
	w.noMail = true
	w.after(t, 9*day+time.Hour)
	if row := w.row(t, 1); row.Status != model.StatusFree || row.FreeTold != model.ToldEarlier {
		t.Errorf("before the date: %+v", row)
	}
	if w.after(t, 10*day); w.rows(t)[1][0] != int16(model.StatusFreeEnded) {
		t.Errorf("at the date: %v", w.rows(t))
	}
}

// A mail server that takes a connection and says nothing holds nobody up, and
// neither does one address on which it does so.
func TestFreeWithASilentMailServer(t *testing.T) {
	w := onFree(t, 1, 2, 3, 4)
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day), OrganizationID: 4})
	w.after(t, 0)
	for id := range int64(3) {
		w.end(t, entity.EndFree{EndsAt: now.Add(30 * day), OrganizationID: id + 1})
	}
	var asked atomic.Int32
	forever := make(chan struct{})
	t.Cleanup(func() { close(forever) })
	w.Email = func(context.Context, int64, string, string) error { asked.Add(1); <-forever; return nil }
	// Long enough for a busy machine to send those that do not hang.
	w.mailTime = 100 * time.Millisecond
	w.after(t, 8*day)
	if rows := w.rows(t); asked.Load() != 2 || rows[1] != isFree || rows[3] != isFree || rows[4][0] != int16(model.StatusFreeEnded) {
		t.Errorf("asked %d times: %v", asked.Load(), rows)
	}
	// Those that nobody was asked about come before those that hang.
	var hangs sync.Map
	hangs.Store(int64(10), true)
	hangs.Store(int64(20), true)
	w.Email = func(_ context.Context, id int64, _, _ string) error {
		if _, does := hangs.Load(id); does {
			<-forever
			return nil
		}
		w.mails = append(w.mails, fmt.Sprint(id))
		return nil
	}
	if got := w.after(t, 8*day+soon); !slices.Equal(got, []string{"30"}) {
		t.Errorf("five minutes later: %v", got)
	}
	hangs.Delete(int64(20))
	if got := w.after(t, 8*day+later+soon); got != nil {
		t.Errorf("what hung may have gone, and went again after an hour: %v", got)
	}
	if got := w.after(t, 9*day+later); !slices.Equal(got, []string{"20"}) {
		t.Errorf("one address hangs: %v", got)
	}
	// So it is with two admins of one organization.
	w.member(t, 1, 15, 1)
	if got := w.after(t, 10*day+2*later); !slices.Equal(got, []string{"15"}) {
		t.Errorf("the other admin: %v", got)
	}
	// A server that stops does not wait for it either.
	w.end(t, entity.EndFree{EndsAt: now.Add(40 * day), OrganizationID: 1})
	w.mailTime, w.Grace, w.at = time.Hour, 20*time.Millisecond, now.Add(11*day)
	stopping, stop := context.WithCancel(ctx)
	w.Email = func(context.Context, int64, string, string) error { stop(); <-forever; return nil }
	if err := w.seeToFree(stopping); !errors.Is(err, context.Canceled) && err != nil {
		t.Errorf("stopped with %v", err)
	}
}

// An organization that nobody can be written to keeps Free, and the admins see
// that it is not told.
func TestFreeWithoutAnAddress(t *testing.T) {
	w := onFree(t, 1, 2, 3)
	w.homeless = map[int64]bool{10: true}
	must(t, w.db.Exec("DELETE FROM addon_authn_members WHERE organization_id = 3").Error)
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
	for _, d := range []time.Duration{0, 8 * day, 20 * day} {
		w.after(t, d)
	}
	if rows := w.rows(t); rows[1] != isFree || rows[2][0] != int16(model.StatusFreeEnded) || rows[3] != isFree {
		t.Errorf("then %v", rows)
	}
	if p, err := w.FreePlan(ctx); err != nil || len(p.Endings) != 1 || p.Endings[0].Untold != 2 {
		t.Errorf("shown as %+v, %v", p, err)
	}
	// Nobody heard of an end, so nobody hears that there is none.
	w.homeless = nil
	w.end(t, entity.EndFree{})
	if got := w.after(t, 21*day); got != nil {
		t.Errorf("told %q", got)
	}
	// Who was told, and has no address any more, still loses the plan.
	w.end(t, entity.EndFree{EndsAt: w.at.Add(10 * day), OrganizationID: 1})
	w.after(t, 21*day)
	w.homeless = map[int64]bool{10: true}
	w.after(t, 25*day)
	w.after(t, 30*day)
	if w.after(t, 31*day); w.rows(t)[1][0] != int16(model.StatusFreeEnded) {
		t.Errorf("at the end: %v", w.rows(t))
	}
}

// Where the first email could not go, there is nothing to take back.
func TestFreeTakenBackUnheard(t *testing.T) {
	w := onFree(t, 1)
	w.unreachable = map[int64]bool{10: true}
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	w.after(t, 0)
	w.after(t, later) // and again
	w.unreachable = nil
	w.end(t, entity.EndFree{})
	if got := w.after(t, day); got != nil {
		t.Errorf("told %q", got)
	}
}

// The same date set again, as after an answer that was lost, tells nobody twice.
func TestFreeEndSetTwice(t *testing.T) {
	w := onFree(t, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	w.after(t, 0)
	if n := w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)}); n != 0 {
		t.Errorf("new for %d", n)
	}
	if got := w.after(t, time.Minute); got != nil {
		t.Errorf("told again: %q", got)
	}
}

// Email that is turned on after a date was set tells of it at the next start.
func TestFreeWithEmailTurnedOn(t *testing.T) {
	w := onFree(t, 1)
	w.noMail = true
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	w.after(t, 0)
	run := func() {
		running, stop := context.WithCancel(ctx)
		stop()
		w.runNotices(running)
	}
	run()
	if got := w.after(t, day); got != nil {
		t.Errorf("without email: %q", got)
	}
	w.noMail = false
	w.repo.fails = "SaveFreeUntoldDue"
	run()
	w.repo.fails = ""
	if got := w.after(t, day); got != nil {
		t.Errorf("before a start: %q", got)
	}
	must(t, w.repo.SaveFreeUntoldDue(ctx, w.at, w.at.Add(later)))
	if got := w.after(t, day); len(got) != 1 || !w.row(t, 1).FreeEndsAt.Equal(now.Add(30*day)) {
		t.Errorf("after it: %q", got)
	}
}

// Who paid on Stripe's page just before the end, or still can, does not lose
// the plan to it.
func TestFreeEndsBesideACheckout(t *testing.T) {
	of := func(w *world, account string, customer any, payable time.Duration) {
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = ?, customer_id = ?, payable_until = ?", account, customer, now.Add(payable)).Error)
	}
	for name, c := range map[string]struct {
		does func(w *world)
		want model.Status
	}{
		"paid, and not read yet": {func(w *world) { w.stripe.Hold("cus_1", sub("active")) }, model.StatusActive},
		"an open page": {func(w *world) {
			must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET payable_until = ?", w.at.Add(8*day+30*time.Minute)).Error)
		}, model.StatusFree},
		"nobody paid": {func(*world) {}, model.StatusFreeEnded},
		"no answer":   {func(w *world) { w.stripe.Hold("cus_1", sub("a status of tomorrow")) }, model.StatusFree},
		// What can never be read again does not keep Free for good.
		"a customer that is gone":  {func(w *world) { of(w, stripetest.Account+" sandbox", "cus_9", 7*day) }, model.StatusFreeEnded},
		"another sandbox":          {func(w *world) { of(w, "acct_other sandbox", "cus_1", 7*day) }, model.StatusFreeEnded},
		"another sandbox, payable": {func(w *world) { of(w, "acct_other sandbox", "cus_1", 9*day) }, model.StatusFree},
		"no customer":              {func(w *world) { of(w, "", nil, 7*day) }, model.StatusFreeEnded},
		// It may have paid there, and could buy nothing here.
		"another live account": {func(w *world) { of(w, "acct_other", "cus_1", 7*day) }, model.StatusFree},
	} {
		w := onFree(t, 1)
		w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
		w.after(t, 0)
		w.stripe.Hold("cus_1")
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET customer_id = 'cus_1', stripe_account = ?, checkout_plan_id = 2, payable_until = ?", stripetest.Account+" sandbox", now.Add(7*day)).Error)
		c.does(w)
		if w.after(t, 8*day); w.row(t, 1).Status != c.want {
			t.Errorf("%s: %v", name, w.row(t, 1))
		}
		// An hour on, nobody can pay on that page any more.
		if w.after(t, 8*day+2*time.Hour); name == "an open page" && w.row(t, 1).Status != model.StatusFreeEnded {
			t.Errorf("%s, and then closed: %v", name, w.row(t, 1))
		}
	}
}

// An email that went is not sent again, though the server stops, or the admin
// opens a checkout, before it is saved. A server that stops writes to no other
// admin first.
func TestFreeIsToldOnce(t *testing.T) {
	w := onFree(t, 1)
	w.member(t, 1, 11, 1)
	w.end(t, entity.EndFree{EndsAt: now.Add(30 * day)})
	w.Grace = time.Minute
	stopping, stop := context.WithCancel(ctx)
	w.Email = func(ctx context.Context, _ int64, subject, _ string) error {
		stop()
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET readings = readings + 1").Error)
		time.Sleep(20 * time.Millisecond)
		w.mails = append(w.mails, subject)
		return ctx.Err()
	}
	if err := w.seeToFree(stopping); !errors.Is(err, context.Canceled) || len(w.mails) != 1 {
		t.Errorf("stopped with %v, and told %q", err, w.mails)
	}
	if got := w.after(t, 2*time.Hour); got != nil {
		t.Errorf("told again: %q", got)
	}
}

// What another release, or Stripe alone, made of an organization is not ended.
func TestFreeEndLeavesOthersAlone(t *testing.T) {
	w := onFree(t, 1, 2)
	w.end(t, entity.EndFree{EndsAt: now.Add(8 * day)})
	w.after(t, 0)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = 99 WHERE organization_id = 1").Error)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET unknown_price = ? WHERE organization_id = 2", true).Error)
	if got := w.after(t, 9*day); got != nil {
		t.Errorf("told %q", got)
	}
	if row := w.row(t, 1); row.Status != 99 || row.FreeEndsAt == nil {
		t.Errorf("a later release's: %+v", row)
	}
	if row := w.row(t, 2); row.Status != model.StatusFree || row.FreeEndsAt == nil {
		t.Errorf("one that pays in Stripe: %+v", row)
	}
	// Once it pays nothing there any more, the date counts.
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET unknown_price = ? WHERE organization_id = 2", false).Error)
	if w.after(t, 9*day+time.Hour); w.row(t, 2).Status != model.StatusFreeEnded {
		t.Errorf("then: %+v", w.row(t, 2))
	}
}

// A server whose clock is not on UTC finds the date the page names.
func TestFreeEndInAnotherZone(t *testing.T) {
	w := onFree(t, 1)
	zone := time.FixedZone("", 3600)
	w.controller = New(Params{Repository: w.repo, Now: func() time.Time { return w.at.In(zone) }, Email: w.Email, MailOn: w.MailOn, Names: w.Names, Called: w.Called}).(*controller)
	w.end(t, entity.EndFree{EndsAt: now.Add(week).In(zone)})
	w.after(t, time.Minute) // moves it to the next full hour
	p, err := w.FreePlan(ctx)
	must(t, err)
	if n := w.end(t, entity.EndFree{Was: p.Endings[0].EndsAt.In(time.FixedZone("", -7200))}); n != 1 {
		t.Errorf("taken back for %d", n)
	}
}
