// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/agentrq/agentrq/backend/addon"
)

// resets are the workspace id resets a message or an event may be older than,
// oldest first: neither waits for as long as a delivery is kept.
func (c *controller) resets(ctx context.Context) ([]addon.WorkspaceIDReset, error) {
	return c.host.WorkspaceIDResets(ctx, c.now().Add(-deliveryRetention))
}

// idNow is the id that a workspace has after the resets.
func idNow(workspaceID int64, resets []addon.WorkspaceIDReset) int64 {
	for _, r := range resets {
		if r.OldID == workspaceID {
			workspaceID = r.NewID
		}
	}
	return workspaceID
}

// withIDsNow is a message of userID's with each workspace id in it as it is
// after the account's own resets: another's new id is a secret. Only the id
// fields of the event and of its resource change, never a text nor what an
// agent or a person stored within the resource, such as a card.
func withIDsNow(payload []byte, userID int64, resets []addon.WorkspaceIDReset) []byte {
	changed := false
	var fields func(raw json.RawMessage, deeper int) json.RawMessage
	fields = func(raw json.RawMessage, deeper int) json.RawMessage {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return raw // not an object
		}
		for k, v := range m {
			if k == "id" || strings.HasSuffix(k, "Id") {
				for _, r := range resets {
					if r.UserID == userID && string(v) == `"`+idString(r.OldID)+`"` {
						v, changed = json.RawMessage(`"`+idString(r.NewID)+`"`), true
					}
				}
				m[k] = v
			} else if deeper > 0 {
				m[k] = fields(v, deeper-1)
			}
		}
		b, _ := json.Marshal(m) // every value was decoded from JSON
		return b
	}
	// The envelope, its data and the resource there.
	if now := fields(payload, 2); changed {
		return now
	}
	return payload
}
