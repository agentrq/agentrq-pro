// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package coredb

import (
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

var t0 = time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := columnstest.Open(sqlite.Open("file:"+t.TempDir()+"/c.db"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := addontest.Migrate(db); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s, err := db.DB(); err == nil {
			_ = s.Close()
		}
	})
	return db
}

func TestTeamVersionConflict(t *testing.T) {
	if got := (&TeamVersionConflict{Current: 3}).Error(); got != "the team changed: it is at version 3" {
		t.Errorf("team: %q", got)
	}
	if got := (&TeamVersionConflict{Current: 2, Of: "issue"}).Error(); got != "the issue changed: it is at version 2" {
		t.Errorf("issue: %q", got)
	}
}

func TestEscapeLike(t *testing.T) {
	if got := EscapeLike(`a%b_c\d`); got != `a\%b\_c\\d` {
		t.Errorf("EscapeLike = %q", got)
	}
}

func TestFirst(t *testing.T) {
	db := openDB(t)
	if err := db.Create(&coremodel.Workspace{ID: 10, Name: "Ada", CreatedAt: t0, UpdatedAt: t0}).Error; err != nil {
		t.Fatal(err)
	}
	if u, err := First[coremodel.Workspace](db.Where("id = ?", 10)); err != nil || u.Name != "Ada" {
		t.Errorf("First = %+v, %v", u, err)
	}
	if _, err := First[coremodel.Workspace](db.Where("id = ?", 11)); !errors.Is(err, ErrNotFound) {
		t.Errorf("First of no row: %v", err)
	}

	// A failing statement is First's error.
	bad := db.Session(&gorm.Session{NewDB: true})
	_ = bad.Callback().Query().Before("gorm:query").Register("fail", func(tx *gorm.DB) { _ = tx.AddError(errors.New("down")) })
	if _, err := First[coremodel.Workspace](bad.Where("id = ?", 10)); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("First on a failing database: %v", err)
	}
}
