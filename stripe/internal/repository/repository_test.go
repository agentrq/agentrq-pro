// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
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
		must(t, addontest.Migrate(db), db.AutoMigrate(authn.AddOn.Models...), db.AutoMigrate(&model.Subscription{}, &model.Plan{}, &model.Product{}, &model.Price{}, &model.Record{}, &model.Trial{}, &model.Consent{}, &model.MailPerson{}, &model.Notice{}, &model.Lead{}))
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
	row, err := r.GetByOrganization(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return 0
	}
	must(t, err)
	return row.Status
}

func rows(ids ...int64) []model.Subscription {
	out := make([]model.Subscription, len(ids))
	for i, id := range ids {
		out[i] = model.Subscription{OrganizationID: id, CreatedAt: now, UpdatedAt: now, Status: model.StatusFree, PlanID: 1}
	}
	return out
}

func TestOrganizationsAndRows(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 1, 2, 3, 4)
		if n, err := r.Create(ctx, rows(2, 9)); err != nil || n != 2 {
			t.Errorf("created %d, %v", n, err)
		}
		// One that is there stays as it is.
		again := rows(2, 3)
		again[0].Status = model.StatusNone
		if n, err := r.Create(ctx, again); err != nil || n != 1 || status(t, r, 2) != model.StatusFree {
			t.Errorf("created %d again, %v", n, err)
		}
		if n, err := r.CountOrganizationsWithoutRow(ctx); err != nil || n != 2 {
			t.Errorf("without a row: %d, %v", n, err)
		}
		for after, want := range map[int64][]int64{0: {1}, 1: {4}, 4: nil} {
			if ids, err := r.ListOrganizationsWithoutRow(ctx, after, 1); err != nil || !slices.Equal(ids, want) {
				t.Errorf("without a row after %d: %v, %v", after, ids, err)
			}
		}
		if gone, err := r.ListWithoutOrganization(ctx); err != nil || len(gone) != 1 || gone[0].OrganizationID != 9 {
			t.Errorf("without an organization: %+v, %v", gone, err)
		}
		if err := r.Delete(ctx, []int64{9, 3}); err != nil || status(t, r, 9) != 0 || status(t, r, 3) != 0 || status(t, r, 2) != model.StatusFree {
			t.Errorf("deleted: %v", err)
		}
	})
}

// All steps are done, or none, and one that reads first waits for the others:
// SQLite does not refuse it.
func TestTransaction(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		down := errors.New("down")
		if err := r.Transaction(ctx, func(r Repository) error {
			_, err := r.Create(ctx, rows(1))
			return errors.Join(err, down)
		}); !errors.Is(err, down) || status(t, r, 1) != 0 {
			t.Errorf("undone: %v", err)
		}
		must(t, db.Callback().Update().Before("gorm:update").Register("fail", func(tx *gorm.DB) { _ = tx.AddError(down) }))
		if err := r.Transaction(ctx, func(Repository) error { t.Error("went on"); return nil }); !errors.Is(err, down) {
			t.Errorf("no write: %v", err)
		}
		must(t, db.Callback().Update().Remove("fail"))
		var wg sync.WaitGroup
		for id := int64(1); id <= 8; id++ {
			wg.Go(func() {
				if err := r.Transaction(ctx, func(r Repository) error {
					if _, err := r.CountOrganizationsWithoutRow(ctx); err != nil {
						return err
					}
					_, err := r.Create(ctx, rows(id))
					return err
				}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if gone, err := r.ListWithoutOrganization(ctx); err != nil || len(gone) != 8 {
			t.Errorf("then %d, %v", len(gone), err)
		}
	})
}

func TestPlansAndPrices(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		if made, err := r.CreatePlan(ctx, model.Plan{ID: 1, Name: "Free"}); err != nil || !made {
			t.Errorf("created %v, %v", made, err)
		}
		if made, err := r.CreatePlan(ctx, model.Plan{ID: 1, Name: "Other"}); err != nil || made {
			t.Errorf("an id that is taken: created %v, %v", made, err)
		}
		must(t, db.Create(&[]model.Price{{ID: "a", PlanID: 2}, {ID: "b", PlanID: 2}}).Error)
		if got, err := r.ListPrices(ctx, []string{"b", "c", ""}); err != nil || len(got) != 1 || got[0].ID != "b" || got[0].PlanID != 2 {
			t.Errorf("prices %+v, %v", got, err)
		}
		if got, err := r.ListPrices(ctx, nil); err != nil || len(got) != 0 {
			t.Errorf("no prices: %+v, %v", got, err)
		}
	})
}

func TestReadings(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		one, two := "cus_1", "cus_2"
		if any, err := r.HasSubscriptions(ctx); err != nil || any {
			t.Errorf("before the first: %v, %v", any, err)
		}
		must(t, db.Create(&[]model.Subscription{
			{OrganizationID: 1, StripeAccount: "acct_1", CustomerID: &one, Status: model.StatusFree, NextSyncAt: 5, FreeEndsAt: &now},
			{OrganizationID: 2, StripeAccount: "acct_1", CustomerID: &two, Status: model.StatusFree, NextSyncAt: 3},
			{OrganizationID: 3, Status: model.StatusFree}, {OrganizationID: 4, Status: model.StatusFree},
		}).Error)
		if any, err := r.HasSubscriptions(ctx); err != nil || !any {
			t.Errorf("with some: %v, %v", any, err)
		}
		// One of another account in Stripe is not due here, only counted.
		if due, err := r.ListDue(ctx, "acct_2", time.Unix(5, 0), 9); err != nil || len(due) != 0 {
			t.Errorf("due in another account: %+v, %v", due, err)
		}
		for account, want := range map[string]int64{"acct_1": 0, "acct_2": 2} {
			if n, err := r.CountOfOtherAccounts(ctx, account); err != nil || n != want {
				t.Errorf("of others than %s: %d, %v", account, n, err)
			}
		}
		if row, err := r.GetByCustomer(ctx, "cus_1"); err != nil || row.OrganizationID != 1 {
			t.Errorf("by customer: %+v, %v", row, err)
		}
		if _, err := r.GetByCustomer(ctx, "cus_9"); !errors.Is(err, ErrNotFound) {
			t.Errorf("nobody's customer: %v", err)
		}
		if err := db.Create(&model.Subscription{OrganizationID: 5, CustomerID: &one, Status: model.StatusFree}).Error; !errors.Is(err, gorm.ErrDuplicatedKey) {
			t.Errorf("a customer of two: %v", err)
		}

		// Who waits longest comes first, and nobody without a customer.
		rows, err := r.ListDue(ctx, "acct_1", time.Unix(5, 0), 9)
		if err != nil || len(rows) != 2 || rows[0].OrganizationID != 2 || rows[1].OrganizationID != 1 {
			t.Fatalf("due: %+v, %v", rows, err)
		}
		if rows, err := r.ListDue(ctx, "acct_1", time.Unix(4, 0), 9); err != nil || len(rows) != 1 {
			t.Errorf("due a second before: %+v, %v", rows, err)
		}
		first, err := r.SaveNextSync(ctx, rows[0], time.Unix(60, 0))
		second, again := r.SaveNextSync(ctx, rows[0], time.Unix(60, 0))
		if err != nil || again != nil || !first || second {
			t.Errorf("claimed %v and %v: %v, %v", first, second, err, again)
		}

		// Of two changes at once one alone holds the row, until it lets it go or
		// its time is over. Stripe is read again right after that, whatever
		// becomes of it, and a reading that began before knows nothing of it.
		at, length := time.Unix(100, 0), 100*time.Second
		hold := func(id int64, now time.Time) (Hold, bool) {
			t.Helper()
			h, is, err := r.HoldChange(ctx, id, func() time.Time { return now }, length)
			must(t, err)
			return h, is
		}
		stored := func() model.Subscription {
			t.Helper()
			row, err := r.GetByOrganization(ctx, 1)
			must(t, err)
			return row
		}
		must(t, db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumn("next_sync_at", 86400).Error)
		first1, is := hold(1, at)
		if row := stored(); !is || first1 != (Hold{Until: 200}) || row.ChangingUntil != 200 || row.NextSyncAt != 260 || row.Readings != 1 {
			t.Errorf("held: %+v, %v, %+v", first1, is, row)
		}
		for _, now := range []time.Time{at, at.Add(length - time.Second)} {
			if _, is := hold(1, now); is {
				t.Errorf("held twice at %v", now)
			}
		}
		// Nobody has read Stripe since the first one: that stays, whatever comes
		// of the second, and keeps nobody from trying again.
		second1, is := hold(1, at.Add(length))
		if !is || second1 != (Hold{Until: 300, Unread: 200}) || stored().NextSyncAt != 260 {
			t.Errorf("held again: %+v, %v", second1, is)
		}
		must(t, r.EndHold(ctx, 1, first1)) // it is another's by now
		if row := stored(); row.ChangingUntil != 300 {
			t.Errorf("another's hold was ended: %+v", row)
		}
		must(t, r.EndHold(ctx, 1, second1))
		if row := stored(); row.ChangingUntil != 200 {
			t.Errorf("the first is not known, and %+v", row)
		}
		for synced, want := range map[int64]int64{199: 200, 200: 0, 250: 0} {
			must(t, db.Model(&model.Subscription{}).Where("organization_id = 1").UpdateColumns(map[string]any{"changing_until": 200, "synced_at": time.Unix(synced, 0).UTC()}).Error)
			h, _ := hold(1, at.Add(length))
			must(t, r.EndHold(ctx, 1, h))
			if row := stored(); row.ChangingUntil != want {
				t.Errorf("read at %d: until %d, want %d", synced, row.ChangingUntil, want)
			}
		}
		// Whoever is joining is waited for, and so is the change by who joins.
		must(t, db.Migrator().RenameTable("addon_authn_organizations", "away"))
		if got, is, err := r.HoldChange(ctx, 1, time.Now, length); err == nil || is || got != (Hold{}) {
			t.Errorf("held without the organization: %v", got)
		}
		must(t, db.Migrator().RenameTable("away", "addon_authn_organizations"))
		if got, is := hold(99, at); is {
			t.Errorf("one that is not there: %v", got)
		}
		must(t, r.EndHold(ctx, 99, Hold{}))
		rows[1] = stored()

		// Of two readings that began alike, the first to be saved stands.
		read := rows[1]
		read.Status, read.Seats, read.ExtraAgents, read.TrialUsed, read.SubscriptionID = model.StatusEnded, 2, 3, true, "sub_1"
		read.PlanID, read.PriceID, read.UnknownPrice, read.CheckoutPlanID, read.CheckoutSeats = 2, "price_1", true, 3, 6
		read.BeganAt, read.EndedAt, read.SyncedAt, read.UpdatedAt, read.NextSyncAt, read.PaidUntil, read.EndsAt, read.PayableUntil = &now, &now, &now, now, 77, &now, &now, &now
		read.NextFrom, read.NextPlanID, read.NextPriceID, read.NextSeats, read.NextExtraAgents = &now, 3, "price_2", 4, 5
		read.PendingUntil, read.AgentPriceID, read.PlanSince = &now, "price_a", &now
		older := rows[1]
		older.Status = model.StatusActive
		// Where the buyer lives is written by itself, and no reading undoes it.
		if before, err := r.GetByOrganization(ctx, 1); err != nil || before.British != nil {
			t.Errorf("before anybody said: %v, %v", before.British, err)
		}
		for _, british := range []bool{true, false} {
			if err := r.SaveBritish(ctx, 1, british); err != nil {
				t.Fatal(err)
			}
			if kept, err := r.GetByOrganization(ctx, 1); err != nil || kept.British == nil || *kept.British != british {
				t.Errorf("kept %v, %v", kept.British, err)
			}
		}
		if ok, err := r.SaveReading(ctx, read); err != nil || !ok {
			t.Errorf("saved %v, %v", ok, err)
		}
		if after, err := r.GetByOrganization(ctx, 1); err != nil || after.British == nil || *after.British {
			t.Errorf("after a reading: %v, %v", after.British, err)
		}
		if ok, err := r.SaveReading(ctx, older); err != nil || ok {
			t.Errorf("the older one saved %v, %v", ok, err)
		}
		row, err := r.GetByOrganization(ctx, 1)
		if err != nil || row.Status != model.StatusEnded || row.Seats != 2 || row.ExtraAgents != 3 || !row.TrialUsed || row.SubscriptionID != "sub_1" ||
			row.BeganAt == nil || !row.BeganAt.Equal(now) || !row.EndedAt.Equal(now) || !row.PaidUntil.Equal(now) || !row.EndsAt.Equal(now) || !row.PayableUntil.Equal(now) || !row.PendingUntil.Equal(now) || row.PlanSince == nil || !row.PlanSince.Equal(now) || row.AgentPriceID != "price_a" || !row.SyncedAt.Equal(now) || row.NextSyncAt != 77 || row.Readings != rows[1].Readings+1 || !row.NextFrom.Equal(now) || row.NextPlanID != 3 || row.NextPriceID != "price_2" || row.NextSeats != 4 || row.NextExtraAgents != 5 || row.PlanID != 2 || row.CheckoutPlanID != 3 || row.CheckoutSeats != 6 || row.PriceID != "price_1" || !row.UnknownPrice || row.CustomerID == nil || *row.CustomerID != one || row.FreeEndsAt == nil || !row.FreeEndsAt.Equal(now) {
			t.Errorf("then %+v, %v", row, err)
		}
	})
}

// Every call says that the database is away.
func TestCustomerAndPeople(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		must(t, db.Create(&model.Subscription{OrganizationID: 1, Status: model.StatusNone}).Error)
		row, err := r.GetByOrganization(ctx, 1)
		must(t, err)
		id := "cus_1"
		row.StripeAccount, row.CustomerID, row.UpdatedAt, row.NextSyncAt, row.Status = "acct_1", &id, now, 9, model.StatusActive
		// What was known of where a buyer lives goes with a new customer.
		must(t, r.SaveBritish(ctx, row.OrganizationID, true))
		first, err := r.SaveCustomer(ctx, row)
		second, again := r.SaveCustomer(ctx, row)
		if err != nil || again != nil || !first || second {
			t.Errorf("saved %v and %v: %v, %v", first, second, err, again)
		}
		row, err = r.GetByCustomer(ctx, id)
		if err != nil || row.StripeAccount != "acct_1" || row.NextSyncAt != 9 || row.Readings != 1 || row.Status != model.StatusNone || row.British != nil {
			t.Errorf("then %+v, %v", row, err)
		}

		organization(t, db, 1, 2)
		for i, m := range [][3]int64{{1, 7, 1}, {1, 8, 2}, {2, 8, 1}} {
			must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, ?)", i+1, now, m[0], m[1], m[2]).Error)
		}
		// A membership's id is the account's, and stays it when they are out.
		must(t, db.Exec("INSERT INTO addon_authn_frozen (id, created_at, organization_id, user_id) VALUES (4, ?, 2, 6)", now).Error)
		for account, want := range map[int64][2]int64{1: {1, 7}, 3: {2, 8}, 4: {2, 6}, 9: {}} {
			if organization, person, err := r.OrganizationOf(ctx, account); err != nil || [2]int64{organization, person} != want {
				t.Errorf("of %d: %d and %d, %v", account, organization, person, err)
			}
		}
		for id, want := range map[int64]int64{1: 2, 2: 1, 3: 0} {
			if n, err := r.CountPeople(ctx, id); err != nil || n != want {
				t.Errorf("people in %d: %d, %v", id, n, err)
			}
		}
		// Of several at once it is the same.
		places, err := r.ListPlaces(ctx, []int64{1, 3, 4, 9})
		if want := map[int64]model.Place{1: {OrganizationID: 1, UserID: 7}, 3: {OrganizationID: 2, UserID: 8}, 4: {OrganizationID: 2, UserID: 6}}; err != nil || !maps.Equal(places, want) {
			t.Errorf("places: %+v, %v", places, err)
		}
		people, err := r.CountPeopleIn(ctx, []int64{1, 2, 3})
		if err != nil || !maps.Equal(people, map[int64]int64{1: 2, 2: 1}) {
			t.Errorf("people in each: %v, %v", people, err)
		}
		must(t, db.Exec("UPDATE addon_authn_members SET founded = ? WHERE id = 2", true).Error)
		founders, err := r.ListFounders(ctx, []int64{1, 2, 3})
		if err != nil || !maps.Equal(founders, map[int64]int64{1: 2}) {
			t.Errorf("founders: %v, %v", founders, err)
		}
		for _, id := range []int64{1, 2, 3} {
			if founder, err := r.AccountOf(ctx, id); err != nil || founder != founders[id] {
				t.Errorf("the founder of %d is %d, %v, and of several %d", id, founder, err, founders[id])
			}
		}
		subscriptions, err := r.ListByOrganizations(ctx, []int64{1, 2})
		if one, of := r.GetByOrganization(ctx, 1); err != nil || of != nil || len(subscriptions) != 1 || !reflect.DeepEqual(subscriptions[1], one) {
			t.Errorf("rows: %+v, %v, want %+v, %v", subscriptions, err, one, of)
		}
		for id, want := range map[int64][]int64{1: {1, 2}, 2: {3, 4}, 3: nil} {
			if ids, err := r.ListAccountsIn(ctx, id); err != nil || !slices.Equal(ids, want) {
				t.Errorf("accounts of %d: %v, %v", id, ids, err)
			}
		}
		must(t, db.Exec("DELETE FROM addon_authn_frozen").Error)
		for i, ends := range []time.Duration{time.Hour, -time.Hour} {
			must(t, db.Exec("INSERT INTO addon_authn_invitations (id, created_at, expires_at, invited_by, organization_id, email, role) VALUES (?, ?, ?, 7, 1, ?, 2)", i+1, now, time.Now().UTC().Add(ends), fmt.Sprintf("p%d@example.com", i)).Error)
		}
		for id, want := range map[int64][2]int64{1: {2, 1}, 2: {1, 0}, 3: {}} {
			if in, invited, err := r.CountPlaces(ctx, id); err != nil || [2]int64{in, invited} != want {
				t.Errorf("seats taken in %d: %d and %d, %v", id, in, invited, err)
			}
		}

		// Every account of an organization at one, the frozen ones too, but not
		// at a price that is not known here.
		for id, of := range map[int64]int64{11: 1, 13: 2} {
			must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 1)", id, now, of, id).Error)
		}
		must(t, db.Create(&model.Subscription{OrganizationID: 2, Status: model.StatusEnded}).Error,
			db.Exec("INSERT INTO addon_authn_frozen (id, created_at, organization_id, user_id) VALUES (14, ?, 2, 14)", now).Error)
		listed := func(want []int64, statuses ...model.Status) {
			t.Helper()
			if ids, err := r.ListAccounts(ctx, statuses, ""); err != nil || !slices.Equal(ids, want) {
				t.Errorf("accounts at %v: %v, %v, want %v", statuses, ids, err, want)
			}
		}
		listed([]int64{1, 2, 3, 11, 13, 14}, model.StatusNone, model.StatusEnded)
		listed([]int64{3, 13, 14}, model.StatusEnded)
		// An unpaid one of the account that is asked about, and no other.
		for account, want := range map[string][]int64{"acct_1": {3, 13, 14}, "acct_2": nil} {
			must(t, db.Exec("UPDATE addon_stripe_subscriptions SET status = ?, stripe_account = 'acct_1' WHERE organization_id = 2", model.StatusUnpaid).Error)
			if ids, err := r.ListAccounts(ctx, []model.Status{model.StatusUnpaid}, account); err != nil || !slices.Equal(ids, want) {
				t.Errorf("unpaid in %s: %v, %v", account, ids, err)
			}
		}
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = 2", model.StatusEnded).Error)
		listed(nil, model.StatusFree)
		must(t, db.Exec("UPDATE addon_stripe_subscriptions SET unknown_price = ? WHERE organization_id = 2", true).Error)
		listed([]int64{1, 2, 11}, model.StatusNone, model.StatusEnded)
	})
}

// A trial goes with its person, and a reading that began before cannot bring
// them back. A record stays as it was first written.
func TestRecordsAndTrials(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		ctx, r := In(db.WithContext(t.Context()))
		at := time.Unix(1_800_000_000, 0).UTC()
		for range 2 {
			must(t, r.CreateTrial(ctx, model.Trial{UserID: 7, CreatedAt: at}))
		}
		must(t, r.CreateTrial(ctx, model.Trial{UserID: 8, CreatedAt: at}))
		must(t, db.Create(&[]model.Subscription{{OrganizationID: 1, CheckoutUserID: 7}, {OrganizationID: 2, CheckoutUserID: 8}}).Error)
		before, err := r.GetByOrganization(ctx, 1)
		must(t, err)
		must(t, r.ForgetPerson(ctx, 7))
		if saved, err := r.SaveReading(ctx, before); err != nil || saved {
			t.Errorf("read before they were forgotten: %v, %v", saved, err)
		}
		if deleted, err := r.DeleteAsRead(ctx, before); err != nil || deleted {
			t.Errorf("deleted as read before: %v, %v", deleted, err)
		}
		for id, want := range map[int64]bool{7: false, 8: true, 9: false} {
			if has, err := r.HasTrial(ctx, id); err != nil || has != want {
				t.Errorf("a trial of %d: %v, %v", id, has, err)
			}
		}
		for id, want := range map[int64]int64{1: 0, 2: 8} {
			if row, err := r.GetByOrganization(ctx, id); err != nil || row.CheckoutUserID != want {
				t.Errorf("the checkout of %d is %d's, %v", id, row.CheckoutUserID, err)
			}
		}
		for _, customer := range []string{"cus_1", "cus_2"} {
			must(t, r.CreateRecord(ctx, model.Record{SubscriptionID: "sub_1", OrganizationID: 1, CreatedAt: at, CustomerID: customer}))
		}
		var kept []model.Record
		must(t, db.Find(&kept).Error)
		if len(kept) != 1 || kept[0].CustomerID != "cus_1" {
			t.Errorf("kept %+v", kept)
		}
		must(t, db.Create(&[]model.Consent{{CheckoutID: "cs_1", OrganizationID: 1, UserID: 7}, {CheckoutID: "cs_2", OrganizationID: 3, UserID: 7}}).Error,
			r.CreateConsent(ctx, model.Consent{CheckoutID: "cs_3", OrganizationID: 2, UserID: 8, CreatedAt: at}))
		must(t, r.SaveAccountID(ctx, 8, 1), r.DeleteConsents(ctx))
		var agreed []model.Consent
		must(t, db.Order("checkout_id").Find(&agreed).Error)
		if len(agreed) != 2 || agreed[0].CheckoutID != "cs_1" || agreed[0].UserID != 7 || agreed[1].UserID != 1 {
			t.Errorf("agreed to %+v", agreed)
		}
		for _, tc := range []struct {
			id    int64
			page  string
			found bool
		}{{2, "cs_3", true}, {1, "cs_3", false}, {2, "cs_9", false}} {
			if got, found, err := r.GetConsent(ctx, tc.id, tc.page); err != nil || found != tc.found || found && got.UserID != 1 {
				t.Errorf("agreed to by %d on %s: %+v, %v, %v", tc.id, tc.page, got, found, err)
			}
		}
		for id, want := range map[int64]bool{1: true, 2: true, 3: false} {
			if has, err := r.HasConsent(ctx, id); err != nil || has != want {
				t.Errorf("anything agreed to for %d: %v, %v", id, has, err)
			}
		}
		if row, err := r.GetByOrganization(ctx, 2); err != nil || row.CheckoutUserID != 1 {
			t.Errorf("after a new id the checkout is %d's, %v", row.CheckoutUserID, err)
		}
		if has, err := r.HasTrial(ctx, 1); err != nil || !has {
			t.Errorf("after a new id: %v, %v", has, err)
		}
		must(t, r.CreateRecord(ctx, model.Record{SubscriptionID: "sub_2", OrganizationID: 2, CreatedAt: at, EndedAt: at}))
		for _, want := range []int64{1, 0} { // the first has no end, which is long ago
			if n, err := r.DeleteRecords(ctx, at.Local()); err != nil || n != want {
				t.Errorf("%d deleted, %v, want %d", n, err, want)
			}
		}
		row, err := r.GetByOrganization(ctx, 2)
		must(t, err)
		for _, want := range []bool{true, false} {
			if deleted, err := r.DeleteAsRead(ctx, row); err != nil || deleted != want {
				t.Errorf("deleted %v, %v, want %v", deleted, err, want)
			}
		}
		conns, err := db.DB()
		must(t, err, conns.Close())
		if err := r.ForgetPerson(ctx, 8); err == nil {
			t.Error("forgotten without a database")
		}
	})
}

func TestAway(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		conns, err := db.DB()
		must(t, err, conns.Close())
		r := repo(db)
		calls := map[string]error{
			"Transaction": r.Transaction(ctx, func(Repository) error { return nil }), "Delete": r.Delete(ctx, []int64{1}),
		}
		_, calls["CreatePlan"] = r.CreatePlan(ctx, model.Plan{ID: 1})
		_, calls["ListPrices"] = r.ListPrices(ctx, []string{"a"})
		_, calls["CountOrganizationsWithoutRow"] = r.CountOrganizationsWithoutRow(ctx)
		_, calls["ListOrganizationsWithoutRow"] = r.ListOrganizationsWithoutRow(ctx, 0, 1)
		_, calls["ListWithoutOrganization"] = r.ListWithoutOrganization(ctx)
		_, calls["Create"] = r.Create(ctx, rows(1))
		_, calls["HasConsent"] = r.HasConsent(ctx, 1)
		_, calls["ListConsentsOfNoAdmin"] = r.ListConsentsOfNoAdmin(ctx, now)
		_, _, calls["GetConsent"] = r.GetConsent(ctx, 1, "cs_1")
		_, calls["GetByOrganization"] = r.GetByOrganization(ctx, 1)
		_, calls["SaveReading"] = r.SaveReading(ctx, model.Subscription{})
		_, calls["CountOfOtherAccounts"] = r.CountOfOtherAccounts(ctx, "acct_1")
		_, calls["ListDue"] = r.ListDue(ctx, "acct_1", now, 1)
		_, _, calls["HoldChange"] = r.HoldChange(ctx, 1, time.Now, time.Minute)
		calls["EndHold"] = r.EndHold(ctx, 1, Hold{})
		_, calls["SaveNextSync"] = r.SaveNextSync(ctx, model.Subscription{}, now)
		calls["SaveBritish"] = r.SaveBritish(ctx, 1, true)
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

// The time of a hold begins once there is one, however long that took. Who has
// to wait too long for it is told that somebody else changes something, and
// lets go of the organization, which others wait for.
func TestAHoldBeginsWithTheRow(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		if db.Name() != "postgres" {
			t.Skip("SQLite has one writer, and its own time to wait for it")
		}
		r := repo(db)
		organization(t, db, 1)
		must(t, db.Create(&model.Subscription{OrganizationID: 1, Status: model.StatusActive}).Error)
		other := db.Begin()
		must(t, other.Exec("UPDATE addon_stripe_subscriptions SET seats = 3 WHERE organization_id = 1").Error)
		began := time.Now()
		if h, is, err := r.HoldChange(ctx, 1, time.Now, time.Minute); is || err != nil || h != (Hold{}) {
			t.Errorf("held what somebody else has: %+v, %v, %v", h, is, err)
		}
		if took := time.Since(began); took < 2*time.Second || took > 15*time.Second {
			t.Errorf("told after %v", took)
		}
		let := make(chan error)
		go func() {
			time.Sleep(1500 * time.Millisecond)
			let <- other.Commit().Error
		}()
		began = time.Now()
		h, is, err := r.HoldChange(ctx, 1, time.Now, time.Minute)
		must(t, err, <-let)
		if !is || h.Until < began.Add(time.Minute+time.Second).Unix() {
			t.Errorf("%v, and the wait is of its time: until %d, asked at %d", is, h.Until, began.Unix())
		}
	})
}

// What Stripe reports is stored once nobody else holds the organization, as
// somebody does who is joining. When that takes too long nothing is stored, and
// whoever read it asks Stripe again.
func TestAReadingWaitsForWhoJoins(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		organization(t, db, 1)
		must(t, db.Create(&model.Subscription{OrganizationID: 1, Status: model.StatusActive, Seats: 2}).Error)
		read, err := r.GetByOrganization(ctx, 1)
		must(t, err)
		read.Seats = 1
		joining := func() *gorm.DB {
			t.Helper()
			tx := db.Begin()
			_, err := authn.HoldPeople(tx, 1)
			must(t, tx.Error, err)
			return tx
		}
		tx, done := joining(), make(chan error, 1)
		go func() {
			ok, err := r.SaveReading(ctx, read)
			if err == nil && !ok {
				err = errors.New("it was not saved")
			}
			done <- err
		}()
		select {
		case err := <-done:
			t.Errorf("it did not wait: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		must(t, tx.Commit().Error, <-done)
		if row, err := r.GetByOrganization(ctx, 1); err != nil || row.Seats != 1 {
			t.Errorf("then %+v, %v", row, err)
		}
		// One whose organization is gone is read all the same, to be ended.
		must(t, db.Create(&model.Subscription{OrganizationID: 9, Status: model.StatusActive}).Error)
		gone, err := r.GetByOrganization(ctx, 9)
		must(t, err)
		if ok, err := r.SaveReading(ctx, gone); err != nil || !ok {
			t.Errorf("without its organization: %v, %v", ok, err)
		}
		if db.Name() != "postgres" {
			return // it has its own time to wait
		}
		tx = joining()
		read.Readings++
		if ok, err := r.SaveReading(ctx, read); err != nil || ok {
			t.Errorf("others have it: %v, %v", ok, err)
		}
		must(t, tx.Rollback().Error)
	})
}
