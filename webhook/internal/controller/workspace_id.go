// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"regexp"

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
// after the account's own resets: another's new id is a secret. Only a field
// named as an id changes, never a text, though it is a former id and no more:
// a quote within a text is escaped, so none reads as a field.
func withIDsNow(payload []byte, userID int64, resets []addon.WorkspaceIDReset) []byte {
	for _, r := range resets {
		if r.UserID == userID {
			field := regexp.MustCompile(`("(?:id|\w*Id)":")` + idString(r.OldID) + `"`)
			payload = field.ReplaceAll(payload, []byte(`${1}`+idString(r.NewID)+`"`))
		}
	}
	return payload
}
