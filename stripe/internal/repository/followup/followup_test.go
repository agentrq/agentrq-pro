// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

var (
	ctx = context.Background()
	now = time.Unix(1700000000, 0).UTC()
	all = []model.Status{model.StatusNone, model.StatusEnded, model.StatusFreeEnded, model.StatusTrial}
)

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// onEachDatabase runs run on SQLite, and on Postgres when
// AGENTRQ_TEST_POSTGRES_DSN names one.
func onEachDatabase(t *testing.T, run func(t *testing.T, db *gorm.DB)) {
	quiet := &gorm.Config{Logger: logger.Discard, TranslateError: true}
	start := func(t *testing.T, d gorm.Dialector) {
		db, err := columnstest.Open(d, quiet)
		must(t, err)
		conns, err := db.DB()
		must(t, err)
		t.Cleanup(func() { _ = conns.Close() })
		must(t, addontest.Migrate(db), db.AutoMigrate(authn.AddOn.Models...), db.AutoMigrate(&model.Subscription{}, &model.Plan{}, &model.Consent{}, &model.Lead{}, &model.LeadTold{}, &model.LeadAlert{}, &model.Unsubscribe{}, &model.MailKey{}, &model.MailPerson{}))
		run(t, db)
	}
	t.Run("sqlite", func(t *testing.T) {
		start(t, sqlite.Open("file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(OFF)"))
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("AGENTRQ_TEST_POSTGRES_DSN is not set")
		}
		admin, err := columnstest.Open(postgres.Open(dsn), quiet)
		must(t, err)
		name := fmt.Sprintf("stripe_leads_%d", time.Now().UnixNano())
		must(t, admin.Exec("CREATE DATABASE "+name).Error)
		t.Cleanup(func() {
			admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
			conns, _ := admin.DB()
			_ = conns.Close()
		})
		start(t, postgres.Open(dsn+" dbname="+name))
	})
}

func repo(db *gorm.DB) Repository { return New(func(context.Context) *gorm.DB { return db }) }

// organization makes one that user founded, whose account there is account.
func organization(t testing.TB, db *gorm.DB, id, account, user int64, s *model.Subscription) {
	t.Helper()
	must(t, db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (?, ?, ?, ?, 1)", id, now, now, fmt.Sprintf("org %d", id)).Error,
		db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (?, ?, ?, ?, 1, ?)", account, now, id, user, account != user).Error)
	if s != nil {
		s.OrganizationID, s.CreatedAt, s.UpdatedAt = id, now, now
		must(t, db.Create(s).Error)
	}
}

func consent(t testing.TB, db *gorm.DB, id string, organization int64, at time.Time) {
	t.Helper()
	must(t, db.Create(&model.Consent{CheckoutID: id, OrganizationID: organization, UserID: 1, CreatedAt: at}).Error)
}

func TestListRows(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r, ends := repo(db), now.Add(time.Hour)
		organization(t, db, 10, 110, 110, &model.Subscription{Status: model.StatusNone, CheckoutPlanID: 2, PayableUntil: &ends})
		// One founded beside their first has an account of its own.
		organization(t, db, 11, 111, 110, &model.Subscription{Status: model.StatusTrial, BeganAt: &now, PaidUntil: &ends})
		organization(t, db, 12, 112, 112, &model.Subscription{Status: model.StatusEnded, EndedAt: &ends})
		organization(t, db, 13, 113, 113, &model.Subscription{Status: model.StatusFree})
		organization(t, db, 14, 114, 114, &model.Subscription{Status: model.StatusNone, Reopened: true})
		organization(t, db, 15, 115, 115, &model.Subscription{Status: model.StatusNone, UnknownPrice: true})
		organization(t, db, 16, addon.RootAccountID, addon.RootAccountID, &model.Subscription{Status: model.StatusNone})
		organization(t, db, 17, 117, 117, nil)
		organization(t, db, 18, 118, 118, &model.Subscription{Status: model.StatusActive})
		organization(t, db, 19, 119, 119, &model.Subscription{Status: model.StatusNone})
		must(t, db.Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE id = 19", now).Error)
		consent(t, db, "a", 10, now.Add(-time.Hour))
		consent(t, db, "b", 10, now)
		consent(t, db, "c", 10, now)
		must(t, r.CreateLead(ctx, 10, now))
		lead, err := r.GetLead(ctx, 10)
		must(t, err)
		lead.Note, lead.ContactedAt, lead.ContactedUserID, lead.ContactedAdminID, lead.DoneAt, lead.DoneAdminID = "called", &now, 110, 5, &ends, 6
		saved, err := r.SaveLead(ctx, lead)
		if err != nil || !saved {
			t.Fatalf("saved %v, %v", saved, err)
		}

		rows, err := r.ListRows(ctx, all)
		must(t, err)
		if len(rows) != 3 || rows[0].OrganizationID != 10 || rows[1].OrganizationID != 11 || rows[2].OrganizationID != 12 {
			t.Fatalf("listed %+v", rows)
		}
		got := rows[0]
		if got.UserID != 110 || got.Status != model.StatusNone || !got.CreatedAt.Equal(now) || got.CheckoutPlanID != 2 || !got.PayableUntil.Equal(ends) || got.OpenedAt == nil || !got.OpenedAt.Equal(now) ||
			got.Note != "called" || !got.ContactedAt.Equal(now) || got.ContactedAdminID != 5 || !got.DoneAt.Equal(ends) || got.DoneAdminID != 6 || got.Revision != 1 {
			t.Errorf("the first is %+v", got)
		}
		if got := rows[1]; got.UserID != 110 || !got.BeganAt.Equal(now) || !got.PaidUntil.Equal(ends) || got.OpenedAt != nil || got.Note != "" || got.ContactedAt != nil || got.Revision != 0 {
			t.Errorf("the second is %+v", got)
		}
		if rows, err := r.ListRows(ctx, all, 12, 18); err != nil || len(rows) != 1 || !rows[0].EndedAt.Equal(ends) {
			t.Errorf("of two alone: %+v, %v", rows, err)
		}
		if n, err := r.CountStatus(ctx, model.StatusFree); err != nil || n != 1 {
			t.Errorf("on the plan that is given: %d, %v", n, err)
		}
		if names, err := r.ListNames(ctx, []int64{10, 12, 19}); err != nil || !reflect.DeepEqual(names, map[int64]string{10: "org 10", 12: "org 12"}) {
			t.Errorf("names %v, %v", names, err)
		}
		if kept, err := r.ListKept(ctx, 110); err != nil || len(kept) != 1 || kept[0].OrganizationID != 10 || kept[0].UserID != 110 || kept[0].Note != "called" {
			t.Errorf("kept %+v, %v", kept, err)
		}
		for account, want := range map[int64]int64{111: 110, 112: 112, 999: 0} {
			if person, err := r.PersonOf(ctx, account); err != nil || person != want {
				t.Errorf("the person of %d is %d, %v", account, person, err)
			}
		}
		must(t, db.Create(&model.Plan{ID: 1, Name: "Early"}).Error)
		if name, err := r.PlanName(ctx, 1); err != nil || name != "Early" {
			t.Errorf("the plan is %q, %v", name, err)
		}
	})
}

func TestListAgents(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		for id := int64(10); id < 15; id++ {
			organization(t, db, id, id+100, id+100, nil)
		}
		// A former member's agent connected, which counts for the organization.
		must(t, db.Exec("INSERT INTO addon_authn_frozen (id, created_at, organization_id, user_id) VALUES (214, ?, 14, 214)", now).Error)
		for user, action := range map[int64]int{110: 1, 111: model.ActionToolCall, 112: model.ActionMCPConnect, 214: model.ActionACPConnect, 114: 1} {
			must(t, db.Exec("INSERT INTO telemetries (user_id, workspace_id, occurred_at, action, actor, client_id, sub_action_id) VALUES (?, 1, 1, ?, 1, 0, 0)", user, action).Error)
		}
		got, err := r.ListAgents(ctx, []int64{10, 11, 12, 13, 14})
		want := []model.LeadAgents{{OrganizationID: 10, Counted: true, Connected: false}, {OrganizationID: 11, Counted: true, Connected: true}, {OrganizationID: 12, Counted: true, Connected: true}, {OrganizationID: 13, Counted: false, Connected: false}, {OrganizationID: 14, Counted: true, Connected: true}}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("got %+v, %v", got, err)
		}
		// The workspace that an agent was in moved to another organization of theirs.
		organization(t, db, 20, 120, 110, nil)
		must(t, db.Exec("INSERT INTO telemetries (user_id, workspace_id, occurred_at, action, actor, client_id, sub_action_id) VALUES (120, 1, 1, ?, 1, 0, 0)", model.ActionToolCall).Error)
		if got, err := r.ListAgents(ctx, []int64{10}); err != nil || len(got) != 1 || !got[0].Connected {
			t.Errorf("after a move: %+v, %v", got, err)
		}
		if got, err := r.ListAgents(ctx, nil); err != nil || got != nil {
			t.Errorf("of none: %v, %v", got, err)
		}
	})
}

func TestLeads(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 10, 110, 110, nil)
		organization(t, db, 11, 111, 110, nil)
		if l, err := r.GetLead(ctx, 10); err != nil || l.OrganizationID != 0 {
			t.Errorf("one that is not there: %+v, %v", l, err)
		}
		write := func(id int64, at time.Time) {
			t.Helper()
			must(t, r.CreateLead(ctx, id, now), r.CreateLead(ctx, id, now))
			l, err := r.GetLead(ctx, id)
			must(t, err)
			l.ContactedAt, l.ContactedUserID, l.ContactedAdminID = &at, 110, 1
			if saved, err := r.SaveLead(ctx, l); err != nil || !saved {
				t.Fatalf("saved %v, %v", saved, err)
			}
			// It is another by now.
			if saved, err := r.SaveLead(ctx, l); err != nil || saved {
				t.Errorf("saved twice: %v, %v", saved, err)
			}
		}
		write(10, now.Add(time.Hour))
		write(11, now)
		if l, err := r.LastContact(ctx, 110); err != nil || l.OrganizationID != 10 || !l.ContactedAt.Equal(now.Add(time.Hour)) {
			t.Errorf("last %+v, %v", l, err)
		}
		if l, err := r.LastContact(ctx, 5); err != nil || l.ContactedAt != nil {
			t.Errorf("nobody wrote to them: %+v, %v", l, err)
		}
		must(t, r.Transaction(ctx, func(r Repository) error { return r.HoldPerson(ctx, 110) }))
		down := errors.New("down")
		if err := r.Transaction(ctx, func(r Repository) error { return errors.Join(r.CreateLead(ctx, 77, now), down) }); !errors.Is(err, down) {
			t.Errorf("undone: %v", err)
		}
		if l, _ := r.GetLead(ctx, 77); l.OrganizationID != 0 {
			t.Error("it is there after an error")
		}

		// What is kept goes with the organization, and that they were written to
		// with the person.
		must(t, r.CreateTold(ctx, []model.LeadTold{{OrganizationID: 10, Reason: model.LeadNoPlan, CreatedAt: now}, {OrganizationID: 11, Reason: model.LeadNoPlan, CreatedAt: now}}))
		must(t, db.Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE id = 11", now).Error, r.DeleteGone(ctx))
		if l, err := r.GetLead(ctx, 11); err != nil || l.OrganizationID != 0 {
			t.Errorf("of a deleted one: %+v, %v", l, err)
		}
		if told, err := r.ListTold(ctx); err != nil || len(told) != 1 || told[0].OrganizationID != 10 {
			t.Errorf("told %+v, %v", told, err)
		}
		must(t, r.ForgetPerson(ctx, 110))
		if l, err := r.GetLead(ctx, 10); err != nil || l.ContactedAt != nil || l.ContactedUserID != 0 || l.ContactedAdminID != 0 || l.Revision != 2 {
			t.Errorf("of a deleted person: %+v, %v", l, err)
		}
	})
}

func TestAlerts(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		if row, made, err := r.StartAlerts(ctx, now); err != nil || !made || row.NextAt != now.Unix() || row.SeenAt != now.Unix() {
			t.Errorf("the first time: %+v, %v, %v", row, made, err)
		}
		later := now.Add(time.Hour)
		must(t, r.SaveAlertSeen(ctx, later))
		if mine, err := r.ClaimAlert(ctx, now.Unix(), later.Unix()); err != nil || !mine {
			t.Errorf("claimed %v, %v", mine, err)
		}
		if mine, err := r.ClaimAlert(ctx, now.Unix(), later.Unix()); err != nil || mine {
			t.Errorf("claimed twice: %v, %v", mine, err)
		}
		if row, made, err := r.StartAlerts(ctx, now); err != nil || made || row.NextAt != later.Unix() || row.SeenAt != later.Unix() {
			t.Errorf("again: %+v, %v, %v", row, made, err)
		}
		must(t, r.CreateTold(ctx, nil))
		rows := []model.LeadTold{{OrganizationID: 10, Reason: model.LeadPayment, CreatedAt: now}, {OrganizationID: 10, Reason: model.LeadNoPlan, CreatedAt: now}}
		must(t, r.CreateTold(ctx, rows), r.CreateTold(ctx, rows), r.DeleteTold(ctx, rows[0]))
		if told, err := r.ListTold(ctx); err != nil || len(told) != 1 || told[0].Reason != model.LeadNoPlan {
			t.Errorf("told %+v, %v", told, err)
		}
	})
}

func TestUnsubscribes(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		if key, err := r.GetKey(ctx); err != nil || key != "" {
			t.Errorf("before there is one: %q, %v", key, err)
		}
		// The first one stays: all hashes are made with it.
		must(t, r.CreateKey(ctx, "first", now), r.CreateKey(ctx, "second", now))
		if key, err := r.GetKey(ctx); err != nil || key != "first" {
			t.Errorf("the key is %q, %v", key, err)
		}
		if isNew, err := r.CreateUnsubscribe(ctx, model.Unsubscribe{Hash: "aa", CreatedAt: now, How: model.BySettings}); err != nil || !isNew {
			t.Errorf("new %v, %v", isNew, err)
		}
		if isNew, err := r.CreateUnsubscribe(ctx, model.Unsubscribe{Hash: "aa", CreatedAt: now.Add(time.Hour)}); err != nil || isNew {
			t.Errorf("again: %v, %v", isNew, err)
		}
		if found, err := r.ListUnsubscribed(ctx, []string{"aa", "bb"}); err != nil || len(found) != 1 || !found["aa"].CreatedAt.Equal(now) || found["aa"].How != model.BySettings {
			t.Errorf("found %v, %v", found, err)
		}
	})
}

// With the database away every call says so.
func TestErrors(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	must(t, err)
	_, r := In(db)
	for name, call := range map[string]func() error{
		"ListRows":         func() error { _, err := r.ListRows(ctx, all); return err },
		"ListKept":         func() error { _, err := r.ListKept(ctx, 1); return err },
		"PersonOf":         func() error { _, err := r.PersonOf(ctx, 1); return err },
		"ListAgents":       func() error { _, err := r.ListAgents(ctx, []int64{1}); return err },
		"ListNames":        func() error { _, err := r.ListNames(ctx, []int64{1}); return err },
		"BeginPeople":      func() error { return r.BeginPeople(ctx, now) },
		"GetLead":          func() error { _, err := r.GetLead(ctx, 1); return err },
		"StartAlerts":      func() error { _, _, err := r.StartAlerts(ctx, now); return err },
		"ListUnsubscribed": func() error { _, err := r.ListUnsubscribed(ctx, []string{"a"}); return err },
	} {
		if call() == nil {
			t.Errorf("%s says nothing", name)
		}
	}
}
