// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package columns

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
)

func TestOf(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open(":memory:"), &gorm.Config{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	type Base struct{ ID int64 }
	type thing struct {
		Base    `gorm:"embedded"`
		OwnerID int64
		On      bool   `gorm:"column:opted_in"`
		Unkept  string `gorm:"-"`
	}
	if got, want := Of(db, &thing{}, "t"), "t.id, t.owner_id, t.opted_in"; got != want {
		t.Errorf("Of = %q, want %q", got, want)
	}
}
