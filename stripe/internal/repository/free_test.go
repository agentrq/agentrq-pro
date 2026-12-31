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

func TestFree(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, r := In(db.WithContext(ctx))
		organization(t, db, 1, 2, 3, 4)
		for i, m := range [][3]int64{{1, 7, 1}, {2, 7, 1}, {3, 7, 2}, {4, 7, 1}, {1, 6, 1}} {
			must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, ?)", i+1, now, m[0], m[1], m[2]).Error)
		}
		soon, late := now.Add(time.Hour), now.Add(2*time.Hour)
		for i, s := range []model.Status{model.StatusFree, model.StatusFree, model.StatusFree, model.StatusActive} {
			must(t, db.Create(&model.Subscription{OrganizationID: int64(i + 1), Status: s}).Error)
		}
		set := func(which model.FreeWhich, at *time.Time, now time.Time, want int64) {
			t.Helper()
			if n, err := r.SaveFreeEnd(ctx, which, model.FreeDates{EndsAt: at}, now); err != nil || n != want {
				t.Errorf("%+v: set for %d, %v", which, n, err)
			}
		}
		set(model.FreeWhich{}, nil, now, 0)
		set(model.FreeWhich{}, &soon, now, 3)
		set(model.FreeWhich{OrganizationID: 2}, &late, now, 1)
		set(model.FreeWhich{OrganizationID: 4}, &late, now, 0)
		set(model.FreeWhich{FreeDates: model.FreeDates{EndsAt: &late}}, nil, now, 1)

		endings, err := r.ListFreeEndings(ctx)
		slices.SortFunc(endings, func(a, b model.FreeEnding) int { return int(a.Organizations - b.Organizations) })
		if err != nil || len(endings) != 2 || endings[0].EndsAt != nil || endings[0].Organizations != 1 || !endings[1].EndsAt.Equal(soon) || endings[1].Organizations != 2 || endings[1].Untold != 2 {
			t.Errorf("the dates: %+v, %v", endings, err)
		}
		of, err := r.ListFreeOf(ctx, 7)
		if err != nil || len(of) != 2 || of[0].ID != 1 || of[0].Name != "Personal" || !of[0].FreeEndsAt.Equal(soon) || of[1].ID != 2 || of[1].FreeEndsAt != nil {
			t.Errorf("of 7: %+v, %v", of, err)
		}
		admins, err := r.ListAdmins(ctx, 1)
		if err != nil || !slices.Equal(admins, []int64{6, 7}) {
			t.Errorf("the admins: %v, %v", admins, err)
		}
		if got, err := r.ListAccountsOf(ctx, []int64{1, 99}); err != nil || len(got) > 1 || len(got) == 1 && got[0].OrganizationID != 1 {
			t.Errorf("the accounts: %v, %v", got, err)
		}
		if id, err := r.AccountOf(ctx, 99); err != nil || id != 0 {
			t.Errorf("the account of nobody's organization: %d, %v", id, err)
		}
		if name, err := r.OrganizationName(ctx, 1); err != nil || name != "Personal" {
			t.Errorf("called %q, %v", name, err)
		}

		due, err := r.ListFreeDue(ctx, now, 2)
		if err != nil || len(due) != 2 || due[0].OrganizationID != 1 {
			t.Fatalf("due: %+v, %v", due, err)
		}
		if none, err := r.ListFreeDue(ctx, now.Add(-time.Second), 2); err != nil || len(none) != 0 {
			t.Errorf("due before: %+v, %v", none, err)
		}
		// Of two servers one has it.
		for _, want := range []bool{true, false} {
			if mine, err := r.ClaimFree(ctx, due[0], late); err != nil || mine != want {
				t.Errorf("claimed: %v, %v", mine, err)
			}
		}
		s := due[0]
		s.Status, s.EndedAt, s.FreeEndsAt, s.FreeTold, s.FreeNoticeAt = model.StatusFreeEnded, &now, nil, model.ToldNothing, 0
		for _, tc := range []struct {
			claimed time.Time
			want    bool
		}{{soon, false}, {late, true}, {late, false}} {
			if saved, err := r.SaveFreeEnded(ctx, s, tc.claimed); err != nil || saved != tc.want {
				t.Errorf("saved: %v, %v", saved, err)
			}
		}
		if got, err := r.GetByOrganization(ctx, 1); err != nil || got.Status != model.StatusFreeEnded || got.FreeEndsAt != nil || !got.EndedAt.Equal(now) || got.Readings != 1 || got.FreeNoticeAt != 0 {
			t.Errorf("saved as %+v, %v", got, err)
		}

		// Taken back, it is told of where the date was, or is being told now.
		set(model.FreeWhich{OrganizationID: 3}, nil, now, 1)
		if got, _ := r.GetByOrganization(ctx, 3); got.FreeTold != model.ToldNothing {
			t.Errorf("nobody knew: told %d", got.FreeTold)
		}
		set(model.FreeWhich{OrganizationID: 3}, &late, now, 1)
		three, err := r.GetByOrganization(ctx, 3)
		must(t, err)
		if mine, err := r.ClaimFree(ctx, three, soon); err != nil || !mine {
			t.Errorf("claimed: %v, %v", mine, err)
		}
		set(model.FreeWhich{OrganizationID: 3}, nil, now, 1)
		if got, _ := r.GetByOrganization(ctx, 3); got.FreeTold != model.ToldEarlier || got.FreeNoticeAt != now.Unix() {
			t.Errorf("one is on its way: told %d, seen to at %d", got.FreeTold, got.FreeNoticeAt)
		}

		// What was told is kept though a reading came between, but not over a
		// date that was set since, and it writes no status.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET status = 9, readings = 5 WHERE organization_id = 3").Error)
		s = model.Subscription{OrganizationID: 3, UpdatedAt: now, Status: model.StatusFree, FreeEndsAt: &late, FreeTold: model.ToldFirst, FreeToldAt: &now, FreeNoticeAt: soon.Unix()}
		must(t, r.SaveFreeTold(ctx, s, now))
		if got, _ := r.GetByOrganization(ctx, 3); got.FreeTold != model.ToldFirst || !got.FreeEndsAt.Equal(late) || got.Status != 9 || got.Readings != 5 || got.FreeNoticeAt != soon.Unix() {
			t.Errorf("told, and saved as %+v", got)
		}
		must(t, r.SaveFreeTold(ctx, model.Subscription{OrganizationID: 3}, late))
		if got, _ := r.GetByOrganization(ctx, 3); got.FreeTold != model.ToldFirst {
			t.Errorf("told %d by a claim that was overtaken", got.FreeTold)
		}

		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET status = 2 WHERE organization_id = 3").Error)
		// A row that was read before its date was set, or taken back, is not
		// claimed, however little time passed.
		set(model.FreeWhich{OrganizationID: 3}, nil, now, 1)
		set(model.FreeWhich{OrganizationID: 3}, &soon, now, 1)
		was, err := r.GetByOrganization(ctx, 3)
		must(t, err)
		set(model.FreeWhich{OrganizationID: 3}, &soon, now, 0)
		set(model.FreeWhich{OrganizationID: 3}, nil, now, 1)
		if mine, err := r.ClaimFree(ctx, was, late); err != nil || mine {
			t.Errorf("a date that is off is claimed: %v, %v", mine, err)
		}
		is, err := r.GetByOrganization(ctx, 3)
		must(t, err)
		if mine, err := r.ClaimFree(ctx, is, late); err != nil || !mine {
			t.Errorf("one without a date: %v, %v", mine, err)
		}

		// Only those that nobody was told of, and that nobody sees to now, are
		// brought forward.
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET free_ends_at = ?, free_told = 5, free_notice_at = ? WHERE organization_id = 3", late, late.Unix()).Error)
		must(t, r.SaveFreeUntoldDue(ctx, now, late))
		if got, _ := r.GetByOrganization(ctx, 3); got.FreeNoticeAt != late.Unix() {
			t.Errorf("a claimed one is seen to at %d", got.FreeNoticeAt)
		}
		must(t, r.SaveFreeUntoldDue(ctx, now, soon))
		is, err = r.GetByOrganization(ctx, 3)
		if must(t, err); is.FreeNoticeAt != now.Unix() {
			t.Errorf("seen to at %d", is.FreeNoticeAt)
		}
		// While somebody sees to it, it may have been told.
		if mine, err := r.ClaimFree(ctx, is, late); err != nil || !mine {
			t.Errorf("claimed: %v, %v", mine, err)
		}
		if got, _ := r.GetByOrganization(ctx, 3); got.FreeTold != model.ToldNothing {
			t.Errorf("claimed, and told %d", got.FreeTold)
		}
	})
}
