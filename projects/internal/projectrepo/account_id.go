// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// MoveAccountID moves every project and issue row that names the account
// oldID to newID, in tx, the assignees in an issue's history among them.
// Moving again changes nothing, and tells nobody: no page shows an id.
func MoveAccountID(tx *gorm.DB, oldID, newID int64) error {
	return accountid.Move(tx, oldID, newID,
		accountid.Columns(projectmodel.Models()...),
		accountid.Values(&projectmodel.IssueActivity{}, []string{"from_value", "to_value"}, "action IN ?", projectmodel.AccountActions))
}
