// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

var (
	ctx = context.Background()
	now = time.Unix(1700000000, 0).UTC()
)

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// onEachDatabase runs run on SQLite, and on Postgres when
// AGENTRQ_TEST_POSTGRES_DSN names one, with the server's tables, the sign-in
// add-on's and this one's.
func onEachDatabase(t *testing.T, run func(t *testing.T, db *gorm.DB)) {
	quiet := &gorm.Config{Logger: logger.Discard, TranslateError: true}
	start := func(t *testing.T, d gorm.Dialector) {
		db, err := columnstest.Open(d, quiet)
		must(t, err)
		conns, err := db.DB()
		must(t, err)
		t.Cleanup(func() { _ = conns.Close() })
		must(t, addontest.Migrate(db), db.AutoMigrate(authn.AddOn.Models...), db.AutoMigrate(&model.Subscription{}, &model.Plan{}, &model.Price{}))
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
		name := fmt.Sprintf("stripe_repo_%d", time.Now().UnixNano())
		must(t, admin.Exec("CREATE DATABASE "+name).Error)
		t.Cleanup(func() {
			admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
			conns, _ := admin.DB()
			_ = conns.Close()
		})
		start(t, postgres.Open(dsn+" dbname="+name))
	})
}

func organization(t testing.TB, db *gorm.DB, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		must(t, db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (?, ?, ?, 'Personal', 1)", id, now, now).Error)
	}
}

func repo(db *gorm.DB) Repository { return New(func(context.Context) *gorm.DB { return db }) }

func status(t testing.TB, r Repository, id int64) model.Status {
	t.Helper()
	row, err := r.ByOrganization(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return 0
	}
	must(t, err)
	return row.Status
}

// An admin decides on the organizations that were there, more than one page of
// them, once: of several answers at the same time the first stands. Whoever
// comes later has a row of their own.
func TestDecide(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		for id := int64(1); id <= page+3; id++ {
			organization(t, db, id)
		}
		organization(t, db, 9001)
		must(t, db.Transaction(func(tx *gorm.DB) error { return errors.Join(Made(tx, 9001), Made(tx, 9001)) }))
		if n, err := r.Undecided(ctx); err != nil || n != page+3 || status(t, r, 1) != 0 {
			t.Errorf("undecided: %d, %v", n, err)
		}
		var (
			wg   sync.WaitGroup
			made atomic.Int64
		)
		for range 4 {
			wg.Go(func() {
				n, err := r.Decide(ctx, model.StatusFree, 1, now)
				if made.Add(int64(n)); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if made.Load() != page+3 || status(t, r, 1) != model.StatusFree || status(t, r, page+3) != model.StatusFree || status(t, r, 9001) != model.StatusNone {
			t.Errorf("decided on %d", made.Load())
		}
		if row, err := r.ByOrganization(ctx, 1); err != nil || row.PlanID != 1 {
			t.Errorf("the plan of a Free one: %+v, %v", row, err)
		}
		if n, err := r.Undecided(ctx); err != nil || n != 0 {
			t.Errorf("then undecided: %d, %v", n, err)
		}
	})
}

// An answer that stops in the middle leaves everybody undecided.
func TestDecideThatStops(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for id := int64(1); id <= page+1; id++ {
			organization(t, db, id)
		}
		pages := 0
		must(t, db.Callback().Create().Before("gorm:create").Register("fail", func(tx *gorm.DB) {
			if pages++; pages == 2 {
				_ = tx.AddError(errors.New("down"))
			}
		}))
		r := repo(db)
		if n, err := r.Decide(ctx, model.StatusFree, 1, now); err == nil || n != 0 || pages != 2 {
			t.Errorf("%d, %v after %d pages", n, err, pages)
		}
		if n, err := r.Undecided(ctx); err != nil || n != page+1 {
			t.Errorf("undecided: %d, %v", n, err)
		}

		// Nor does it begin where even a write of nothing fails.
		must(t, db.Callback().Update().Before("gorm:update").Register("fail", func(tx *gorm.DB) { _ = tx.AddError(errors.New("down")) }))
		if n, err := r.Decide(ctx, model.StatusFree, 1, now); err == nil || n != 0 || pages != 2 {
			t.Errorf("no write: %d, %v after %d pages", n, err, pages)
		}
	})
}

// The first plans are made once: a plan that an admin deleted or changed stays
// so at the next start.
func TestFirstPlans(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		plans := func() []model.Plan { return []model.Plan{{ID: 1, Name: "Free"}, {ID: 2, Name: "Pro"}} }
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				if err := r.FirstPlans(ctx, plans()); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		names := func() (out []string) {
			must(t, db.Model(&model.Plan{}).Order("id").Pluck("name", &out).Error)
			return out
		}
		if got := names(); !slices.Equal(got, []string{"Free", "Pro"}) {
			t.Errorf("made %v", got)
		}
		must(t, db.Delete(&model.Plan{}, 2).Error, db.Model(&model.Plan{}).Where("id = 1").Update("name", "Starter").Error, r.FirstPlans(ctx, plans()))
		if got := names(); !slices.Equal(got, []string{"Starter"}) {
			t.Errorf("a later start has %v", got)
		}

		must(t, db.Create(&[]model.Price{{ID: "a", PlanID: 2}, {ID: "b", PlanID: 2}}).Error)
		if got, err := r.Prices(ctx, []string{"b", "c", ""}); err != nil || len(got) != 1 || got[0].ID != "b" || got[0].PlanID != 2 {
			t.Errorf("prices %+v, %v", got, err)
		}
		if got, err := r.Prices(ctx, []string{}); err != nil || len(got) != 0 {
			t.Errorf("no prices: %+v, %v", got, err)
		}
	})
}

func TestReadings(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		one, two := "cus_1", "cus_2"
		must(t, db.Create(&[]model.Subscription{
			{OrganizationID: 1, CustomerID: &one, Status: model.StatusFree, NextSyncAt: 5, FreeEndsAt: &now},
			{OrganizationID: 2, CustomerID: &two, Status: model.StatusFree, NextSyncAt: 3},
			{OrganizationID: 3, Status: model.StatusFree}, {OrganizationID: 4, Status: model.StatusFree},
		}).Error)
		if row, err := r.ByCustomer(ctx, "cus_1"); err != nil || row.OrganizationID != 1 {
			t.Errorf("by customer: %+v, %v", row, err)
		}
		if _, err := r.ByCustomer(ctx, "cus_9"); !errors.Is(err, ErrNotFound) {
			t.Errorf("nobody's customer: %v", err)
		}
		if err := db.Create(&model.Subscription{OrganizationID: 5, CustomerID: &one, Status: model.StatusFree}).Error; !errors.Is(err, gorm.ErrDuplicatedKey) {
			t.Errorf("a customer of two: %v", err)
		}

		// Who waits longest comes first, and nobody without a customer.
		rows, err := r.Due(ctx, time.Unix(5, 0), 9)
		if err != nil || len(rows) != 2 || rows[0].OrganizationID != 2 || rows[1].OrganizationID != 1 {
			t.Fatalf("due: %+v, %v", rows, err)
		}
		if rows, err := r.Due(ctx, time.Unix(4, 0), 9); err != nil || len(rows) != 1 {
			t.Errorf("due a second before: %+v, %v", rows, err)
		}
		first, err := r.Claim(ctx, rows[0], time.Unix(60, 0))
		second, again := r.Claim(ctx, rows[0], time.Unix(60, 0))
		if err != nil || again != nil || !first || second {
			t.Errorf("claimed %v and %v: %v, %v", first, second, err, again)
		}

		// Of two readings that began alike, the first to be saved stands.
		read := rows[1]
		read.Status, read.Seats, read.ExtraAgents, read.TrialUsed, read.SubscriptionID = model.StatusEnded, 2, 3, true, "sub_1"
		read.PlanID, read.PriceID, read.UnknownPrice = 2, "price_1", true
		read.EndedAt, read.SyncedAt, read.UpdatedAt, read.NextSyncAt = &now, &now, now, 77
		older := rows[1]
		older.Status = model.StatusActive
		if ok, err := r.SaveReading(ctx, read); err != nil || !ok {
			t.Errorf("saved %v, %v", ok, err)
		}
		if ok, err := r.SaveReading(ctx, older); err != nil || ok {
			t.Errorf("the older one saved %v, %v", ok, err)
		}
		row, err := r.ByOrganization(ctx, 1)
		if err != nil || row.Status != model.StatusEnded || row.Seats != 2 || row.ExtraAgents != 3 || !row.TrialUsed || row.SubscriptionID != "sub_1" ||
			!row.EndedAt.Equal(now) || !row.SyncedAt.Equal(now) || row.NextSyncAt != 77 || row.Readings != 1 || row.PlanID != 2 || row.PriceID != "price_1" || !row.UnknownPrice || row.CustomerID == nil || *row.CustomerID != one || row.FreeEndsAt == nil || !row.FreeEndsAt.Equal(now) {
			t.Errorf("then %+v, %v", row, err)
		}
	})
}

// With an organization its row goes, unless Stripe still charges for it.
func TestAccountDeleted(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 1)
		customer := "cus_1"
		must(t, db.Create(&[]model.Subscription{
			{OrganizationID: 1, Status: model.StatusFree}, {OrganizationID: 2, Status: model.StatusFree}, {OrganizationID: 3, CustomerID: &customer, Status: model.StatusActive},
		}).Error)
		for range 2 {
			must(t, db.Transaction(func(tx *gorm.DB) error { return AccountDeleted(tx, 7, now) }))
		}
		if a, b, c := status(t, r, 1), status(t, r, 2), status(t, r, 3); a != model.StatusFree || b != 0 || c != model.StatusActive {
			t.Errorf("left: %d, %d and %d", a, b, c)
		}
	})
}

// Every call says that the database is away.
func TestAway(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		conns, err := db.DB()
		must(t, err, conns.Close())
		r := repo(db)
		calls := map[string]error{"FirstPlans": r.FirstPlans(ctx, []model.Plan{{ID: 1}})}
		_, calls["Prices"] = r.Prices(ctx, []string{"a"})
		_, calls["Undecided"] = r.Undecided(ctx)
		_, calls["Decide"] = r.Decide(ctx, model.StatusFree, 1, now)
		_, calls["ByOrganization"] = r.ByOrganization(ctx, 1)
		_, calls["SaveReading"] = r.SaveReading(ctx, model.Subscription{})
		_, calls["Due"] = r.Due(ctx, now, 1)
		_, calls["Claim"] = r.Claim(ctx, model.Subscription{}, now)
		calls["Made"], calls["AccountDeleted"] = Made(db, 1), AccountDeleted(db, 1, now)
		for name, err := range calls {
			if err == nil || errors.Is(err, ErrNotFound) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if ErrNotFound.Error() == "" {
			t.Error("an error with no text")
		}
	})
}
