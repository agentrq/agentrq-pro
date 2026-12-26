// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"bytes"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// waitingBatch is how many waiting deliveries are read at a time: a message
// may be 1 MiB.
const waitingBatch = 50

// MoveWorkspaceID moves the webhooks of userID's workspace oldID to newID, in
// tx, and the id in the messages still waiting to be sent. Left under the old
// id, the webhooks are sent no event, and the sweep deletes them as a deleted
// workspace's.
func MoveWorkspaceID(tx *gorm.DB, userID, oldID, newID int64) error {
	if err := tx.Model(&model.Webhook{}).Where("workspace_id = ?", oldID).UpdateColumn("workspace_id", newID).Error; err != nil {
		return err
	}
	// Any of the account's webhooks: a fork's messages wait at its parent's.
	theirs := tx.Model(&model.Webhook{}).Select("id").Where("user_id = ?", userID)
	for after := int64(0); ; {
		var waiting []model.WebhookDelivery
		if err := tx.Select("id", "payload").Where("id > ? AND payload IS NOT NULL AND webhook_id IN (?)", after, theirs).
			Order("id").Limit(waitingBatch).Find(&waiting).Error; err != nil {
			return err
		}
		for _, d := range waiting {
			after = d.ID
			moved := bytes.ReplaceAll(d.Payload, quotedID(oldID), quotedID(newID))
			if bytes.Equal(moved, d.Payload) {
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

// quotedID is an id as a message's JSON holds it, a whole string. One that a
// person quoted in a text has its quotes escaped, so it does not match.
func quotedID(id int64) []byte { return []byte(`"` + monoflake.ID(id).String() + `"`) }
