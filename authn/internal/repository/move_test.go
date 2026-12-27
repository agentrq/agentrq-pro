// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// On Postgres each statement sees what was committed before it, whatever the
// database is set to.
func TestEachStatement(t *testing.T) {
	if o := eachStatement(&gorm.DB{Config: &gorm.Config{Dialector: postgres.Dialector{}}}); len(o) != 1 || o[0].Isolation.String() != "Read Committed" {
		t.Errorf("on Postgres: %v", o)
	}
	if o := eachStatement(&gorm.DB{Config: &gorm.Config{Dialector: sqlite.Dialector{}}}); o != nil {
		t.Errorf("on SQLite: %v", o)
	}
}
