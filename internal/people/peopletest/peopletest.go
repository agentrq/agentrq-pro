// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package peopletest stands in for the server's accounts in tests.
package peopletest

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

// Users reads the accounts given as addon.Host's Users does: one not among
// them is left out.
func Users(accounts ...addon.User) people.Users {
	return func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
		out := map[int64]addon.User{}
		for _, id := range ids {
			for _, a := range accounts {
				if a.ID == id {
					out[id] = a
				}
			}
		}
		return out, nil
	}
}

// user is a row of the users table an earlier release kept a server's
// accounts in, as it made the table.
type user struct {
	ID        int64 `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time
	UpdatedAt time.Time
	Email     string         `gorm:"type:varchar(255);uniqueIndex"`
	Name      string         `gorm:"type:varchar(255)"`
	Picture   string         `gorm:"type:text"`
	DeletedAt gorm.DeletedAt `gorm:"index:idx_users_deleted_at"`
	ClearedAt *time.Time
}

func (user) TableName() string { return addon.AccountsTable }

// Migrate creates the server's own tables as addontest.Migrate does, and that
// users table where the server makes none: what an add-on reads and moves on
// an upgraded server.
func Migrate(db *gorm.DB) error {
	return errors.Join(addontest.Migrate(db), makeUsers(db))
}

// Add puts an account in that table as an earlier release did, its address
// name@example.com, making the table first where there is none. A server
// without an accounts add-on keeps only root's, so this is how a test gives
// one the people of an earlier release.
func Add(db *gorm.DB, id int64, name string) error {
	err, now := makeUsers(db), time.Now()
	return errors.Join(err, db.Create(&user{ID: id, CreatedAt: now, UpdatedAt: now, Name: name, Email: strings.ToLower(name) + "@example.com"}).Error)
}

func makeUsers(db *gorm.DB) error {
	if db.Migrator().HasTable(addon.AccountsTable) {
		return nil
	}
	return db.Migrator().CreateTable(&user{})
}
