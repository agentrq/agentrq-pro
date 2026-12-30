// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmodel

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
)

// Every table is the add-on's own, addon_projects_<table>, as AgentRQ
// registers it, and migrates.
func TestModels(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	models := Models()
	if len(models) != 13 {
		t.Errorf("%d models", len(models))
	}
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, m := range models {
		name := m.(interface{ TableName() string }).TableName()
		if !strings.HasPrefix(name, "addon_projects_") || seen[name] || !db.Migrator().HasTable(name) {
			t.Errorf("table %q", name)
		}
		seen[name] = true
	}
}
