// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammodel

import "time"

// DeletedAccount is an account that was deleted, and when. Accounts are the
// server's, and it says so once, as one is deleted: what is left of the
// account goes later, in changes that do not tell it from an account that
// stays, and that run while Teams is off too. The id names nobody any more.
type DeletedAccount struct {
	UserID    int64 `gorm:"primaryKey;autoIncrement:false"`
	DeletedAt time.Time
}

func (DeletedAccount) TableName() string { return "addon_teams_deleted_accounts" }
