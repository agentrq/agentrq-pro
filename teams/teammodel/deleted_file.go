// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammodel

import "time"

// DeletedFile is a team skill's file, by its StorageID, whose rows went with
// an account while Teams may be off, when nothing can reach the files' store:
// it is deleted once Teams is on.
type DeletedFile struct {
	StorageID string `gorm:"type:varchar(64);primaryKey"`
	CreatedAt time.Time
}

func (DeletedFile) TableName() string { return "addon_teams_deleted_files" }
