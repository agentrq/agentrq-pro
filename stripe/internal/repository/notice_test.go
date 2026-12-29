// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
)

func TestNotices(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		soon, late, past, longAgo := now.Add(time.Hour), now.Add(100*time.Hour), now.Add(-time.Hour), now.Add(-90*24*time.Hour)
		must(t, db.Create(&[]model.Price{{ID: "year", PlanID: 2, Period: model.PeriodYear}, {ID: "month", PlanID: 2, Period: model.PeriodMonth}}).Error)
		has := func(id int64, status model.Status, change func(*model.Subscription)) {
			s := model.Subscription{OrganizationID: id, StripeAccount: "acct_1", Status: status, PriceID: "year", PaidUntil: &soon}
			change(&s)
			must(t, db.Create(&s).Error)
		}
		as := func(*model.Subscription) {}
		has(1, model.StatusTrial, as)
		has(2, model.StatusTrial, func(s *model.Subscription) { s.PaidUntil = &late })
		has(3, model.StatusTrial, func(s *model.Subscription) { s.PaidUntil = &past })
		has(4, model.StatusTrial, func(s *model.Subscription) { s.EndsAt = &soon })
		has(5, model.StatusTrial, func(s *model.Subscription) { s.EndsAt = &late }) // pays once more
		has(6, model.StatusTrial, func(s *model.Subscription) { s.StripeAccount = "acct_2" })
		has(7, model.StatusTrial, func(s *model.Subscription) { s.UnknownPrice = true })
		has(8, model.StatusActive, as)
		has(9, model.StatusActive, func(s *model.Subscription) { s.PriceID = "month" })
		has(10, model.StatusActive, func(s *model.Subscription) { s.EndsAt = &soon })
		has(11, model.StatusPastDue, func(s *model.Subscription) { s.EndsAt = &soon })
		has(12, model.StatusEnded, func(s *model.Subscription) { s.EndsAt = &soon })
		has(13, model.StatusActive, func(s *model.Subscription) { s.EndsAt = &past })

		due := func(kind model.NoticeKind, at time.Time, most int) []int64 {
			t.Helper()
			rows, err := r.ListNoticesDue(ctx, model.NoticesDue{Kind: kind, StripeAccount: "acct_1", Now: at, Until: soon, Since: now.Add(-50 * 24 * time.Hour), Most: most, Law: 4 * 24 * time.Hour, Apart: 24 * time.Hour})
			must(t, err)
			ids := make([]int64, len(rows))
			for i, row := range rows {
				ids[i] = row.OrganizationID
			}
			return ids
		}
		for kind, want := range map[model.NoticeKind][]int64{model.NoticeTrialEnds: {1, 5}, model.NoticeRenews: {8}, model.NoticeCanceled: {4, 5, 10, 11}} {
			if got := due(kind, now, 9); !slices.Equal(got, want) {
				t.Errorf("due of %d: %v, want %v", kind, got, want)
			}
		}
		if got := due(model.NoticeCanceled, now, 2); !slices.Equal(got, []int64{4, 5}) {
			t.Errorf("two of them: %v", got)
		}

		// A payment that can be taken back is told of once it was due, and as
		// long as the subscription runs, until nobody can any more.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET renewed_at = ? WHERE organization_id IN (1, 8, 11, 12)", past).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET renewed_at = ? WHERE organization_id = 9", soon).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET renewed_at = ? WHERE organization_id = 10", longAgo).Error,
			db.Create(&model.Notice{OrganizationID: 11, Kind: model.NoticeCoolingOff, About: past, SentAt: &now}).Error)
		if got := due(model.NoticeCoolingOff, now, 9); !slices.Equal(got, []int64{8}) {
			t.Errorf("can be taken back: %v", got)
		}
		// What somebody agreed to is told of once it began, as long as it runs.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET began_at = ? WHERE organization_id IN (1, 8, 11, 12)", past).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET began_at = ? WHERE organization_id = 9", soon).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET began_at = ? WHERE organization_id = 10", longAgo).Error,
			db.Create(&model.Notice{OrganizationID: 11, Kind: model.NoticeBegun, About: past, SentAt: &now}).Error)
		if got := due(model.NoticeBegun, now, 9); !slices.Equal(got, []int64{1, 8}) {
			t.Errorf("began: %v", got)
		}
		// Reminded are those whom no email told of an earlier payment lately.
		since := func(id int64, kind model.NoticeKind, about time.Time, sent *time.Time) {
			must(t, db.Create(&model.Notice{OrganizationID: id, Kind: kind, About: about, SentAt: sent}).Error)
		}
		reminds := func(want ...int64) {
			t.Helper()
			if got := due(model.NoticeReminds, now, 9); !slices.Equal(got, want) {
				t.Errorf("reminded: %v, want %v", got, want)
			}
		}
		long := now.Add(-time.Hour * 24 * 60)
		reminds() // not of a year whose first email did not go, nor soon after they subscribed
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET began_at = ? WHERE organization_id IN (1, 8)", long).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET began_at = ? WHERE organization_id = 9", now.Add(-time.Hour*24*49)).Error)
		since(8, model.NoticeRenews, soon, &now) // today
		reminds()
		yesterday := now.Add(-24 * time.Hour)
		must(t, db.Exec("UPDATE addon_stripe_notices SET sent_at = ? WHERE organization_id = 8", yesterday).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET began_at = ? WHERE organization_id = 9", long).Error)
		reminds(8, 9)
		since(8, model.NoticeReminds, late, &now)    // of a later one
		since(9, model.NoticeTrialEnds, past, nil)   // never went
		since(9, model.NoticeCanceled, past, &now)   // of something else
		since(9, model.NoticeReminds, longAgo, &now) // by now again
		reminds(8, 9)
		since(8, model.NoticeTrialEnds, past, &now)
		since(9, model.NoticeReminds, past, &now)
		reminds(8) // each year has its two
		// A change to the year counts from the payment on that it comes with.
		planned := func(at time.Time, price string) {
			must(t, db.Exec("UPDATE addon_stripe_subscriptions SET next_from = ?, next_price_id = ? WHERE organization_id = 9", at, price).Error)
		}
		renews := func(want ...int64) {
			t.Helper()
			if got := due(model.NoticeRenews, now, 9); !slices.Equal(got, want) {
				t.Errorf("renewed: %v, want %v", got, want)
			}
		}
		planned(late, "year")
		renews()
		planned(soon, "month")
		renews()
		planned(past, "year")
		renews()
		planned(soon, "year")
		renews(9)
		since(9, model.NoticeRenews, soon, &yesterday)
		renews()
		reminds(8, 9)
		must(t, db.Where("organization_id = 9 AND kind = ?", model.NoticeReminds).Delete(&model.Notice{}).Error)
		planned(soon, "month")
		reminds(8, 9)
		planned(late, "year")
		reminds(8, 9)
		planned(past, "year")
		reminds(8, 9)
		must(t, db.Where("1 = 1").Delete(&model.Notice{}).Error)

		// Of two servers one has it, until its time is over.
		at := now
		claim := func(id int64, want bool) model.Notice {
			t.Helper()
			var row model.Subscription
			must(t, db.Take(&row, id).Error)
			n := model.Notice{OrganizationID: id, Kind: model.NoticeTrialEnds, About: row.PaidUntil.UTC(), ClaimedUntil: at.Add(10 * time.Minute).Unix()}
			if mine, err := r.ClaimNotice(ctx, n, at); err != nil || mine != want {
				t.Errorf("claimed at %v: %v, %v, want %v", at, mine, err, want)
			}
			return n
		}
		claim(1, true)
		claim(1, false)
		if got := due(model.NoticeTrialEnds, at, 9); !slices.Equal(got, []int64{5}) {
			t.Errorf("while one is claimed: %v", got)
		}
		at = at.Add(10 * time.Minute)
		if got := due(model.NoticeTrialEnds, at, 9); !slices.Equal(got, []int64{1, 5}) {
			t.Errorf("once the claim is over: %v", got)
		}
		n := claim(1, true)
		over := func(organization int64, about time.Time, want bool) {
			t.Helper()
			if got, err := r.IsNoticeOver(ctx, organization, n.Kind, about); err != nil || got != want {
				t.Errorf("over %v, %v, want %v", got, err, want)
			}
		}
		over(1, n.About, false)
		over(1, n.About.Add(time.Second), false)
		over(99, n.About, false)
		n.SentAt = &at
		must(t, r.SaveNotice(ctx, n))
		// A server whose claim was over long ago does not undo that.
		stale := n
		stale.SentAt, stale.ClaimedUntil = nil, 0
		must(t, r.SaveNotice(ctx, stale))
		over(1, n.About, true)
		at = at.Add(20 * time.Minute)
		claim(1, false)
		if got := due(model.NoticeTrialEnds, at, 9); !slices.Equal(got, []int64{5}) {
			t.Errorf("once one was sent: %v", got)
		}
		// One that nobody is to be told of is over too.
		n = claim(5, true)
		over(5, n.About, false)
		n.SkippedAt = &at
		must(t, r.SaveNotice(ctx, n))
		stale = n
		stale.SkippedAt, stale.ClaimedUntil = nil, 0
		must(t, r.SaveNotice(ctx, stale))
		over(5, n.About, true)
		at = at.Add(20 * time.Minute)
		claim(5, false)
		if got := due(model.NoticeTrialEnds, at, 9); len(got) != 0 {
			t.Errorf("once one was skipped: %v", got)
		}

		must(t, db.Create(&model.Notice{OrganizationID: 1, Kind: model.NoticeCanceled, About: soon}).Error, r.DeleteNoticesOf(ctx, 1, model.NoticeCanceled), r.DeleteNoticesOf(ctx, 9, model.NoticeTrialEnds))
		must(t, db.Create(&model.Notice{OrganizationID: 99, Kind: model.NoticeRenews, About: now}).Error, r.DeleteNotices(ctx))
		var left []int64
		must(t, db.Model(&model.Notice{}).Pluck("organization_id", &left).Error)
		if !slices.Equal(left, []int64{1, 5}) {
			t.Errorf("left of %v", left)
		}
	})
}
