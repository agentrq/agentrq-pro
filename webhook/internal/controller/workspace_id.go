// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"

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

// withIDsNow is a message with each workspace id in it as it is after the
// resets. An id is a whole string in its JSON: one that a person quoted in a
// text has its quotes escaped, and stays.
func withIDsNow(payload []byte, resets []addon.WorkspaceIDReset) []byte {
	quoted := func(id int64) []byte { return []byte(`"` + idString(id) + `"`) }
	for _, r := range resets {
		payload = bytes.ReplaceAll(payload, quoted(r.OldID), quoted(r.NewID))
	}
	return payload
}
