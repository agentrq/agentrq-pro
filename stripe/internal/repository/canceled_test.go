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

func TestCanceled(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		organization(t, db, 1, 2, 3, 4, 5, 6)
		soon, late := now.Add(time.Hour), now.Add(2*time.Hour)
		ended := func(id int64, change func(*model.Subscription)) {
			s := model.Subscription{OrganizationID: id, Status: model.StatusEnded, EndedAt: &now}
			change(&s)
			must(t, db.Create(&s).Error)
		}
		earlier := now.Add(-time.Hour)
		ended(1, func(s *model.Subscription) { s.EndedAt = &earlier })
		ended(2, func(s *model.Subscription) {
			s.CanceledEndedAt, s.CanceledDeletesAt, s.CanceledTold, s.CanceledNoticeAt = &now, &late, model.CanceledToldDate, late.Unix()
		})
		ended(3, func(s *model.Subscription) {
			s.CanceledEndedAt, s.CanceledDeletesAt, s.CanceledTold = &now, &soon, model.CanceledWarned
		})
		ended(4, func(s *model.Subscription) { s.UnknownPrice = true })
		ended(5, func(s *model.Subscription) { s.Status, s.CanceledNoticeAt = model.StatusActive, soon.Unix() })
		// Told of an end that is not the last one.
		ended(6, func(s *model.Subscription) {
			s.CanceledEndedAt, s.CanceledDeletesAt, s.CanceledTold, s.CanceledNoticeAt = &soon, &soon, model.CanceledToldDate, late.Unix()
		})
		// Written by a later release.
		organization(t, db, 7, 8)
		ended(7, func(s *model.Subscription) { s.Status, s.CanceledNoticeAt = model.StatusLast+1, 1 })
		ended(8, func(s *model.Subscription) { s.CanceledTold, s.CanceledNoticeAt = model.CanceledLast+1, 1 })

		// Of an account that is deleted, whose customer is still to be ended.
		ended(9, func(s *model.Subscription) {})

		// An admin has yet to decide on it.
		organization(t, db, 10)
		ended(10, func(s *model.Subscription) { s.Reopened, s.CanceledNoticeAt = true, 0 })

		if n, err := r.CountCanceled(ctx); err != nil || n != 5 {
			t.Errorf("canceled: %d, %v", n, err)
		}
		list, err := r.ListCanceled(ctx, 9)
		if err != nil || len(list) != 5 || list[0].ID != 3 || list[1].ID != 2 || list[2].ID != 6 || list[3].ID != 8 || list[4].ID != 1 {
			t.Fatalf("canceled: %+v, %v", list, err)
		}
		if o := list[0]; o.Name != "Personal" || !o.EndedAt.Equal(now) || !o.DeletesAt.Equal(soon) || !o.ToldOf.Equal(now) || list[4].DeletesAt != nil || !list[2].ToldOf.Equal(soon) {
			t.Errorf("canceled: %+v", list)
		}
		if two, err := r.ListCanceled(ctx, 2); err != nil || len(two) != 2 {
			t.Errorf("the first two: %+v, %v", two, err)
		}

		for i, m := range [][3]int64{{1, 7, 1}, {1, 8, 2}, {2, 9, 1}, {2, 7, 1}, {3, 9, 1}} {
			must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, ?)", i+1, now, m[0], m[1], m[2]).Error)
		}
		admins, err := r.ListAdminsOf(ctx, []int64{1, 2})
		if err != nil || !slices.Equal(admins, []model.Admin{{OrganizationID: 1, UserID: 7}, {OrganizationID: 2, UserID: 7}, {OrganizationID: 2, UserID: 9}}) {
			t.Errorf("admins: %+v, %v", admins, err)
		}

		due := func(at time.Time, most int, want ...int64) []model.Subscription {
			t.Helper()
			rows, err := r.ListCanceledDue(ctx, at, most)
			must(t, err)
			if len(rows) != len(want) {
				t.Fatalf("due: %+v", rows)
			}
			for i, row := range rows {
				if row.OrganizationID != want[i] {
					t.Errorf("due: %d, want %d", row.OrganizationID, want[i])
				}
			}
			return rows
		}
		due(late, 9, 1, 5, 2, 6)
		due(now, 1, 1)
		one := due(now, 9, 1, 6)[0]

		// Of two servers one has it.
		is := model.Subscription{OrganizationID: 1, UpdatedAt: now, CanceledEndedAt: &earlier, CanceledNoticeAt: soon.Unix()}
		for _, want := range []bool{true, false} {
			if mine, err := r.ClaimCanceled(ctx, one, is); err != nil || mine != want {
				t.Errorf("claimed: %v, %v", mine, err)
			}
		}
		due(now, 9, 6)
		// What was told is kept though a reading came between, but not after the
		// claim is somebody else's.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET readings = 5 WHERE organization_id = 1").Error)
		is.CanceledTold, is.CanceledDeletesAt, is.CanceledNoticeAt = model.CanceledToldDate, &late, late.Unix()
		for _, claim := range []model.Subscription{
			{OrganizationID: 1, CanceledEndedAt: &earlier, CanceledNoticeAt: now.Unix()},
			{OrganizationID: 1, CanceledEndedAt: &now, CanceledNoticeAt: soon.Unix()},
			{OrganizationID: 1, CanceledNoticeAt: soon.Unix()},
		} {
			must(t, r.SaveCanceled(ctx, is, claim))
			if got, _ := r.GetByOrganization(ctx, 1); got.CanceledTold != model.CanceledUntold {
				t.Errorf("told %d by a claim that was overtaken", got.CanceledTold)
			}
		}
		must(t, r.SaveCanceled(ctx, is, model.Subscription{OrganizationID: 1, CanceledEndedAt: &earlier, CanceledNoticeAt: soon.Unix()}))
		// One that is claimed as it no longer ended has no end.
		none := model.Subscription{OrganizationID: 5, UpdatedAt: now, CanceledNoticeAt: soon.Unix()}
		must(t, r.SaveCanceled(ctx, model.Subscription{UpdatedAt: now}, none))
		if got, _ := r.GetByOrganization(ctx, 5); got.CanceledNoticeAt != 0 {
			t.Errorf("seen to again at %d", got.CanceledNoticeAt)
		}
		if got, _ := r.GetByOrganization(ctx, 1); got.CanceledTold != model.CanceledToldDate || !got.CanceledDeletesAt.Equal(late) || got.CanceledNoticeAt != late.Unix() || got.Status != model.StatusEnded || got.Readings != 5 {
			t.Errorf("told, and saved as %+v", got)
		}

		// Only those that are due never, or later than any claim.
		told := []model.CanceledTold{model.CanceledToldDate, model.CanceledWarned}
		must(t, r.SaveCanceledDue(ctx, told, now, late))
		due(now, 9, 3, 6)
		must(t, r.SaveCanceledDue(ctx, told, now, soon))
		due(now, 9, 1, 2, 3, 6)

		// The date it would have been counts like one, and what is over is last.
		// Whoever has none, or has one that nobody looks at again, is seen to.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_ended_at = ended_at, canceled_told = 1, canceled_notice_at = 0, canceled_deletes_at = NULL").Error)
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_would_delete_at = ? WHERE organization_id IN (2, 6, 8)", soon).Error)
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_confirmed_at = ? WHERE organization_id = 2", late).Error)
		list, err = r.ListCanceled(ctx, 9)
		if err != nil || len(list) != 5 || list[0].ID != 6 || list[1].ID != 8 || list[2].ID != 3 || list[3].ID != 1 || list[4].ID != 2 || !list[0].WouldDeleteAt.Equal(soon) || !list[4].ConfirmedAt.Equal(late) {
			t.Errorf("canceled: %+v, %v", list, err)
		}
		must(t, r.SaveCanceledDue(ctx, nil, now, soon))
		due(now, 9, 1, 3, 6, 8)
		// One that was confirmed is not, but where that was of an earlier end.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_confirmed_at = ? WHERE organization_id = 2", earlier.Add(-time.Hour)).Error)
		must(t, r.SaveCanceledDue(ctx, nil, now, soon))
		due(now, 9, 1, 2, 3, 6, 8)
	})
}

// Data is deleted only while nothing changed since Stripe was asked, and of two
// servers that count at once the second sees what the first is at.
func TestDeletions(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		organization(t, db, 1, 2, 3)
		must(t, db.Create(&model.Plan{ID: 1, Name: "Free"}).Error)
		ended, claimed, before := now.Add(-20*24*time.Hour), now.Add(time.Hour), now.Add(-time.Minute)
		due := model.Subscription{OrganizationID: 1, Status: model.StatusEnded, EndedAt: &ended, CanceledEndedAt: &ended, CanceledTold: model.CanceledWarned, CanceledDeletesAt: &before, CanceledDeletingAt: &now, CanceledNoticeAt: claimed.Unix(), Readings: 5, PayableUntil: &before}
		is := model.Subscription{UpdatedAt: now, CanceledEndedAt: &ended, CanceledTold: model.CanceledDeleted, CanceledDeletedAt: &now}
		claim := model.Subscription{OrganizationID: 1, CanceledEndedAt: &ended, CanceledNoticeAt: claimed.Unix()}
		for why, change := range map[string]func(*model.Subscription){
			"it runs":                                   func(s *model.Subscription) { s.Status = model.StatusActive },
			"an admin decides":                          func(s *model.Subscription) { s.Reopened = true },
			"of an unknown price":                       func(s *model.Subscription) { s.UnknownPrice = true },
			"another end":                               func(s *model.Subscription) { s.EndedAt = &before },
			"read since":                                func(s *model.Subscription) { s.Readings = 6 },
			"read since one account was emptied":        func(s *model.Subscription) { s.Readings, s.CanceledEmptiedAt = 6, &before },
			"a page can be paid":                        func(s *model.Subscription) { s.PayableUntil = &claimed },
			"another one's claim":                       func(s *model.Subscription) { s.CanceledNoticeAt++ },
			"nobody was about to":                       func(s *model.Subscription) { s.CanceledDeletingAt = nil },
			"its answer is of before the page was over": func(s *model.Subscription) { s.CheckoutPlanID = 2 },
			"not warned":                                func(s *model.Subscription) { s.CanceledTold = model.CanceledToldDate },
			"told no date any more":                     func(s *model.Subscription) { s.CanceledDeletesAt = nil },
			"told a later date":                         func(s *model.Subscription) { s.CanceledDeletesAt = &claimed },
			"told of another end":                       func(s *model.Subscription) { s.CanceledEndedAt = &before },
			"of no organization here":                   func(s *model.Subscription) { s.OrganizationID = 9 },
			"":                                          func(s *model.Subscription) {},
			"no page was ever made":                     func(s *model.Subscription) { s.PayableUntil = nil },
		} {
			row := due
			change(&row)
			must(t, db.Where("1 = 1").Delete(&model.Subscription{}).Error, db.Create(&row).Error)
			claim.OrganizationID = row.OrganizationID
			// What holds before the data of the last account goes holds before
			// that of each other one.
			still, serr := r.SaveEmptying(ctx, claim, 5, now)
			marked, _ := r.GetByOrganization(ctx, row.OrganizationID)
			deleted, err := r.SaveDeleted(ctx, is, claim, 5)
			if serr != nil || still != deleted || still && marked.CanceledEmptiedAt == nil {
				t.Errorf("%q: still due %v, %v; %v", why, still, serr, marked.CanceledEmptiedAt)
			}
			got, _ := r.GetByOrganization(ctx, row.OrganizationID)
			if deleted && (got.Readings != row.Readings+1 || got.CanceledEmptiedAt != nil) {
				t.Errorf("%q: a reading from before is still saved", why)
			}
			if want := why == "" || why == "no page was ever made" || why == "read since one account was emptied"; err != nil || deleted != want || (got.CanceledTold == model.CanceledDeleted) != want {
				t.Errorf("%q: deleted %v, %v; %+v", why, deleted, err, got)
			}
		}

		// Those with a date lose it, and those warned are warned again, at once.
		must(t, db.Where("1 = 1").Delete(&model.Subscription{}).Error)
		for id, told := range []model.CanceledTold{model.CanceledToldEnd, model.CanceledWarned, model.CanceledDeleted} {
			row := due
			row.OrganizationID, row.CanceledTold, row.CanceledDueAt = int64(id+1), told, &before
			must(t, db.Create(&row).Error)
		}
		stand := func(id int64, told model.CanceledTold, dated, touched bool) {
			t.Helper()
			if got, _ := r.GetByOrganization(ctx, id); got.CanceledTold != told || (got.CanceledDeletesAt != nil) != dated || (got.CanceledNoticeAt == now.Unix() && got.CanceledDueAt == nil) != touched {
				t.Errorf("%d stands at %+v", id, got)
			}
		}
		must(t, r.SaveCanceledUndated(ctx, now))
		stand(1, model.CanceledToldEnd, true, false)
		stand(2, model.CanceledWarned, false, true)
		stand(3, model.CanceledDeleted, true, false)

		// Also those that go on with a price made in Stripe, whose end may count
		// again, and the date on which it only would have been.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET unknown_price = ?, canceled_told = 3, canceled_deletes_at = ?, canceled_due_at = ?, canceled_notice_at = 5 WHERE organization_id = 2", true, before, before).Error)
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_deletes_at = NULL, canceled_would_delete_at = ?, canceled_confirmed_at = ?, canceled_would_warn = ? WHERE organization_id = 1", before, before, true).Error)
		must(t, r.SaveCanceledAnew(ctx, now))
		stand(1, model.CanceledToldEnd, false, true)
		stand(2, model.CanceledWarned, false, true)
		stand(3, model.CanceledDeleted, true, false)
		if got, _ := r.GetByOrganization(ctx, 1); got.CanceledWouldDeleteAt != nil || got.CanceledConfirmedAt != nil || got.CanceledWouldWarn {
			t.Errorf("it would have been on %+v", got)
		}
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 5 WHERE organization_id = 1").Error)
		must(t, r.SaveCanceledAnew(ctx, now)) // of whom there is no date
		stand(1, model.CanceledToldEnd, false, false)
		for _, c := range []struct {
			date            time.Time
			due             *time.Time
			waiting, missed bool
		}{{now, nil, false, true}, {now.Add(time.Second), nil, true, false}, {now, &before, false, false}, {now, &before, true, true}} {
			must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_told = 3, canceled_deletes_at = ?, canceled_due_at = ?, canceled_notice_at = 5 WHERE organization_id = 2", c.date, c.due).Error)
			must(t, r.SaveCanceledMissed(ctx, now, c.waiting))
			if got, _ := r.GetByOrganization(ctx, 2); (got.CanceledTold == model.CanceledToldDate) != c.missed || (got.CanceledNoticeAt == now.Unix()) != c.missed {
				t.Errorf("missed is not %v: %+v", c.missed, got)
			}
		}
		// Nobody is told anew that all is there once an account is emptied, which
		// is forgotten with the end that it was emptied for.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_told = 3, canceled_deletes_at = ?, canceled_due_at = NULL, canceled_notice_at = 5, canceled_ended_at = ?, canceled_emptied_at = ? WHERE organization_id = 2", before, before, before).Error)
		must(t, r.SaveCanceledMissed(ctx, now, true))
		row, err := r.GetByOrganization(ctx, 2)
		if must(t, err); row.CanceledTold != model.CanceledWarned || row.CanceledNoticeAt != 5 {
			t.Errorf("warned anew: %+v", row)
		}
		for _, c := range []struct {
			end  *time.Time
			kept bool
		}{{&before, true}, {&now, false}} {
			is := row
			is.CanceledEndedAt = c.end
			if mine, err := r.ClaimCanceled(ctx, row, is); !mine || err != nil {
				t.Errorf("claimed: %v, %v", mine, err)
			}
			if got, _ := r.GetByOrganization(ctx, 2); (got.CanceledEmptiedAt != nil) != c.kept {
				t.Errorf("of the end at %v: emptied at %v", c.end, got.CanceledEmptiedAt)
			}
		}
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_told = 2, canceled_deletes_at = NULL, canceled_due_at = NULL, canceled_notice_at = ? WHERE organization_id = 2", now.Unix()).Error)
		must(t, r.SaveDeletedAgain(ctx, now))
		stand(1, model.CanceledToldEnd, false, false)
		if got, _ := r.GetByOrganization(ctx, 3); got.CanceledTold != model.CanceledUntold || got.CanceledNoticeAt != now.Unix() || got.CanceledEndedAt == nil {
			t.Errorf("after the deletion it stands at %+v", got)
		}
		for _, id := range []int64{1, 3} {
			must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_deleted_at = CASE organization_id WHEN 3 THEN canceled_ended_at END, canceled_notice_at = 5 WHERE organization_id = ?", id).Error)
			must(t, r.ForgetCanceled(ctx, id, now))
			// But for that the data was deleted, after which end.
			if got, _ := r.GetByOrganization(ctx, id); got.CanceledTold != model.CanceledUntold || got.CanceledNoticeAt != 0 || (got.CanceledEndedAt != nil) != (id == 3) || (got.CanceledDeletedAt != nil) != (id == 3) {
				t.Errorf("%d is forgotten: %+v", id, got)
			}
		}
		stand(2, model.CanceledToldDate, false, true)

		// The one that is deleted is counted, as is one that a server is at.
		long := now.Add(-25 * time.Hour)
		must(t, db.Where("1 = 1").Delete(&model.Subscription{}).Error, db.Create(&[]model.Subscription{
			{OrganizationID: 1, CanceledDeletedAt: &now}, {OrganizationID: 2, CanceledDeletedAt: &long}, {OrganizationID: 3, CanceledDeletingAt: &now, CanceledNoticeAt: claimed.Unix()},
		}).Error)
		for _, tc := range []struct {
			of   int64
			at   time.Time
			want model.Deletions
		}{{2, now, model.Deletions{Done: 1, Running: 1}}, {3, now, model.Deletions{Done: 1}}, {2, claimed, model.Deletions{Done: 1}}} {
			if n, err := r.CountDeletions(ctx, tc.of, now.Add(-24*time.Hour), now, tc.at); err != nil || n != tc.want {
				t.Errorf("of %d at %v: %+v, %v", tc.of, tc.at, n, err)
			}
		}

		// Another one looks while the first has counted and not written yet: it
		// waits, and sees the first.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET canceled_deleting_at = NULL, canceled_deleted_at = NULL, canceled_ended_at = ?, canceled_notice_at = ?", ended, claimed.Unix()).Error)
		begins := func(id int64, counted func()) (is bool, _ error) {
			err := repo(db).Transaction(ctx, func(r Repository) error {
				is = false
				if err := r.HoldDeletions(ctx, 1); err != nil {
					return err
				}
				n, err := r.CountDeletions(ctx, id, now, now, now)
				counted()
				if err != nil || n.Running > 0 {
					return err
				}
				is = true
				mine := model.Subscription{OrganizationID: id, UpdatedAt: now, CanceledEndedAt: &ended, CanceledNoticeAt: claimed.Unix()}
				about := mine
				about.CanceledDeletingAt = &now
				return r.SaveCanceled(ctx, about, mine)
			})
			return is, err
		}
		counted, done := make(chan struct{}), make(chan error, 1)
		second := false
		first, err := begins(1, func() {
			go func() {
				var err error
				second, err = begins(2, func() { close(counted) })
				done <- err
			}()
			select {
			case <-counted:
				t.Error("the other one did not wait")
			case <-time.After(300 * time.Millisecond):
			}
		})
		must(t, err, <-done)
		if !first || second {
			t.Errorf("begun: %v and %v", first, second)
		}
	})
}
