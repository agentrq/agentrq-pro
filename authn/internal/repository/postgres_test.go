// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq/backend/addon"
)

// saysPostgres is SQLite under Postgres' name, for what the add-on asks only
// there. The move on a real Postgres is tested where one is there, which is
// not where coverage is measured.
type saysPostgres struct{ gorm.Dialector }

func (saysPostgres) Name() string { return "postgres" }

// openSaysPostgres has answer reply to each statement in place of the
// database, and SQLite refuse the queries.
func openSaysPostgres(t *testing.T, answer func(asked string, vars []any) error) *gorm.DB {
	t.Helper()
	db, err := columnstest.Open(saysPostgres{sqlite.Open(filepath.Join(t.TempDir(), "x.db"))}, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	reply := func(tx *gorm.DB) { _ = tx.AddError(answer(tx.Statement.SQL.String(), tx.Statement.Vars)) }
	if err := errors.Join(db.Callback().Raw().Replace("gorm:raw", reply), db.Callback().Row().After("gorm:row").Register("asked", reply),
		db.Callback().Query().After("gorm:query").Register("asked", reply)); err != nil {
		t.Fatal(err)
	}
	return db
}

// Both tables are held, for a minute's wait at most. A table another session
// keeps is ErrHeld, and any other refusal itself.
func TestHoldingTheTablesOnPostgres(t *testing.T) {
	held, down := &pgconn.PgError{Code: "55P03"}, errors.New("connection lost")
	for name, c := range map[string]struct {
		there         bool
		wait, lock    error
		want          error
		asked, tables string
	}{
		"kept by another":          {true, nil, held, ErrHeld, "LOCK TABLE", model.AccountsTable + ", " + addon.AccountsTable + " IN"},
		"the add-on's alone, kept": {false, nil, held, ErrHeld, "LOCK TABLE", model.AccountsTable + " IN"},
		"another refusal":          {true, nil, down, down, "LOCK TABLE", addon.AccountsTable},
		"the wait can't be set":    {true, down, nil, down, "lock_timeout", ""},
		"held":                     {true, nil, nil, nil, "LOCK TABLE", model.AccountsTable + ", " + addon.AccountsTable + " IN"},
	} {
		var last string
		var wait []any
		db := openSaysPostgres(t, func(asked string, vars []any) error {
			last = asked
			if strings.Contains(asked, "lock_timeout") {
				wait = vars
				return c.wait
			}
			return c.lock
		})
		err := NewTables(db, nil).HoldTables(context.Background(), c.there)
		if !errors.Is(err, c.want) || c.want == down && errors.Is(err, ErrHeld) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if !strings.Contains(last, c.asked) || !strings.Contains(last, c.tables) {
			t.Errorf("%s: asked %q", name, last)
		}
		if len(wait) != 1 || wait[0] != "60000" {
			t.Errorf("%s: waits %v ms", name, wait)
		}
	}
}

// What uses a table, and whether it is there, is asked of Postgres' own
// catalog, and its refusal ends the move.
func TestAskingPostgresCatalog(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(db *gorm.DB) error
		want string
		vars []any
	}{
		"what uses the table": {func(db *gorm.DB) error {
			_, err := NewTables(db, nil).ListUses(context.Background(), addon.AccountsTable)
			return err
		}, "FROM pg_trigger", []any{addon.AccountsTable}},
		"whether it is there": {func(db *gorm.DB) error {
			_, err := NewTables(db, nil).HasTable(context.Background(), addon.AccountsTable)
			return err
		},
			"FROM information_schema.tables", []any{"BASE TABLE", addon.AccountsTable}},
	} {
		var asked string
		var with []any
		db := openSaysPostgres(t, func(a string, v []any) error { asked, with = a, v; return nil })
		if err := c.do(db); err == nil {
			t.Errorf("%s: no error", name)
		}
		if !strings.Contains(asked, c.want) {
			t.Errorf("%s: asked %q, want %q", name, asked, c.want)
		}
		for _, v := range c.vars {
			if !slices.Contains(with, v) {
				t.Errorf("%s: asked with %v, want %v", name, with, c.vars)
			}
		}
	}
}

// A refusal to drop the table says what to do about it.
func TestWhyKept(t *testing.T) {
	notOwner, inUse, other := &pgconn.PgError{Code: "42501"}, &pgconn.PgError{Code: "2BP01", Detail: "view seats depends on table users"}, errors.New("disk full")
	if err := whyKept(notOwner, "users"); !errors.Is(err, ErrNotOwner) || !errors.Is(err, notOwner) {
		t.Errorf("another's table: %v", err)
	}
	if err := whyKept(inUse, "users"); !errors.Is(err, ErrInUse) || !strings.Contains(err.Error(), inUse.Detail) {
		t.Errorf("a table in use: %v", err)
	}
	if err := whyKept(other, "users"); err != other {
		t.Errorf("anything else: %v", err)
	}
}

// Postgres names the views with the rest, and keeps none that is broken: none
// is asked for.
func TestNoViewsAskedOfPostgres(t *testing.T) {
	db := openSaysPostgres(t, func(asked string, _ []any) error {
		t.Errorf("asked %q", asked)
		return nil
	})
	if views, breaks, err := NewTables(db, nil).ListViews(context.Background(), addon.AccountsTable); len(views) != 0 || breaks || err != nil {
		t.Errorf("%v, %v, %v", views, breaks, err)
	}
}

// Nobody holds an organization with a wait that has no end.
func TestHoldingWithoutAnEndIsRefused(t *testing.T) {
	down := errors.New("connection lost")
	var wait []any
	db := openSaysPostgres(t, func(asked string, vars []any) error {
		if strings.Contains(asked, "lock_timeout") {
			wait = vars
			return down
		}
		return nil
	})
	if held, err := HoldOrganization(db, 70); held || !errors.Is(err, down) {
		t.Errorf("held: %v, %v", held, err)
	}
	if !slices.Equal(wait, []any{"5000"}) {
		t.Errorf("a wait of %v", wait)
	}
}
