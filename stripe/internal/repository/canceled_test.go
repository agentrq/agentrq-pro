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
