// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

// The two dates of the Free plan are one group, and only what changes is told
// anew.
func TestFreeDates(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		organization(t, db, 1, 2, 3)
		ends, deletes, later := now.Add(time.Hour), now.Add(2*time.Hour), now.Add(3*time.Hour)
		for id := range int64(3) {
			must(t, db.Create(&model.Subscription{OrganizationID: id + 1, Status: model.StatusFree, FreeKept: id == 2}).Error)
		}
		set := func(which model.FreeWhich, to model.FreeDates, want int64) {
			t.Helper()
			if n, err := r.SaveFreeEnd(ctx, which, to, now); err != nil || n != want {
				t.Errorf("%+v: set for %d, %v", which, n, err)
			}
		}
		get := func(id int64) model.Subscription {
			t.Helper()
			row, err := r.GetByOrganization(ctx, id)
			must(t, err)
			return row
		}
		both := model.FreeDates{EndsAt: &ends, DeletesAt: &deletes}
		set(model.FreeWhich{}, both, 2)
		set(model.FreeWhich{}, both, 0)
		set(model.FreeWhich{OrganizationID: 3}, both, 0)
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET free_told = 1, free_told_at = ?, free_deletes_told = free_deletes_at, free_notice_at = ? WHERE organization_id < 3", now, ends.Unix()).Error)

		endings, err := r.ListFreeEndings(ctx)
		slices.SortFunc(endings, func(a, b model.FreeEnding) int { return int(b.Organizations - a.Organizations) })
		if err != nil || len(endings) != 2 || !endings[0].EndsAt.Equal(ends) || !endings[0].DeletesAt.Equal(deletes) || endings[0].Untold != 0 || endings[0].Kept || !endings[1].Kept || endings[1].Organizations != 1 {
			t.Errorf("the dates: %+v, %v", endings, err)
		}
		// Those that end then and are deleted at another time are not meant.
		set(model.FreeWhich{FreeDates: model.FreeDates{EndsAt: &ends}}, model.FreeDates{EndsAt: &later}, 0)
		// The other date alone: the word of the end stands.
		set(model.FreeWhich{OrganizationID: 1}, model.FreeDates{EndsAt: &ends, DeletesAt: &later}, 1)
		if got := get(1); got.FreeTold != model.ToldFirst || got.FreeToldAt == nil || !got.FreeDeletesTold.Equal(deletes) || !got.FreeDeletesAt.Equal(later) || got.FreeNoticeAt != now.Unix() {
			t.Errorf("one date moved: %+v", got)
		}
		if endings, err = r.ListFreeEndings(ctx); err != nil || !slices.ContainsFunc(endings, func(e model.FreeEnding) bool { return !e.Kept && e.Untold == 1 && e.DeletesAt.Equal(later) }) {
			t.Errorf("one is untold: %+v, %v", endings, err)
		}
		// While somebody is telling it, it may have gone or not: the same date
		// again is told again.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET free_notice_at = ? WHERE organization_id = 1", later.Unix()).Error)
		set(model.FreeWhich{OrganizationID: 1}, model.FreeDates{EndsAt: &ends}, 1)
		if got := get(1); got.FreeDeletesTold == nil || got.FreeDeletesTold.Unix() != 0 || got.FreeDeletesAt != nil {
			t.Errorf("taken back while it is told: %+v", got)
		}
		// Another end: both are told, and when they first were stays known.
		set(model.FreeWhich{OrganizationID: 2}, model.FreeDates{EndsAt: &later, DeletesAt: &deletes}, 1)
		if got := get(2); got.FreeTold != model.ToldEarlier || got.FreeToldAt == nil || !got.FreeDeletesTold.Equal(deletes) {
			t.Errorf("another end: %+v", got)
		}
		// Of two who read it before, neither claims what was changed since.
		was := get(2)
		set(model.FreeWhich{OrganizationID: 2}, model.FreeDates{EndsAt: &later, DeletesAt: &later}, 1)
		if mine, err := r.ClaimFree(ctx, was, later); err != nil || mine {
			t.Errorf("another date is claimed: %v, %v", mine, err)
		}
		// What was told is written down with the date as it stands then.
		is := get(2)
		if mine, err := r.ClaimFree(ctx, is, later); err != nil || !mine {
			t.Errorf("claimed: %v, %v", mine, err)
		}
		is.FreeDeletesAt, is.FreeDeletesTold = &deletes, &deletes
		must(t, r.SaveFreeTold(ctx, is, later))
		if got := get(2); !got.FreeDeletesAt.Equal(deletes) || !got.FreeDeletesTold.Equal(deletes) {
			t.Errorf("told: %+v", got)
		}
		// Whom nobody has told is not told by a new date, but whoever is being told
		// now may be.
		for notice, told := range map[time.Time]bool{now: false, later: true} {
			must(t, db.Exec("UPDATE addon_stripe_subscriptions SET free_told = 0, free_told_at = NULL, free_ends_at = ?, free_notice_at = ? WHERE organization_id = 1", ends, notice.Unix()).Error)
			set(model.FreeWhich{OrganizationID: 1}, model.FreeDates{EndsAt: &later}, 1)
			if got := get(1); (got.FreeToldAt != nil) != told || told && !got.FreeToldAt.Equal(now) {
				t.Errorf("first told %v, want %v", got.FreeToldAt, told)
			}
		}
		is.Status, is.EndedAt, is.CanceledEndedAt, is.CanceledTold, is.CanceledDeletesAt, is.CanceledNoticeAt = model.StatusFreeEnded, &now, &now, model.CanceledToldDate, &deletes, 5
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET free_notice_at = ? WHERE organization_id = 2", later.Unix()).Error)
		if saved, err := r.SaveFreeEnded(ctx, is, later); err != nil || !saved {
			t.Errorf("ended: %v, %v", saved, err)
		}
		if got := get(2); !got.FreeDeletesAt.Equal(deletes) || got.FreeDeletesTold != nil || got.CanceledTold != model.CanceledToldDate || !got.CanceledDeletesAt.Equal(deletes) || got.CanceledNoticeAt != 5 || !got.CanceledEndedAt.Equal(now) {
			t.Errorf("ended: %+v", got)
		}
	})
}

// freeEnded has organizations whose Free plan ended at now, each with a date for
// the data that was set, and told where told says.
func freeEnded(t *testing.T, db *gorm.DB, at time.Time, told ...bool) {
	t.Helper()
	for i, told := range told {
		id := int64(i + 1)
		s := model.Subscription{OrganizationID: id, Status: model.StatusFreeEnded, EndedAt: &now, FreeDeletesAt: &at, CanceledEndedAt: &now}
		if told {
			s.CanceledTold, s.CanceledDeletesAt, s.CanceledNoticeAt = model.CanceledToldDate, &at, at.Unix()
		}
		organization(t, db, id)
		must(t, db.Create(&s).Error)
	}
}

func TestFreeDeletion(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		a, b := now.Add(20*24*time.Hour), now.Add(30*24*time.Hour)
		freeEnded(t, db, a, true, false, true, true, true, false)
		must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (1, ?, 3, ?, 1), (2, ?, 1, 7, 1)", now, addon.RootAccountID, now).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET canceled_told = 4, canceled_deleted_at = ? WHERE organization_id = 4", now).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET canceled_emptied_at = ? WHERE organization_id = 5", now).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET reopened = ? WHERE organization_id = 6", true).Error)

		groups := func() (out map[string]int64) {
			t.Helper()
			rows, err := r.ListFreeDeletions(ctx)
			must(t, err)
			out = map[string]int64{}
			for _, g := range rows {
				name := "none"
				switch {
				case g.Deleted:
					name = "deleted"
				case g.ToldAt != nil:
					name = "told"
				case g.SetAt != nil:
					name = "set"
				}
				out[name] += g.Organizations
			}
			return out
		}
		if got := groups(); !reflect.DeepEqual(got, map[string]int64{"told": 3, "set": 1, "deleted": 1}) {
			t.Errorf("the dates: %v", got)
		}
		due := func(at time.Time) (ids []int64) {
			t.Helper()
			rows, err := r.ListCanceledDue(ctx, at, 100)
			must(t, err)
			for _, row := range rows {
				ids = append(ids, row.OrganizationID)
			}
			slices.Sort(ids)
			return ids
		}
		// Whoever has a date and was told nothing is due at once.
		if got := due(now); !slices.Equal(got, []int64{2}) {
			t.Errorf("due: %v", got)
		}
		// Neither root's, nor one that is deleted, in part or whole, gets another.
		if n, err := r.SaveFreeDeletion(ctx, &a, &b, now); err != nil || n != 2 {
			t.Errorf("moved for %d, %v", n, err)
		}
		if got := due(now); !slices.Equal(got, []int64{1, 2}) {
			t.Errorf("due then: %v", got)
		}
		one, err := r.GetByOrganization(ctx, 1)
		if must(t, err); one.CanceledTold != model.CanceledToldDate || one.CanceledDeletesAt != nil || !one.FreeDeletesAt.Equal(b) {
			t.Errorf("moved: %+v", one)
		}
		// Taken back while it is being told: it counts as told.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_notice_at = ? WHERE organization_id = 2", now.Add(time.Hour).Unix()).Error)
		if n, err := r.SaveFreeDeletion(ctx, &b, nil, now); err != nil || n != 2 {
			t.Errorf("taken back for %d, %v", n, err)
		}
		if two, err := r.GetByOrganization(ctx, 2); err != nil || two.CanceledTold != model.CanceledToldDate || two.FreeDeletesAt != nil || two.CanceledNoticeAt != now.Unix() {
			t.Errorf("taken back: %+v, %v", two, err)
		}
		if n, err := r.SaveFreeDeletion(ctx, nil, &b, now); err != nil || n != 2 {
			t.Errorf("set for those without one: %d, %v", n, err)
		}
		// The setting for subscriptions takes no date from them.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_deletes_at = ? WHERE organization_id = 1", b).Error, r.SaveCanceledUndated(ctx, now))
		if one, err = r.GetByOrganization(ctx, 1); err != nil || one.CanceledDeletesAt == nil {
			t.Errorf("without its date: %+v, %v", one, err)
		}
	})
}

// Only what is due and told is deleted, and never of one that is exempt.
func TestFreeStillDue(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		at := now.Add(-time.Hour)
		freeEnded(t, db, at, true)
		const reset = "UPDATE addon_stripe_subscriptions SET status = 8, free_kept = ?, reopened = ?, free_deletes_at = ?, canceled_told = 3, canceled_deletes_at = ?, canceled_deleting_at = ?, canceled_notice_at = 9, canceled_deleted_at = NULL, canceled_emptied_at = NULL"
		claim := model.Subscription{OrganizationID: 1, Status: model.StatusFreeEnded, CanceledEndedAt: &now, CanceledNoticeAt: 9}
		for _, change := range []string{
			"free_kept = (1 = 1)", "reopened = (1 = 1)", "free_deletes_at = NULL", "status = 2", "status = 7", "canceled_told = 2", "canceled_notice_at = 8", "checkout_plan_id = 2", "readings = readings + 1", "",
		} {
			must(t, db.Exec(reset, false, false, at, at, now).Error, db.Exec("UPDATE addon_stripe_subscriptions SET checkout_plan_id = 0, readings = 0").Error)
			if change != "" {
				must(t, db.Exec("UPDATE addon_stripe_subscriptions SET "+change).Error)
			}
			is := model.Subscription{UpdatedAt: now, CanceledEndedAt: &now, CanceledTold: model.CanceledDeleted, CanceledDeletedAt: &now}
			if done, err := r.SaveDeleted(ctx, is, claim, 0); err != nil || done != (change == "") {
				t.Errorf("%q: deleted %v, %v", change, done, err)
			}
		}
		got, err := r.GetByOrganization(ctx, 1)
		if must(t, err); got.FreeDeletesAt != nil || got.CanceledDeletedAt == nil || got.CanceledTold != model.CanceledDeleted {
			t.Errorf("deleted: %+v", got)
		}
		// It counts for its own pace alone.
		if n, err := r.CountDeletions(ctx, 2, now.Add(-time.Hour), now, now); err != nil || n != (model.Deletions{AfterFree: 1}) {
			t.Errorf("counted %+v, %v", n, err)
		}
		if n, err := r.CountDeletions(ctx, 2, now.Add(-time.Hour), now.Add(time.Second), now); err != nil || n != (model.Deletions{}) {
			t.Errorf("a slot later: %+v, %v", n, err)
		}
	})
}

func TestFreeKeptAndGiven(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		a := now.Add(20 * 24 * time.Hour)
		freeEnded(t, db, a, true, true)
		organization(t, db, 3, 4)
		must(t, db.Create(&model.Subscription{OrganizationID: 3, Status: model.StatusFree, FreeEndsAt: &a}).Error, db.Create(&model.Subscription{OrganizationID: 4, Status: model.StatusActive}).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET canceled_emptied_at = ? WHERE organization_id = 2", now).Error,
			db.Exec("UPDATE addon_stripe_subscriptions SET free_told_at = ? WHERE organization_id = 1", now).Error)
		free := model.Subscription{Status: model.StatusFree, PlanID: 1, PlanSince: &now}
		for id, want := range map[int64]bool{1: true, 2: false, 3: false, 4: false} {
			if given, err := r.SaveFreeGiven(ctx, id, free, now); err != nil || given != want {
				t.Errorf("%d is given Free: %v, %v", id, given, err)
			}
			if kept, err := r.SaveFreeKept(ctx, id, true, now); err != nil || kept != want {
				t.Errorf("%d is exempt: %v, %v", id, kept, err)
			}
		}
		got, err := r.GetByOrganization(ctx, 1)
		if must(t, err); got.Status != model.StatusFree || got.PlanID != 1 || got.FreeTold != model.ToldEarlier || got.FreeToldAt == nil || !got.FreeDeletesTold.Equal(a) || got.FreeDeletesAt != nil || got.EndedAt != nil || !got.FreeKept || got.FreeNoticeAt != now.Unix() || got.Readings != 1 {
			t.Errorf("given: %+v", got)
		}
		if kept, err := r.SaveFreeKept(ctx, 1, false, now); err != nil || !kept {
			t.Errorf("exempt no more: %v, %v", kept, err)
		}
	})
}

// Those come first whose data goes first, and those last that nothing is to
// become of.
func TestListFree(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		a, b, c := now.Add(time.Hour), now.Add(2*time.Hour), now.Add(3*time.Hour)
		organization(t, db, 1, 2, 3, 4, 5, 6, 7, 8)
		must(t, db.Create(&[]model.Subscription{
			{OrganizationID: 1, Status: model.StatusFree, FreeKept: true}, {OrganizationID: 2, Status: model.StatusFree},
			{OrganizationID: 3, Status: model.StatusFreeEnded, FreeDeletesAt: &a, CanceledDeletesAt: &c}, {OrganizationID: 4, Status: model.StatusFree, FreeEndsAt: &a, FreeDeletesAt: &b},
			{OrganizationID: 5, Status: model.StatusFreeEnded, CanceledTold: model.CanceledDeleted, CanceledDeletedAt: &now}, {OrganizationID: 6, Status: model.StatusFreeEnded, FreeDeletesAt: &a},
			{OrganizationID: 7, Status: model.StatusActive}, {OrganizationID: 8, Status: model.StatusFreeEnded, Reopened: true},
		}).Error)
		must(t, db.Create(&model.Subscription{OrganizationID: 99, Status: model.StatusFree}).Error) // is gone
		ids := func(most int) (out []int64) {
			t.Helper()
			rows, n, err := r.ListFree(ctx, most)
			if err != nil || n != 6 {
				t.Errorf("%d of them, %v", n, err)
			}
			for _, row := range rows {
				out = append(out, row.ID)
			}
			return out
		}
		if got := ids(100); !slices.Equal(got, []int64{6, 4, 3, 2, 1, 5}) {
			t.Errorf("in the order %v", got)
		}
		if got := ids(2); !slices.Equal(got, []int64{6, 4}) {
			t.Errorf("the first: %v", got)
		}
		stopped, stop := context.WithCancel(ctx)
		stop()
		if _, _, err := r.ListFree(stopped, 1); err == nil {
			t.Error("no error without a database")
		}
	})
}
