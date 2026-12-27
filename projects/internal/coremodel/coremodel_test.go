// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package coremodel

import (
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// Each row's every column is in AgentRQ's schema as it migrates it: a core
// rename or drop the rows do not follow fails here.
func TestRowsMatchAgentRQsSchema(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := addontest.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, row := range All() {
		s, err := schema.Parse(row, &sync.Map{}, db.NamingStrategy)
		if err != nil {
			t.Fatal(err)
		}
		if !db.Migrator().HasTable(s.Table) {
			t.Errorf("AgentRQ has no table %s", s.Table)
			continue
		}
		for _, f := range s.Fields {
			if f.DBName != "" && !db.Migrator().HasColumn(s.Table, f.DBName) {
				t.Errorf("AgentRQ's %s has no column %s", s.Table, f.DBName)
			}
		}
	}
}

func TestNames(t *testing.T) {
	if (EventTrigger{}).TableName() != addon.TriggersTable || TriggerKind != "project" {
		t.Error("a name moved")
	}
}
