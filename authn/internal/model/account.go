// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import (
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// AccountsTable is the table the add-on keeps the server's accounts in.
	AccountsTable = "addon_authn_users"
	// AccountColumns are its columns, the server's own table's as well.
	AccountColumns = "id, created_at, updated_at, email, name, picture, deleted_at, cleared_at"
)

// Account is a person's account, moved here from the server's own table with
// its id as it was. Root's is never here. A deleted one keeps its row, with
// nothing of the person in it: DeletedAt is a plain time, so that every query
// says whether it means those too.
type Account struct {
	ID        int64 `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time
	UpdatedAt time.Time
	// Email is unique as it is written: two that differ in case alone are two
	// accounts, as they were in the server's table.
	Email     string     `gorm:"type:varchar(255);uniqueIndex:idx_addon_authn_users_email"`
	Name      string     `gorm:"type:varchar(255)"`
	Picture   string     `gorm:"type:text"`
	DeletedAt *time.Time `gorm:"index:idx_addon_authn_users_deleted_at"`
	ClearedAt *time.Time
}

// TableName is the accounts' table.
func (Account) TableName() string { return AccountsTable }

// ServerAccount is the server's own accounts table as a release that keeps the
// accounts there makes it, its indexes' names included, for the way back.
type ServerAccount struct {
	ID        int64 `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt time.Time
	UpdatedAt time.Time
	Email     string         `gorm:"type:varchar(255);uniqueIndex"`
	Name      string         `gorm:"type:varchar(255)"`
	Picture   string         `gorm:"type:text"`
	DeletedAt gorm.DeletedAt `gorm:"index:idx_users_deleted_at"`
	ClearedAt *time.Time
}

// TableName is the server's accounts' table, addon.AccountsTable.
func (ServerAccount) TableName() string { return addon.AccountsTable }

// Copied is how many accounts one of the two tables has, root's aside, and how
// many of them are deleted.
type Copied struct {
	Accounts, Deleted int64
}

// View is a view in the database, which the database does not name with what
// uses a table: Uses is whether its text names the table asked about.
type View struct {
	Name string
	Uses bool
}
