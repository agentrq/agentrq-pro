// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamtest

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// The server's tables are made, and every one of Teams'.
func TestMigrate(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, table := range append(teammodel.Models(), "tasks", "workspaces") {
		if !db.Migrator().HasTable(table) {
			t.Errorf("no table for %T %v", table, table)
		}
	}
}
