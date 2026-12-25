// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// MoveAccountID moves every team row that names the account oldID to newID,
// in tx. The team log's details name no account, by id at least, and the
// team skills' files are kept by team workspace: neither moves. Moving
// again changes nothing.
func MoveAccountID(tx *gorm.DB, oldID, newID int64) error {
	return accountid.Move(tx, oldID, newID, accountid.Columns(teammodel.Models()...))
}
