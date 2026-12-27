// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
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
		limit.Keep(Place)
		t.Cleanup(func() { limit.Keep(nil) })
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

func TestMain(m *testing.M) {
	// As the add-on's init does.
	limit.Register(Agents)
	limit.Register(Machines)
	os.Exit(m.Run())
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

// startAgent saves a session as the server does before it starts an agent, with
// the hook in the same transaction.
func startAgent(db *gorm.DB, id, user int64) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := session(tx, id, user, "claude-code", "starting"); err != nil {
			return err
		}
		return Hooks.AgentStarting(tx, addon.AgentSession{ID: id, UserID: user})
	})
}

func enrol(db *gorm.DB, id, user int64) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := machine(tx, id, user); err != nil {
			return err
		}
		return Hooks.ObjectCreated(tx, addon.Object{Type: addon.ObjectMachine, ID: id, UserID: user})
	})
}

func refused(err error) bool {
	var r *addon.Refusal
	return errors.As(err, &r)
}

func count(t testing.TB, db *gorm.DB, table string) (n int64) {
	t.Helper()
	must(t, db.Table(table).Count(&n).Error)
	return n
}

// change sets kind to value over was, or over whatever it holds when was is
// none; id and at are those of a row it makes.
func change(id int64, at time.Time, kind string, value int64, was ...int64) model.Change {
	c := model.Change{Limit: model.Limit{ID: id, CreatedAt: at, UpdatedAt: at, Kind: kind, Value: value}}
	if len(was) > 0 {
		c.Was = &was[0]
	}
	return c
}

// saved makes the changes, and says what each did and which were refused.
func saved(t testing.TB, db *gorm.DB, changes ...model.Change) ([]model.Outcome, []string) {
	t.Helper()
	done, stale, err := repo(db).SaveDefaults(ctx, changes)
	must(t, err)
	return done, stale
}

// values are the system defaults that are set.
func values(t testing.TB, db *gorm.DB) map[string]int64 {
	t.Helper()
	rows, err := repo(db).Defaults(ctx)
	must(t, err)
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Kind] = r.Value
	}
	return out
}

// The system's rows alone are read, changed and removed: a plan's, which a
// later release writes, stays as it is.
func TestDefaults(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		set(t, db, 1, 2, "agents", model.Default)
		if rows, err := r.Defaults(ctx); err != nil || len(rows) != 0 {
			t.Errorf("with none set: %+v, %v", rows, err)
		}
		made := time.Now().Add(-time.Hour).Truncate(time.Second)
		did := func(want []model.Outcome, changes ...model.Change) {
			t.Helper()
			if done, stale := saved(t, db, changes...); len(stale) != 0 || !slices.Equal(done, want) {
				t.Errorf("did %+v, refused %v, want %+v", done, stale, want)
			}
		}
		none := model.Outcome{}
		over := func(v int64) model.Outcome { return model.Outcome{Before: v, Written: true} }
		did([]model.Outcome{over(model.Unlimited), over(model.Unlimited)}, change(2, made, "machines", 4), change(3, made, "agents", 3, model.Unlimited))
		later := made.Add(time.Minute)
		did([]model.Outcome{over(3)}, change(4, later, "agents", 5, 3))
		rows, err := r.Defaults(ctx)
		if err != nil || len(rows) != 2 || rows[0].ID != 3 || rows[0].Value != 5 || !rows[0].CreatedAt.Equal(made) || !rows[0].UpdatedAt.Equal(later) || rows[1].Kind != "machines" || rows[1].Value != 4 {
			t.Errorf("saved %+v, %v", rows, err)
		}
		// What is saved as it is stays as it was, its time too: a number of
		// days waits a day from when it changed.
		again := later.Add(time.Minute)
		did([]model.Outcome{{}}, change(8, again, "agents", 5, 5))
		did([]model.Outcome{{}}, change(8, again, "agents", 5))
		if rows, err := r.Defaults(ctx); err != nil || !rows[0].UpdatedAt.Equal(later) {
			t.Errorf("saved again as it was: %+v, %v", rows, err)
		}
		did([]model.Outcome{over(4)}, change(5, later, "machines", model.Unlimited, 4))
		did([]model.Outcome{none}, change(6, later, "machines", model.Unlimited))
		if n := count(t, db, "addon_limits_limits"); n != 2 {
			t.Errorf("%d rows are left, want the agents' and the plan's", n)
		}
	})
}

// A save over a value that is another by now is refused whole, and names every
// such kind. One that sets what is there already overwrites nothing.
func TestSaveOverAChange(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		at := time.Now()
		set(t, db, 1, model.SystemDefault, "agents", 5)
		for name, changes := range map[string][]model.Change{
			"another number":       {change(2, at, "machines", 9, model.Unlimited), change(3, at, "agents", 9, 4)},
			"there was none":       {change(2, at, "machines", 9, model.Unlimited), change(3, at, "agents", 9, model.Unlimited)},
			"removed meanwhile":    {change(2, at, "machines", 9, 2)},
			"a removal over a set": {change(2, at, "agents", model.Unlimited, 4)},
		} {
			done, stale := saved(t, db, changes...)
			want := changes[len(changes)-1].Kind
			if done != nil || !slices.Equal(stale, []string{want}) || !maps.Equal(values(t, db), map[string]int64{"agents": 5}) {
				t.Errorf("%s: did %+v, refused %v, left %v", name, done, stale, values(t, db))
			}
		}
		if _, stale := saved(t, db, change(2, at, "machines", 1, 7), change(3, at, "agents", 1, 7)); !slices.Equal(stale, []string{"agents", "machines"}) {
			t.Errorf("both changed: refused %v", stale)
		}
		done, stale := saved(t, db, change(2, at, "agents", 5, 4), change(3, at, "machines", model.Unlimited, 7), change(4, at, "things", 1, model.Unlimited))
		if len(stale) != 0 || done[0].Written || done[1].Written || !done[2].Written || !maps.Equal(values(t, db), map[string]int64{"agents": 5, "things": 1}) {
			t.Errorf("what is there already: did %+v, refused %v, left %v", done, stale, values(t, db))
		}
		// A value a later release means something by reads as unlimited.
		set(t, db, 9, model.SystemDefault, "later", -7)
		if done, stale := saved(t, db, change(10, at, "later", 2, model.Unlimited)); len(stale) != 0 || done[0].Before != model.Unlimited {
			t.Errorf("over a later release's value: %+v, %v", done, stale)
		}
	})
}

// Of two saves at once over the same value, one is made and the other refused
// whole, whether there was a value or not.
func TestTwoSavesAtOnce(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for round, was := range []int64{model.Unlimited, 1, 2, 3, 4, 5} {
			must(t, db.Exec("DELETE FROM addon_limits_limits").Error)
			if was != model.Unlimited {
				set(t, db, 1, model.SystemDefault, "machines", was)
			}
			var (
				wg    sync.WaitGroup
				stale [2][]string
				mine  = [2]string{"agents", "things"}
			)
			for i := range int64(2) {
				wg.Add(1)
				go func() {
					defer wg.Done()
					// Each has a change of its own too, and they are listed
					// in opposite orders.
					changes := []model.Change{change(10+i, time.Now(), mine[i], 7, model.Unlimited), change(20+i, time.Now(), "machines", 100+i, was)}
					if i == 1 {
						slices.Reverse(changes)
					}
					var err error
					if _, stale[i], err = repo(db).SaveDefaults(ctx, changes); err != nil {
						t.Error(err)
					}
				}()
			}
			wg.Wait()
			won := 0
			if len(stale[0]) > 0 {
				won = 1
			}
			want := map[string]int64{"machines": 100 + int64(won), mine[won]: 7}
			if len(stale[won]) != 0 || !slices.Equal(stale[1-won], []string{"machines"}) || !maps.Equal(values(t, db), want) {
				t.Fatalf("round %d: refused %v, left %v", round, stale, values(t, db))
			}
		}
	})
}

func TestErrorsReadAsTheirText(t *testing.T) {
	if errStale.Error() != "limits: a value is another by now" {
		t.Error(errStale)
	}
}

// Where REPEATABLE READ is the database's default, Postgres ends a save over a
// row changed since it began: that one is refused as any other.
func TestSaveOnASnapshot(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		if db.Name() != "postgres" {
			t.Skip("SQLite has no such level")
		}
		set(t, db, 1, model.SystemDefault, "agents", 1)
		for _, was := range [][]int64{{1}, nil} {
			must(t, db.Exec("UPDATE addon_limits_limits SET value = 1").Error)
			var (
				stale []string
				err   error
			)
			_ = db.Transaction(func(tx *gorm.DB) error {
				must(t, tx.Exec("SELECT * FROM addon_limits_limits").Error, db.Exec("UPDATE addon_limits_limits SET value = 2").Error)
				_, stale, err = repo(tx).SaveDefaults(ctx, []model.Change{change(2, time.Now(), "agents", 3, was...)})
				return err
			}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
			if was != nil && (err != nil || !slices.Equal(stale, []string{"agents"})) || was == nil && (err == nil || stale != nil) {
				t.Errorf("over %v: refused %v, %v", was, stale, err)
			}
		}
	})
}

// What is an agent, and whose: a sign-in, an ended one, one waiting to be
// started again and another organization's take no place.
func TestAgents(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for i, status := range []string{"exited", "killed", "failed", "away"} {
			must(t, session(db, int64(i+1), ada, "claude-code", status))
		}
		must(t, session(db, 10, ada, "acp-login", "running"), session(db, 11, bob, "claude-code", "running"), session(db, 12, bob, "claude-code", "running"))
		set(t, db, 1, model.SystemDefault, "agents", 2)
		must(t, startAgent(db, 20, ada), startAgent(db, 21, ada))
		before := count(t, db, "sessions")
		if err := startAgent(db, 22, ada); !refused(err) || count(t, db, "sessions") != before {
			t.Errorf("a third agent: %v, %d sessions", err, count(t, db, "sessions"))
		}
		if err := startAgent(db, 23, bob); !refused(err) {
			t.Errorf("Bob, who has two: %v", err)
		}
		must(t, db.Table("sessions").Where("id = 20").Update("status", "exited").Error)
		if err := startAgent(db, 24, ada); err != nil {
			t.Errorf("once one has ended: %v", err)
		}
		// Its machine silent, an agent's place is free; back, it goes on, and
		// only the next one is refused.
		must(t, db.Table("sessions").Where("id = 21").Update("status", "away").Error, startAgent(db, 25, ada),
			db.Table("sessions").Where("id = 21").Update("status", "running").Error)
		if err := startAgent(db, 26, ada); !refused(err) {
			t.Errorf("with three, one of them back: %v", err)
		}
	})
}

func TestMachines(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		set(t, db, 1, model.SystemDefault, "machines", 1)
		must(t, enrol(db, 1, ada), enrol(db, 2, bob))
		if err := enrol(db, 3, ada); !refused(err) || count(t, db, "machines") != 2 {
			t.Errorf("a second machine: %v, %d machines", err, count(t, db, "machines"))
		}
		// Another thing made takes no machine's place.
		if err := Hooks.ObjectCreated(db, addon.Object{Type: addon.ObjectWorkspace, ID: 1, UserID: ada}); err != nil {
			t.Errorf("a workspace: %v", err)
		}
		// Lowering a limit removes nothing, and 0 is none more.
		saved(t, db, change(9, time.Now(), "machines", 0))
		if err := enrol(db, 4, bob); !refused(err) || count(t, db, "machines") != 2 {
			t.Errorf("with 0: %v, %d machines", err, count(t, db, "machines"))
		}
	})
}

// Nothing is limited by a kind with no limit, one that is unlimited, a value
// of a later release, a plan's limit, for an account with no organization, or
// while the add-on is off.
func TestNoLimit(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		id := int64(0)
		both := func(when string, user int64) {
			t.Helper()
			for range 2 {
				id++
				if err := enrol(db, id, user); err != nil {
					t.Errorf("%s: %v", when, err)
				}
			}
		}
		set(t, db, 1, 1, "machines", 0)
		set(t, db, 2, model.SystemDefault, "agents", 0)
		both("no limit but a plan's and another kind's", ada)
		set(t, db, 3, model.SystemDefault, "machines", model.Unlimited)
		both("unlimited", ada)
		must(t, db.Model(&model.Limit{}).Where("id = 3").Update("value", -9).Error)
		both("a value of a later release", ada)
		must(t, db.Model(&model.Limit{}).Where("id = 3").Update("value", 0).Error)
		both("no organization", nobody)
		limit.Keep(nil)
		both("off", ada)
	})
}

// Of many at once, on connections of their own as those of a cluster's
// servers are, exactly as many as there are places get one.
func TestTheLastPlaceIsGivenOnce(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		set(t, db, 1, model.SystemDefault, "agents", 3)
		const asking = 12
		errs := make([]error, asking)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = startAgent(db, int64(100+i), ada)
			}()
		}
		wg.Wait()
		given := 0
		for _, err := range errs {
			if err == nil {
				given++
			} else if !refused(err) {
				t.Errorf("neither given nor refused: %v", err)
			}
		}
		if n := count(t, db, "sessions"); given != 3 || n != 3 {
			t.Errorf("%d were given a place, and %d sessions are there, want 3", given, n)
		}
	})
}

// What cannot be read gives no place, and is no refusal either.
func TestPlaceFails(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		set(t, db, 1, model.SystemDefault, "machines", 5)
		var failing string
		fail := func(tx *gorm.DB) {
			if tx.Statement.Table == failing {
				_ = tx.AddError(down)
			}
		}
		must(t, db.Callback().Query().Before("gorm:query").Register("fail", fail), db.Callback().Update().Before("gorm:update").Register("fail", fail))
		for i, table := range []string{"addon_limits_limits", "addon_authn_organizations", "machines"} {
			failing = table
			if err := enrol(db, int64(i+1), ada); !errors.Is(err, down) || refused(err) {
				t.Errorf("%s: %v", table, err)
			}
		}
		failing = ""
		if n := count(t, db, "machines"); n != 0 {
			t.Errorf("%d machines are left", n)
		}
	})
}

// state is a database's error with an SQLSTATE, as Postgres's driver has it.
type state string

func (s state) Error() string    { return "state " + string(s) }
func (s state) SQLState() string { return string(s) }

// tryAgain is whether err asks the person to try again.
func tryAgain(err error) bool {
	var r *addon.Refusal
	return errors.As(err, &r) && r.Status == http.StatusConflict
}

// Whom the database ends for somebody else's transaction is asked to try
// again; its other errors are failures.
func TestTakenMeanwhile(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		set(t, db, 1, model.SystemDefault, "machines", 5)
		var failing error
		must(t, db.Callback().Update().Before("gorm:update").Register("fail", func(tx *gorm.DB) {
			if failing != nil {
				_ = tx.AddError(failing)
			}
		}))
		for code, want := range map[state]bool{"40001": true, "40P01": true, "57014": false} {
			failing = code
			if err := enrol(db, 1, ada); err == nil || tryAgain(err) != want {
				t.Errorf("%s: %v, want to be asked to try again: %v", code, err, want)
			}
		}
		failing = nil
		if err := enrol(db, 1, ada); err != nil {
			t.Errorf("tried again: %v", err)
		}
	})
}

// Where a transaction keeps seeing what was there at its start, as with
// REPEATABLE READ for the database's default, whoever comes second is asked to
// try again, and then gets a place: never one too many.
func TestTakenMeanwhileOnASnapshot(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		if db.Name() != "postgres" {
			t.Skip("SQLite lets one write at a time")
		}
		set(t, db, 1, model.SystemDefault, "agents", 2)
		second := func(meanwhile func() error) error {
			return db.Transaction(func(tx *gorm.DB) error {
				must(t, session(tx, 2, ada, "claude-code", "starting"), meanwhile())
				return Hooks.AgentStarting(tx, addon.AgentSession{ID: 2, UserID: ada})
			}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
		}
		if err := second(func() error { return startAgent(db, 1, ada) }); !tryAgain(err) || count(t, db, "sessions") != 1 {
			t.Errorf("second: %v, %d sessions", err, count(t, db, "sessions"))
		}
		if err := second(func() error { return nil }); err != nil {
			t.Errorf("tried again, with a place left: %v", err)
		}
	})
}

// A database that fails is an error, never a refusal or a save.
func TestSaveWithoutATable(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, db.Migrator().DropTable(&model.Limit{}))
		done, stale, err := repo(db).SaveDefaults(ctx, []model.Change{change(1, time.Now(), "agents", 1, model.Unlimited)})
		if done != nil || stale != nil || err == nil {
			t.Errorf("saved without a table: %v, %v, %v", done, stale, err)
		}
	})
}

// Those who save one after another at once are each told of the value the one
// before set, so the audit trail has every step, also from the first one.
func TestSaveAtOnce(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		const admins = 8
		var (
			wg     sync.WaitGroup
			mu     sync.Mutex
			before []int64
		)
		for i := range int64(admins) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				done, _, err := repo(db).SaveDefaults(ctx, []model.Change{change(20+i, time.Now(), "agents", i+1)})
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				before = append(before, done[0].Before)
			}()
		}
		wg.Wait()
		last, ok := values(t, db)["agents"]
		if !ok {
			t.Fatal("nothing was saved")
		}
		// Each value was there once before the next one, but the last.
		slices.Sort(before)
		want := []int64{model.Unlimited}
		for v := range int64(admins) {
			if v+1 != last {
				want = append(want, v+1)
			}
		}
		if !slices.Equal(before, want) {
			t.Errorf("they were told of %v, want %v", before, want)
		}
	})
}

// shared is a kind whose things count for Ada and for Bob, whoever made them,
// as the projects of a team they are both in.
var shared = limit.Kind{Key: "shared", Label: "Shared things", Free: "Drop", Count: func(tx *gorm.DB, _ int64) (n int64, err error) {
	return n, tx.Table("machines").Count(&n).Error
}}

// Those a thing counts for too are held with whoever makes it, each once and
// in the order of the accounts, whoever asks: the other way round, two of them
// would wait for each other.
func TestOthersAreHeldInOneOrder(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		set(t, db, 1, model.SystemDefault, "shared", 5)
		var held []string
		must(t, db.Callback().Update().After("gorm:update").Register("held", func(tx *gorm.DB) {
			held = append(held, tx.Dialector.Explain(tx.Statement.SQL.String(), tx.Statement.Vars...))
		}))
		for who, others := range map[int64][]int64{ada: {bob, ada, nobody}, bob: {nobody, bob, ada}} {
			held = nil
			if err := limit.Take(db, who, shared, others...); err != nil {
				t.Errorf("%d: %v", who, err)
			}
			if len(held) != 3 || !strings.Contains(held[0], fmt.Sprintf("id = %d", ada)) || !strings.Contains(held[1], fmt.Sprintf("id = %d", bob)) {
				t.Errorf("%d, with %v, held %q, want Ada's, then Bob's, then nobody's", who, others, held)
			}
		}
		// Without a number nobody is held, so nobody waits.
		held = nil
		without := shared
		without.Key = "unset"
		if err := limit.Take(db, ada, without, bob); err != nil || len(held) != 0 {
			t.Errorf("without a number: %v, held %q", err, held)
		}
		// Only whoever makes it is asked for a place.
		must(t, db.Model(&model.Limit{}).Where("id = 1").Update("value", 0).Error, machine(db, 1, ada))
		if err := limit.Take(db, nobody, shared, ada, bob); err != nil {
			t.Errorf("one with no organization, beside two with no place: %v", err)
		}
	})
}

// Ada and Bob both go for the last place of a thing that counts for both:
// whoever comes second waits for the first, then finds it taken.
func TestTheLastPlaceIsGivenToOneOfTwoWhoShare(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		if db.Name() != "postgres" {
			t.Skip("SQLite lets one write at a time")
		}
		set(t, db, 1, model.SystemDefault, "shared", 1)
		makes := func(id, who int64, then func()) error {
			return db.Transaction(func(tx *gorm.DB) error {
				must(t, machine(tx, id, who))
				if err := limit.Take(tx, who, shared, ada, bob); err != nil {
					return err
				}
				then()
				return nil
			})
		}
		second := make(chan error, 1)
		must(t, makes(1, bob, func() {
			go func() { second <- makes(2, ada, func() {}) }()
			select {
			case err := <-second:
				second <- err
				t.Errorf("Ada did not wait for Bob: %v", err)
			case <-time.After(300 * time.Millisecond):
			}
		}))
		select {
		case err := <-second:
			if !refused(err) || count(t, db, "machines") != 1 {
				t.Errorf("Ada, after Bob took the last one: %v, %d are there", err, count(t, db, "machines"))
			}
		case <-time.After(10 * time.Second):
			t.Error("Ada still waits")
		}
	})
}

// How many have to go is what a refusal says, also far over a lowered limit.
func TestARefusalSaysHowManyHaveToGo(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for id := range int64(4) {
			must(t, enrol(db, id+1, ada))
		}
		set(t, db, 1, model.SystemDefault, "machines", 4)
		for places, want := range map[int64]string{4: "(4). Remove one first,", 2: "(2). Remove 3 first,"} {
			must(t, db.Model(&model.Limit{}).Where("id = 1").Update("value", places).Error)
			if err := enrol(db, 9, ada); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("with 4 of %d: %v, want %q", places, err, want)
			}
		}
	})
}
