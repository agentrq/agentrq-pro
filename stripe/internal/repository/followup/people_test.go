// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

func account(t testing.TB, db *gorm.DB, id int64, name, email string) {
	t.Helper()
	must(t, db.Exec("INSERT INTO addon_authn_users (id, created_at, updated_at, email, name) VALUES (?, ?, ?, ?, ?)", id, now, now, email, name).Error)
}

func TestPeople(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		account(t, db, 110, "Ada", "ada@example.com")
		account(t, db, 111, "Bob", "bob@example.com")
		must(t, r.BeginPeople(ctx, now), r.BeginPeople(ctx, now.Add(time.Hour)))
		got, err := r.ListPeople(ctx, 110, 111, 112)
		if err != nil || len(got) != 2 || !got[110].CreatedAt.Equal(now) || got[110].OnAt != nil || got[110].ContactedAt != nil {
			t.Fatalf("began %+v, %v", got, err)
		}
		// Each is written over the row, or is its first, and nothing else changes.
		later := now.Add(time.Minute)
		must(t, r.SaveContact(ctx, model.MailPerson{UserID: 110, CreatedAt: later, ContactedAt: &later, ContactedAdminID: 5}),
			r.SaveOn(ctx, model.MailPerson{UserID: 110, CreatedAt: later, OnAt: &later, OffAt: &now, OffHow: model.BySettings}),
			r.SaveOn(ctx, model.MailPerson{UserID: 112, CreatedAt: later, OnAt: &later}))
		got, err = r.ListPeople(ctx, 110, 112)
		if p := got[110]; err != nil || !p.CreatedAt.Equal(now) || !p.ContactedAt.Equal(later) || p.ContactedAdminID != 5 || !p.OnAt.Equal(later) || !p.OffAt.Equal(now) || p.OffHow != model.BySettings || !got[112].CreatedAt.Equal(later) {
			t.Errorf("kept %+v, %v", got, err)
		}
		// 112 has no account.
		must(t, r.ForgetPerson(ctx, 110), r.DeleteGone(ctx))
		if got, err := r.ListPeople(ctx, 110, 111, 112); err != nil || len(got) != 1 {
			t.Errorf("still there: %+v, %v", got, err)
		}
	})
}

func TestBeginManyPeople(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for id := range 1001 {
			account(t, db, int64(id+100), "", fmt.Sprintf("p%d@example.com", id))
		}
		must(t, repo(db).BeginPeople(ctx, now))
		var n int64
		if must(t, db.Model(&model.MailPerson{}).Count(&n).Error); n != 1001 {
			t.Errorf("%d began", n)
		}
	})
}

func TestFinding(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r, ends := repo(db), now.Add(time.Hour)
		account(t, db, 110, "Ada 100%", "Ada@Example.com")
		account(t, db, 111, "Bob", "bob_b@example.com")
		account(t, db, 112, "Gone", "gone@example.com")
		account(t, db, 109, "\u00d6mer Kaya", "\u00d6k@example.net")
		must(t, db.Exec("UPDATE addon_authn_users SET deleted_at = ? WHERE id = 112", now).Error)
		organization(t, db, 10, 110, 110, &model.Subscription{Status: model.StatusTrial, PaidUntil: &ends})
		organization(t, db, 11, 210, 110, nil)
		organization(t, db, 12, 111, 111, &model.Subscription{Status: model.StatusActive, UnknownPrice: true})
		organization(t, db, 13, addon.RootAccountID, addon.RootAccountID, nil)
		organization(t, db, 14, 214, 110, nil)
		must(t, db.Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE id = 14", now).Error, r.CreateLead(ctx, 12, now))

		for _, tc := range []struct {
			emails, texts []string
			most          int
			want          []int64
		}{
			{texts: []string{"ada"}, most: 9, want: []int64{110}},
			{texts: []string{"example.com"}, most: 9, want: []int64{111, 110}},
			{texts: []string{"example.com"}, most: 1, want: []int64{111}},
			// Both databases know a letter beyond ASCII in either case.
			{texts: []string{"\u00f6mer"}, most: 9, want: []int64{109}},
			{emails: []string{"\u00d6k@example.net"}, want: []int64{109}}, {emails: []string{"\u00f6k@example.net"}},
			// Its own signs are only signs.
			{texts: []string{"0%", "b_b", `\\`}, most: 9, want: []int64{111, 110}},
			{texts: []string{"a%m"}, most: 9}, {texts: []string{"gone"}, most: 9}, {most: 9},
			{emails: []string{"ada@example.com", "gone@example.com"}, want: []int64{110}}, {},
		} {
			find := func() ([]int64, error) { return r.FindPeople(ctx, tc.texts, tc.most) }
			if tc.most == 0 {
				find = func() ([]int64, error) { return r.ListPeopleOf(ctx, tc.emails) }
			}
			if got, err := find(); err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("%+v: %v, %v", tc, got, err)
			}
		}
		if got, err := r.ListAddresses(ctx); err != nil || len(got) < 2 || got[110] != "Ada@Example.com" {
			t.Errorf("addresses %v, %v", got, err)
		}
		if got, err := r.FindOrganizations(ctx, []string{"org 1"}, 9); err != nil || !slices.Equal(got, []int64{13, 12, 11, 10}) {
			t.Errorf("organizations %v, %v", got, err)
		}
		if got, err := r.FindOrganizations(ctx, nil, 9); err != nil || len(got) != 0 {
			t.Errorf("without a name %v, %v", got, err)
		}

		rows, err := r.ListFound(ctx, []int64{10, 11, 12, 13, 14, 99})
		if err != nil || len(rows) != 3 || rows[0].Status != model.StatusTrial || !rows[0].PaidUntil.Equal(ends) || rows[0].UserID != 110 || rows[1].Status != 0 || rows[2].Status != model.StatusActive {
			t.Errorf("found %+v, %v", rows, err)
		}
		if got, err := r.ListFounded(ctx, []int64{110, 112}); err != nil || !slices.Equal(got, []model.Founded{{OrganizationID: 10, UserID: 110}, {OrganizationID: 11, UserID: 110}}) {
			t.Errorf("founded %+v, %v", got, err)
		}
		must(t, db.Exec("INSERT INTO addon_authn_frozen (id, organization_id, user_id, created_at) VALUES (111, 10, 999, ?)", now).Error)
		if got, err := r.ListPersons(ctx, []int64{210, 111, 99}); err != nil || len(got) != 2 || got[210] != 110 || got[111] != 111 {
			t.Errorf("persons %v, %v", got, err)
		}
	})
}

func TestDeleteUnsubscribe(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		_, err := r.CreateUnsubscribe(ctx, model.Unsubscribe{Hash: "aa", CreatedAt: now})
		must(t, err)
		for _, want := range []bool{true, false} {
			if gone, err := r.DeleteUnsubscribe(ctx, "aa"); err != nil || gone != want {
				t.Errorf("gone %v, %v", gone, err)
			}
		}
		// As a server that knows only the links stores one.
		must(t, db.Exec("INSERT INTO addon_stripe_unsubscribes (hash, created_at) VALUES ('bb', ?)", now).Error)
		if got, err := r.ListUnsubscribed(ctx, []string{"bb"}); err != nil || got["bb"].How != model.ByLink {
			t.Errorf("an older server's: %+v, %v", got, err)
		}
	})
}
