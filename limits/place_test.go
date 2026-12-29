// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limits_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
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
	"github.com/agentrq/agentrq-pro/limits"
	"github.com/agentrq/agentrq-pro/limits/internal/controller"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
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
		limit.Keep(limits.Place)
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

func repo(db *gorm.DB) repository.Repository {
	return repository.New(func(context.Context) *gorm.DB { return db })
}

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
		return limits.AddOn.Hooks.AgentStarting(tx, addon.AgentSession{ID: id, UserID: user})
	})
}

func enrol(db *gorm.DB, id, user int64) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := machine(tx, id, user); err != nil {
			return err
		}
		return limits.AddOn.Hooks.ObjectCreated(tx, addon.Object{Type: addon.ObjectMachine, ID: id, UserID: user})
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
func change(id int64, at time.Time, kind string, value int64, was ...int64) controller.Change {
	c := controller.Change{
		Change: entity.Change{Kind: kind, Value: entity.Value(value)},
		Row:    model.Limit{ID: id, CreatedAt: at, UpdatedAt: at, Kind: kind, Value: value},
	}
	if len(was) > 0 {
		c.Was = ptr(entity.Value(was[0]))
	}
	return c
}

// saved makes the changes, and says what each did and which were refused.
func saved(t testing.TB, db *gorm.DB, changes ...controller.Change) ([]entity.Outcome, []string) {
	t.Helper()
	done, stale, err := controller.SaveLimits(ctx, repo(db), changes)
	must(t, err)
	return done, stale
}

func ptr[T any](v T) *T { return &v }

// values are the system defaults that are set.
func values(t testing.TB, db *gorm.DB) map[string]int64 {
	t.Helper()
	rows, err := system(ctx, repo(db))
	must(t, err)
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Kind] = r.Value
	}
	return out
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
		// The sentence names both ways out: an agent on a machine that does not
		// answer cannot be stopped, and removing the machine frees its place.
		const why = "You have reached your limit of active agent connections (2). Stop one first, remove the machine of one that does not answer, or ask the admin of this server for more."
		if err := startAgent(db, 22, ada); !refused(err) || err.Error() != why || count(t, db, "sessions") != before {
			t.Errorf("a third agent: %v, %d sessions", err, count(t, db, "sessions"))
		}
		// With no place at all, removing a machine would help nobody, and its
		// running agent would be out of reach.
		must(t, db.Model(&model.Limit{}).Where("id = 1").Update("value", 0).Error)
		if err := startAgent(db, 22, ada); !refused(err) || strings.Contains(err.Error(), "machine") || !strings.Contains(err.Error(), "limit of active agent connections (0).") {
			t.Errorf("a limit of zero: %v", err)
		}
		must(t, db.Model(&model.Limit{}).Where("id = 1").Update("value", 2).Error)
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
		if err := limits.AddOn.Hooks.ObjectCreated(db, addon.Object{Type: addon.ObjectWorkspace, ID: 1, UserID: ada}); err != nil {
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
				return limits.AddOn.Hooks.AgentStarting(tx, addon.AgentSession{ID: 2, UserID: ada})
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

// shared is a kind whose things count for Ada and for Bob, whoever made them,
// as the projects of a team they are both in.
var shared = limit.Kind{Key: "shared", Label: "Shared things", Free: "Drop", Count: func(tx *gorm.DB, _ int64) (n int64, err error) {
	return n, tx.Table("machines").Count(&n).Error
}}

// Those a thing counts for too are held with whoever makes it, each once and
// in the order of the organizations, whoever asks: the other way round, two of them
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
			if len(held) != 2 || !strings.Contains(held[0], fmt.Sprintf("id = %d", ada)) || !strings.Contains(held[1], fmt.Sprintf("id = %d", bob)) {
				t.Errorf("%d, with %v, held %q, want Ada's, then Bob's", who, others, held)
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

// A plan that cannot be read is no refusal: what was made is undone, and the
// person can try again.
func TestAPlanThatIsNotKnown(t *testing.T) {
	t.Cleanup(func() { limit.HavePlans(nil) })
	limit.HavePlans(&limit.Plans{Of: func(*gorm.DB, int64) (limit.Plan, error) { return limit.Plan{}, down }})
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		if err := enrol(db, 1, ada); !errors.Is(err, down) || refused(err) || count(t, db, "machines") != 0 {
			t.Errorf("enrolled: %v", err)
		}
	})
}

// Ada and Cleo are in one organization, which bought extra agents, and Bob in
// another. Each person has the plan's agents and machines for themselves, and
// the extra ones go to whoever takes them first, never more than were bought,
// also when both ask at once.
func TestTheExtraAgentsOfAnOrganization(t *testing.T) {
	const cleo, included, extra = int64(10), 2, 3
	t.Cleanup(func() { limit.HavePlans(nil) })
	limit.HavePlans(&limit.Plans{Of: func(*gorm.DB, int64) (limit.Plan, error) {
		return limit.Plan{ID: 2, Agents: included, Extra: extra}, nil
	}})
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 2)", cleo, time.Now(), ada*10, 70).Error)
		set(t, db, 1, model.SystemDefault, "machines", 1)
		for i, who := range []int64{ada, cleo, bob} {
			if err := enrol(db, int64(i+1), who); err != nil {
				t.Errorf("the machine of %d: %v", who, err)
			}
		}
		if err := enrol(db, 9, cleo); !refused(err) {
			t.Errorf("a second machine of Cleo's: %v", err)
		}

		const asking = 16
		errs := make([]error, asking)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = startAgent(db, int64(100+i), []int64{ada, cleo}[i%2])
			}()
		}
		wg.Wait()
		given := 0
		for _, err := range errs {
			if err == nil {
				given++
			} else if !refused(err) || !strings.Contains(err.Error(), "No additional agent connection is free.") {
				t.Errorf("neither given nor refused for the extra ones: %v", err)
			}
		}
		of := func(who int64) (n int64) {
			must(t, db.Table("sessions").Where("user_id = ?", who).Count(&n).Error)
			return n
		}
		// Both have their own ones, and between them the extra ones.
		if want := int64(2*included + extra); int64(given) != want || of(ada)+of(cleo) != want || of(ada) < included || of(cleo) < included {
			t.Errorf("%d were given a place: Ada has %d and Cleo %d, want %d in all", given, of(ada), of(cleo), want)
		}
		// Bob's organization has extra ones of its own.
		for i := range included + extra {
			if err := startAgent(db, int64(200+i), bob); err != nil {
				t.Errorf("Bob's agent %d: %v", i+1, err)
			}
		}
		if err := startAgent(db, 300, bob); !refused(err) {
			t.Errorf("Bob's one too many: %v", err)
		}
		// One that ends leaves its place to whoever asks next, if it was an
		// extra one: who is below their own has their place in any case.
		busier, other := ada, cleo
		if of(cleo) > of(ada) {
			busier, other = cleo, ada
		}
		must(t, db.Exec("DELETE FROM sessions WHERE id = (SELECT MIN(id) FROM sessions WHERE user_id = ?)", busier).Error)
		if err := startAgent(db, 400, other); err != nil {
			t.Errorf("the freed extra agent: %v", err)
		}
		// The one that had more is above their own still.
		if err := startAgent(db, 401, busier); !refused(err) {
			t.Errorf("one more than were bought: %v", err)
		}
	})
}
