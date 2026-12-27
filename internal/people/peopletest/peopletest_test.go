// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package peopletest

import (
	"context"
	"reflect"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq/backend/addon"
)

// The users table is made once, and only where the server made none; a person
// added is in it with an address of their own.
func TestUsersTable(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Add(db, 7, "Ada"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var email string
	if err := db.Table(addon.AccountsTable).Where("id = 7").Pluck("email", &email).Error; err != nil || email != "ada@example.com" {
		t.Errorf("account 7 is %q, %v", email, err)
	}
	if err := Add(db, 7, "Ada"); err == nil {
		t.Error("an account was added twice")
	}
}

func TestUsers(t *testing.T) {
	ann := addon.User{ID: 1, Name: "Ann"}
	got, err := Users(ann, addon.User{ID: 2})(context.Background(), []int64{1, 3})
	if err != nil || !reflect.DeepEqual(got, map[int64]addon.User{1: ann}) {
		t.Errorf("read %v, %v", got, err)
	}
}
