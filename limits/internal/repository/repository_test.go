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
	"slices"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

const ada, bob, nobody = int64(7), int64(8), int64(9)

var (
	ctx  = context.Background()
	down = errors.New("down")
)

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// onEachDatabase runs run on SQLite, and on Postgres when
// AGENTRQ_TEST_POSTGRES_DSN names one, with the server's tables, the sign-in
// add-on's and this one's, and Ada and Bob in an organization each. SQLite's
// DSN is an operator's own, without _txlock=immediate.
func onEachDatabase(t *testing.T, run func(t *testing.T, db *gorm.DB)) {
	quiet := &gorm.Config{Logger: logger.Discard, TranslateError: true}
	start := func(t *testing.T, d gorm.Dialector) {
		db, err := columnstest.Open(d, quiet)
		must(t, err)
		conns, err := db.DB()
		must(t, err)
		t.Cleanup(func() { _ = conns.Close() })
		must(t, addontest.Migrate(db), db.AutoMigrate(authn.AddOn.Models...), db.AutoMigrate(&model.Limit{}, &model.Job{}))
		for _, user := range []int64{ada, bob} {
			must(t, db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (?, ?, ?, 'Personal', 1)", user*10, time.Now(), time.Now()).Error,
				db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 1)", user, time.Now(), user*10, user).Error)
		}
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
		name := fmt.Sprintf("limits_repo_%d", time.Now().UnixNano())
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

func set(t testing.TB, db *gorm.DB, id int64, plan int16, kind string, value int64) {
	t.Helper()
	must(t, db.Create(&model.Limit{ID: id, CreatedAt: time.Now(), UpdatedAt: time.Now(), Plan: plan, Kind: kind, Value: value}).Error)
}

func session(db *gorm.DB, id, user int64, kind, status string) error {
	return db.Table("sessions").Create(map[string]any{"id": id, "user_id": user, "machine_id": 1, "workspace_id": 1, "kind": kind, "status": status,
		"created_at": time.Now(), "updated_at": time.Now()}).Error
}

func machine(db *gorm.DB, id, user int64) error {
	return db.Table("machines").Create(map[string]any{"id": id, "user_id": user, "name": "m", "token_hash": fmt.Sprint(id), "created_at": time.Now(), "updated_at": time.Now()}).Error
}

func count(t testing.TB, db *gorm.DB, table string) (n int64) {
	t.Helper()
	must(t, db.Table(table).Count(&n).Error)
	return n
}

// defaultFor makes a system default, unless its kind has one.
func defaultFor(t testing.TB, r Repository, id int64, kind string, value int64, at time.Time) bool {
	t.Helper()
	made, err := r.CreateLimit(ctx, model.Limit{ID: id, CreatedAt: at, UpdatedAt: at, Kind: kind, Value: value})
	must(t, err)
	return made
}

// Each plan has its own row of a kind, and what is done to one leaves the
// others as they are.
func TestLimitRows(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r, at := repo(db), time.Now().Truncate(time.Second)
		set(t, db, 1, 2, "agents", model.Default)
		if _, err := r.HoldLimit(ctx, 0, "agents"); !errors.Is(err, ErrNotFound) {
			t.Errorf("with none set: %v", err)
		}
		if !defaultFor(t, r, 2, "machines", 4, at) || !defaultFor(t, r, 3, "agents", 3, at) || defaultFor(t, r, 4, "agents", 9, at) {
			t.Error("a kind has one default, made once")
		}
		for plan, id := range map[int16]int64{0: 3, 2: 1} {
			if l, err := r.HoldLimit(ctx, plan, "agents"); err != nil || l.ID != id {
				t.Errorf("plan %d: %+v, %v", plan, l, err)
			}
		}
		later := at.Add(time.Minute)
		must(t, r.SaveLimit(ctx, model.Limit{Kind: "agents", Value: 5, UpdatedAt: later}), r.SaveLimit(ctx, model.Limit{Plan: 2, Kind: "agents", Value: 6, UpdatedAt: at}))
		rows, err := r.ListLimits(ctx)
		if err != nil || len(rows) != 3 || rows[0].ID != 3 || rows[0].Value != 5 || !rows[0].CreatedAt.Equal(at) || !rows[0].UpdatedAt.Equal(later) || rows[1].Kind != "machines" || !rows[1].UpdatedAt.Equal(at) || rows[2].Plan != 2 || rows[2].Value != 6 {
			t.Errorf("saved %+v, %v", rows, err)
		}
		if rows, err := r.ListLimitsOf(ctx, "agents", []int16{2, 0, 7}); err != nil || len(rows) != 2 || rows[0].ID != 3 || rows[1].ID != 1 {
			t.Errorf("two plans' agents: %+v, %v", rows, err)
		}
		last := later.Add(time.Minute)
		for _, c := range []struct {
			kind  string
			least int64
			want  bool
		}{{"agents", 7, false}, {"things", 0, false}, {"agents", 5, true}} {
			if moved, err := r.SaveLimitTimes(ctx, c.kind, c.least, last); err != nil || moved != c.want {
				t.Errorf("%s, at least %d: moved %v, %v", c.kind, c.least, moved, err)
			}
		}
		rows, err = r.ListLimits(ctx)
		if err != nil || !rows[0].UpdatedAt.Equal(last) || !rows[1].UpdatedAt.Equal(at) || !rows[2].UpdatedAt.Equal(last) {
			t.Errorf("moved to %+v, %v", rows, err)
		}
		must(t, r.DeleteLimit(ctx, 0, "agents"), r.DeleteLimit(ctx, 0, "machines"))
		if n := count(t, db, "addon_limits_limits"); n != 1 {
			t.Errorf("%d rows are left, want the plan's", n)
		}
		must(t, db.Migrator().DropTable(&model.Limit{}))
		if _, err := r.HoldLimit(ctx, 0, "agents"); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("without a table: %v", err)
		}
		if err := r.SaveLimit(ctx, model.Limit{Kind: "agents"}); err == nil {
			t.Error("saved without a table")
		}
	})
}

// A transaction is all done or not at all, also the one the server began.
func TestTransaction(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		for _, c := range []struct {
			end  error
			want int64
		}{{down, 0}, {nil, 1}} {
			err := r.Transaction(ctx, func(tx Repository) error {
				defaultFor(t, tx, 1, "agents", 1, time.Now())
				return c.end
			})
			if !errors.Is(err, c.end) || count(t, db, "addon_limits_limits") != c.want {
				t.Errorf("ended with %v: %v", c.end, err)
			}
		}
		must(t, db.Exec("DELETE FROM addon_limits_limits").Error)
		_ = db.WithContext(context.WithValue(ctx, ada, "tx")).Transaction(func(tx *gorm.DB) error {
			if ContextOf(tx).Value(ada) != "tx" {
				t.Error("the transaction's context is lost")
			}
			defaultFor(t, Within(tx), 1, "agents", 1, time.Now())
			return down
		})
		if n := count(t, db, "addon_limits_limits"); n != 0 {
			t.Errorf("%d rows of a transaction undone", n)
		}
	})
}

// What is counted, and whose.
func TestCounts(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		for i, status := range []string{"starting", "running", "exited", "away"} {
			must(t, session(db, int64(i+1), ada, "claude-code", status))
		}
		must(t, session(db, 10, ada, "acp-login", "running"), session(db, 11, bob, "claude-code", "running"), machine(db, 1, ada), machine(db, 2, ada), machine(db, 3, bob))
		if n, err := r.CountSessions(ctx, ada, model.ActiveStatuses, model.SignInKind); err != nil || n != 2 {
			t.Errorf("%d sessions, %v", n, err)
		}
		if n, err := r.CountMachines(ctx, ada); err != nil || n != 2 {
			t.Errorf("%d machines, %v", n, err)
		}
		if n, err := r.CountSessionsBy(ctx, []int64{ada, bob, nobody}, model.ActiveStatuses, model.SignInKind); err != nil || !maps.Equal(n, map[int64]int64{ada: 2, bob: 1}) {
			t.Errorf("sessions of each: %v, %v", n, err)
		}
		if n, err := r.CountMachinesBy(ctx, []int64{ada, nobody}); err != nil || !maps.Equal(n, map[int64]int64{ada: 2}) {
			t.Errorf("machines of each: %v, %v", n, err)
		}
		for account, want := range map[int64]bool{ada: true, nobody: false} {
			if held, err := r.HoldOrganization(ctx, account); err != nil || held != want {
				t.Errorf("%d: held %v, %v", account, held, err)
			}
		}
		// Bob's second account is in Ada's organization, and Cy left it: what
		// each of its accounts runs is counted, and nobody else's.
		must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (99, ?, ?, ?, 2)", time.Now(), ada*10, bob).Error,
			db.Exec("INSERT INTO addon_authn_frozen (id, created_at, organization_id, user_id) VALUES (98, ?, ?, 12)", time.Now(), ada*10).Error,
			session(db, 20, 99, "claude-code", "running"), session(db, 21, 99, "acp-login", "running"), session(db, 22, 98, "claude-code", "starting"), session(db, 23, 98, "claude-code", "exited"))
		each, err := r.CountSessionsOfEach(ctx, ada*10, model.ActiveStatuses, model.SignInKind)
		if slices.Sort(each); err != nil || !slices.Equal(each, []int64{1, 1, 2}) {
			t.Errorf("of each account: %v, %v", each, err)
		}
		// In the order of the organizations, whatever that of the accounts.
		for accounts, want := range map[*[]int64][]model.Membership{
			{bob, 99, nobody, 98}: {{ID: 99, OrganizationID: ada * 10}, {ID: bob, OrganizationID: bob * 10}},
			{nobody}:              nil,
		} {
			if got, err := r.ListMemberships(ctx, *accounts); err != nil || !slices.Equal(got, want) {
				t.Errorf("of %v: %+v, %v", *accounts, got, err)
			}
		}
	})
}

// state is a database's error with an SQLSTATE, as Postgres's driver has it.
type state string

func (s state) Error() string    { return "state " + string(s) }
func (s state) SQLState() string { return string(s) }

// Another transaction's doing is told from other errors.
func TestWrittenMeanwhile(t *testing.T) {
	for err, want := range map[error]bool{state("40001"): true, fmt.Errorf("insert: %w", state("40P01")): true, state("57014"): false, down: false, nil: false} {
		if WrittenMeanwhile(err) != want {
			t.Errorf("%v: want %v", err, want)
		}
	}
	if ErrNotFound.Error() != "not found" {
		t.Error(ErrNotFound)
	}
}
