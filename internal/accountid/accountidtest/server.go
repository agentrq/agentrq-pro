// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountidtest

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// postgresEnv is the Postgres the tests may make databases on.
const postgresEnv = "AGENTRQ_TEST_POSTGRES_DSN"

// openPostgres opens a Postgres; the tests replace it, as not every one of
// their runs has one.
var openPostgres = postgres.Open

// OnEachDatabase runs run on SQLite and on Postgres, when AGENTRQ_TEST_POSTGRES_DSN
// names one, each with the config blocks (servertest.Options.Config) of a new
// database and storage folder. Servers started on them one after the other,
// each in a t.Run of its own, are one server started again.
func OnEachDatabase(t *testing.T, run func(t *testing.T, config map[string]string)) {
	t.Run("sqlite", func(t *testing.T) {
		dir := t.TempDir()
		run(t, map[string]string{
			"storage": fmt.Sprintf("dir: %q", dir),
			"sqlite":  fmt.Sprintf("dsn: %q", "file:"+filepath.Join(dir, "agentrq.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"),
		})
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv(postgresEnv)
		if dsn == "" {
			t.Skip(postgresEnv + " is not set")
		}
		run(t, map[string]string{
			"storage":  fmt.Sprintf("dir: %q", t.TempDir()),
			"postgres": fmt.Sprintf("enabled: true\ndsn: %q", newPostgres(t, dsn)),
		})
	})
}

// newPostgres makes a database on the Postgres dsn names, dropped after the
// test, and answers its DSN.
func newPostgres(t testing.TB, dsn string) string {
	t.Helper()
	admin, err := gorm.Open(openPostgres(dsn), &gorm.Config{Logger: logger.Discard})
	must(t, err)
	name := fmt.Sprintf("accountid_%d", time.Now().UnixNano())
	must(t, admin.Exec("CREATE DATABASE "+name).Error)
	t.Cleanup(func() {
		sqlDB, err := admin.DB()
		must(t, errors.Join(err, admin.Exec("DROP DATABASE "+name+" WITH (FORCE)").Error, sqlDB.Close()))
	})
	return dsn + " dbname=" + name
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// ResetAccount moves the account oldID to newID as the server does at a
// start: its own tables, its log of the reset and the add-ons' hooks, in one
// transaction. A server with an add-on not linked runs none of its hooks.
func ResetAccount(db *gorm.DB, oldID, newID int64, hooks ...addon.Hooks) error {
	return db.Transaction(func(tx *gorm.DB) error {
		tables, err := tx.Migrator().GetTables()
		errs := []error{err}
		move := func(table, column string) {
			errs = append(errs, tx.Table(table).Where(clause.Eq{Column: clause.Column{Name: column}, Value: oldID}).UpdateColumn(column, newID).Error)
		}
		move("users", "id")
		for _, table := range tables {
			if strings.HasPrefix(table, "addon_") {
				continue
			}
			columns, err := tx.Migrator().ColumnTypes(table)
			errs = append(errs, err)
			for _, c := range columns {
				if c.Name() == "user_id" {
					move(table, "user_id")
				}
			}
		}
		errs = append(errs, tx.Table("account_id_resets").Create(map[string]any{"old_id": oldID, "new_id": newID, "reset_at": time.Now()}).Error)
		for _, h := range hooks {
			errs = append(errs, h.AccountIDReset(tx, oldID, newID))
		}
		return errors.Join(errs...)
	})
}

// Reset is an account's reset while a server has an add-on, or has it not.
type Reset struct {
	// AddOn is the add-on tested, and Needs those it cannot be on without,
	// all on in the server After sees.
	AddOn addon.AddOn
	Needs []addon.AddOn
	// OldID becomes NewID.
	OldID, NewID int64
	// Before makes the account's things under OldID, on a server whose
	// storage folder is dir; the add-on is on in it or not.
	Before func(t *testing.T, s *servertest.Server, dir string)
	// After sees them under NewID, on the server's next start.
	After func(t *testing.T, s *servertest.Server)
}

// OnEveryServer runs the reset on each database, on a server with the add-on
// on, off, without a license and not linked at all, and then After on its
// next start, with the add-on on.
func (r Reset) OnEveryServer(t *testing.T) {
	unlicensed := r.AddOn
	unlicensed.Build = func(addon.Host) (addon.Parts, error) { return addon.Parts{}, addon.ErrNotLicensed }
	all := func(a addon.AddOn) []addon.AddOn { return append(slices.Clone(r.Needs), a) }
	for _, c := range []struct {
		name    string
		addOns  []addon.AddOn
		enabled bool
	}{{"on", all(r.AddOn), true}, {"off", all(r.AddOn), false}, {"without a license", all(unlicensed), true}, {"not linked", nil, false}} {
		t.Run(c.name, func(t *testing.T) {
			OnEachDatabase(t, func(t *testing.T, config map[string]string) {
				during := maps.Clone(config)
				for _, a := range all(r.AddOn) {
					during[a.Block] = fmt.Sprintf("enabled: %v", c.enabled)
					config[a.Block] = "enabled: true"
				}
				t.Run("the reset", func(t *testing.T) {
					s := servertest.Start(t, servertest.Options{AddOns: c.addOns, Config: during})
					var hooks []addon.Hooks
					for _, a := range all(r.AddOn) {
						// A server it was linked into before left its tables.
						must(t, s.DB().AutoMigrate(a.Models...))
					}
					for _, a := range c.addOns {
						hooks = append(hooks, a.Hooks)
					}
					var dir struct{ Dir string }
					must(t, yaml.Unmarshal([]byte(config["storage"]), &dir))
					r.Before(t, s, dir.Dir)
					must(t, ResetAccount(s.DB(), r.OldID, r.NewID, hooks...))
					// The server keeps its first config; without these blocks,
					// the next start takes those that turn the add-ons on.
					for _, a := range all(r.AddOn) {
						must(t, s.DB().Exec("DELETE FROM _app_configurations WHERE config_key = ?", a.Block).Error)
					}
				})
				t.Run("the next start", func(t *testing.T) {
					r.After(t, servertest.Start(t, servertest.Options{AddOns: all(r.AddOn), Config: config}))
				})
			})
		})
	}
}

// Rows are every row of the models' tables as the database holds them, each
// as its columns by name, by table, in no order.
func Rows(db *gorm.DB, models []any) (map[string][]map[string]any, error) {
	out := map[string][]map[string]any{}
	var errs []error
	for _, m := range models {
		stmt := &gorm.Statement{DB: db}
		errs = append(errs, stmt.Parse(m))
		rows := []map[string]any{}
		errs = append(errs, db.Table(stmt.Table).Find(&rows).Error)
		out[stmt.Table] = rows
	}
	return out, errors.Join(errs...)
}

// Diff are the rows only one of before and after holds, a line each: none
// when both hold the same rows, byte for byte.
func Diff(before, after map[string][]map[string]any) []string {
	var out []string
	for _, side := range []struct {
		sign       string
		rows, than map[string][]map[string]any
	}{{"-", before, after}, {"+", after, before}} {
		for table, rows := range side.rows {
			var others []string
			for _, r := range side.than[table] {
				others = append(others, fmt.Sprintf("%#v", r))
			}
			for _, r := range rows {
				if line := fmt.Sprintf("%#v", r); !slices.Contains(others, line) {
					out = append(out, side.sign+" "+table+" "+line)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}
