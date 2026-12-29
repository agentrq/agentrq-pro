// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
)

// A deleted organization is in no list of those there are and has no admin,
// while its row and its founder's membership stay; its account is to be
// emptied until that was noted.
func TestDeletions(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		// 7 has 70, where 8 works too, and 8 has 80.
		for _, p := range [][2]int64{{7, 70}, {8, 80}} {
			s.must(s.db.Create(&model.Organization{ID: p[1], CreatedAt: at, UpdatedAt: at, Name: "Personal", Plan: model.PlanFree}).Error)
			s.must(s.db.Create(&model.Member{ID: p[0], CreatedAt: at, OrganizationID: p[1], UserID: p[0], Role: model.RoleAdmin}).Error)
		}
		s.must(s.db.Create(&model.Member{ID: 900, CreatedAt: at, OrganizationID: 70, UserID: 8, Role: model.RoleMember}).Error)

		elsewhere := func(user, organization, want int64) {
			t.Helper()
			if n, err := s.CountElsewhere(ctx, user, organization); n != want || err != nil {
				t.Errorf("%d is in %d besides %d, %v, want %d", user, n, organization, err, want)
			}
		}
		elsewhere(8, 80, 1)
		elsewhere(7, 70, 0)

		for _, want := range []bool{true, false} {
			if saved, err := s.SaveDeleted(ctx, 80, at); saved != want || err != nil {
				t.Errorf("deleted: %v, %v", saved, err)
			}
		}
		elsewhere(8, 70, 0)
		for _, c := range []struct {
			organization int64
			held         bool
		}{{80, false}, {70, true}} {
			if held, err := s.HoldOrganization(ctx, c.organization); held != c.held || err != nil {
				t.Errorf("held %d: %v, %v", c.organization, held, err)
			}
		}
		if _, err := s.GetOrganization(ctx, 80); !errors.Is(err, ErrNotFound) {
			t.Error("read:", err)
		}
		joined, err := s.ListJoined(ctx, 8)
		if err != nil || len(joined) != 1 || joined[0].AccountID != 900 || joined[0].OwnerID != 7 {
			t.Errorf("8 works on %+v, %v", joined, err)
		}
		var ids, admins []int64
		s.must(Organizations(s.db).Pluck("id", &ids).Error)
		s.must(Admins(s.db).Where("organization_id IN ?", []int64{70, 80}).Pluck("user_id", &admins).Error)
		if !slices.Equal(ids, []int64{70}) || !slices.Equal(admins, []int64{7}) {
			t.Errorf("there are %v, with the admins %v", ids, admins)
		}

		lists := func(toEmpty []model.Deleted, closed []int64) {
			t.Helper()
			got, err := s.ListToEmpty(ctx)
			if err != nil || !slices.Equal(got, toEmpty) {
				t.Errorf("to empty %+v, %v, want %+v", got, err, toEmpty)
			}
			if ids, err := s.ListDeletedAccounts(ctx); err != nil || !slices.Equal(ids, closed) {
				t.Errorf("closed %v, %v, want %v", ids, err, closed)
			}
		}
		lists([]model.Deleted{{OrganizationID: 80, AccountID: 8}}, []int64{8})
		held := func(organization int64, want bool) {
			t.Helper()
			if held, err := s.HoldToEmpty(ctx, organization); held != want || err != nil {
				t.Errorf("held %d to empty: %v, %v", organization, held, err)
			}
		}
		held(80, true)
		held(70, false) // never deleted
		deleted := func(account, want int64) {
			t.Helper()
			got, err := s.GetDeleted(ctx, account)
			if got.OrganizationID != want || want == 0 && !errors.Is(err, ErrNotFound) || want != 0 && (err != nil || got.AccountID != account || !got.DeletedAt.Equal(at)) {
				t.Errorf("the deleted organization of %d is %+v, %v", account, got, err)
			}
		}
		deleted(8, 80)
		deleted(7, 0)
		deleted(9, 0)
		s.must(s.SaveEmptied(ctx, 7, at, at))
		// Deleted too lately to be the last time.
		s.must(s.SaveEmptied(ctx, 8, at.Add(time.Minute), at.Add(-time.Hour)))
		lists([]model.Deleted{{OrganizationID: 80, AccountID: 8}}, []int64{8})
		s.must(s.SaveEmptied(ctx, 8, at.Add(time.Hour), at))
		s.must(s.SaveEmptied(ctx, 8, at.Add(2*time.Hour), at.Add(time.Hour)))
		lists(nil, []int64{8})
		held(80, false)
		var rows []model.Organization
		s.must(s.db.Order("id").Find(&rows).Error)
		if len(rows) != 2 || rows[0].EmptiedAt != nil || rows[0].DeletedAt != nil || rows[1].EmptiedAt == nil || !rows[1].EmptiedAt.Equal(at.Add(time.Hour)) {
			t.Errorf("the rows are %+v", rows)
		}
		for _, c := range []struct {
			organization int64
			gone         bool
		}{{70, false}, {80, true}, {80, false}} {
			if gone, err := s.DeleteDeleted(ctx, c.organization); gone != c.gone || err != nil {
				t.Errorf("removed %d: %v, %v", c.organization, gone, err)
			}
		}
	})
}

// What another add-on does about a deletion runs in the deletion's
// transaction, and its refusal undoes it.
func TestOnOrganizationDeleted(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		t.Cleanup(func() { OnOrganizationDeleted(nil) })
		s.must(s.db.Create(&model.Organization{ID: 80, CreatedAt: at, UpdatedAt: at, Name: "Personal", Plan: model.PlanFree}).Error)
		deletes := func() error {
			return s.Transaction(ctx, func(tx Repository) error {
				if _, err := tx.SaveDeleted(ctx, 80, at); err != nil {
					return err
				}
				return tx.TellDeleted(ctx, 80)
			})
		}
		refused := errors.New("not now")
		OnOrganizationDeleted(func(tx *gorm.DB, id int64) error { return refused })
		if err := deletes(); !errors.Is(err, refused) {
			t.Fatal(err)
		}
		var told int64
		OnOrganizationDeleted(func(tx *gorm.DB, id int64) error {
			var n int64
			if err := tx.Model(&model.Organization{}).Where("id = ? AND deleted_at IS NOT NULL", id).Count(&n).Error; err != nil || n != 1 {
				t.Errorf("in its transaction %d are deleted, %v", n, err)
			}
			told = id
			return nil
		})
		if err := deletes(); err != nil || told != 80 {
			t.Fatal(told, err)
		}
		OnOrganizationDeleted(nil)
		if err := s.TellDeleted(context.Background(), 80); err != nil {
			t.Error(err)
		}
	})
}
