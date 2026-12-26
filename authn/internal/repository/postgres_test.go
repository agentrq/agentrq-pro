// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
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
	"github.com/agentrq/agentrq/backend/addon"
)

// saysPostgres is SQLite under Postgres' name: it is asked what Postgres is,
// and refuses it. The move on a real Postgres is tested where one is there,
// which is not where coverage is measured.
type saysPostgres struct{ gorm.Dialector }

func (saysPostgres) Name() string { return "postgres" }

// What only Postgres is asked names the tables it is about, and its refusal
// ends the move.
func TestWhatPostgresRefusesStopsTheMove(t *testing.T) {
	db, err := gorm.Open(saysPostgres{sqlite.Open(filepath.Join(t.TempDir(), "x.db"))}, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if conn, err := db.DB(); err == nil {
			_ = conn.Close()
		}
	})
	var asked string
	var vars []any
	record := func(tx *gorm.DB) { asked, vars = tx.Statement.SQL.String(), tx.Statement.Vars }
	if err := errors.Join(db.Callback().Raw().After("*").Register("asked", record), db.Callback().Row().After("*").Register("asked", record),
		db.Callback().Query().After("*").Register("asked", record)); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		do   func() error
		want string
		vars []any
	}{
		"holding both tables": {func() error { _, err := count(db, true); return err },
			"LOCK TABLE " + model.AccountsTable + ", " + addon.AccountsTable + " IN ACCESS EXCLUSIVE MODE", nil},
		"holding the add-on's alone": {func() error { _, err := count(db, false); return err },
			"LOCK TABLE " + model.AccountsTable + " IN ACCESS EXCLUSIVE MODE", nil},
		"what uses the table": {func() error { return drop(db, addon.AccountsTable) }, "FROM pg_trigger", []any{addon.AccountsTable}},
		"whether it is there": {func() error { _, err := hasTable(db, addon.AccountsTable); return err },
			"FROM information_schema.tables", []any{"BASE TABLE", addon.AccountsTable}},
	} {
		asked, vars = "", nil
		if err := c.do(); err == nil {
			t.Errorf("%s: no error", name)
		}
		if !strings.Contains(asked, c.want) {
			t.Errorf("%s: asked %q, want %q", name, asked, c.want)
		}
		for _, v := range c.vars {
			if !slices.Contains(vars, v) {
				t.Errorf("%s: asked with %v, want %v", name, vars, c.vars)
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
