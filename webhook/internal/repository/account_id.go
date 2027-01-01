// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// waitingBatch is how many waiting deliveries are read at a time: a message
// may be 1 MiB.
const waitingBatch = 50

// MoveAccountID moves the webhooks of the account oldID to newID, in tx, and
// the account in the messages still waiting to be sent. The queue's files
// and those held name a delivery and its webhook, never an account. Moving
// again changes nothing.
func MoveAccountID(tx *gorm.DB, oldID, newID int64) error {
	return accountid.Move(tx, oldID, newID, accountid.Columns(model.Models()...), moveWaiting)
}

// SaveAccountID is MoveAccountID in the repository's own connection.
func (r *repository) SaveAccountID(ctx context.Context, oldID, newID int64) error {
	return MoveAccountID(r.conn(ctx), oldID, newID)
}

func (r *repository) SaveWorkspaceOwner(ctx context.Context, workspaceID, userID int64) error {
	return r.conn(ctx).Model(&model.Webhook{}).Where("workspace_id = ?", workspaceID).UpdateColumn("user_id", userID).Error
}

// moveWaiting moves the account in the deliveries' messages: one whose last
// attempt was made has none.
func moveWaiting(tx *gorm.DB, oldID, newID int64) error {
	for after := int64(0); ; {
		var waiting []model.WebhookDelivery
		if err := tx.Select("id", "payload").Where("id > ? AND payload IS NOT NULL", after).Order("id").Limit(waitingBatch).Find(&waiting).Error; err != nil {
			return err
		}
		for _, d := range waiting {
			after = d.ID
			moved, ok := movePayload(d.Payload, oldID, newID)
			if !ok {
				continue
			}
			// Another instance may have sent it since, which deletes it.
			if err := tx.Model(&model.WebhookDelivery{}).Where("id = ? AND payload IS NOT NULL", d.ID).UpdateColumn("payload", moved).Error; err != nil {
				return err
			}
		}
		if len(waiting) < waitingBatch {
			return nil
		}
	}
}

// movePayload is a message with newID in place of oldID, and false for one
// that does not name it. Of what the host's Snapshot sends, only a task's
// message names an account, its writer. The rest of the message stays byte
// for byte: the writer comes before anything a person wrote.
func movePayload(payload []byte, oldID, newID int64) ([]byte, bool) {
	var m struct {
		Data struct {
			Message struct {
				UserID string `json:"userId"`
			} `json:"message"`
		} `json:"data"`
	}
	was := monoflake.ID(oldID).String()
	if json.Unmarshal(payload, &m) != nil || m.Data.Message.UserID != was {
		return nil, false
	}
	field := func(id string) []byte { return []byte(`"userId":"` + id + `"`) }
	return bytes.Replace(payload, field(was), field(monoflake.ID(newID).String()), 1), true
}
