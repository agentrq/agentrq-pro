// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/agentrq/agentrq/backend/addon"
)

// resets are the workspace id resets a message or an event may be older than:
// neither waits for as long as a delivery is kept.
func (c *controller) resets(ctx context.Context) ([]addon.WorkspaceIDReset, error) {
	return c.host.WorkspaceIDResets(ctx, c.now().Add(-deliveryRetention))
}

// nextIDs is the id that replaced each one. An id is reset once, and never
// given again.
func nextIDs(resets []addon.WorkspaceIDReset) map[int64]int64 {
	next := make(map[int64]int64, len(resets))
	for _, r := range resets {
		next[r.OldID] = r.NewID
	}
	return next
}

// latest follows a workspace's id to the one it has now. It goes by the ids
// alone: the log is in the order of the instances' clocks, and two that
// differ list a workspace's resets the wrong way round.
func latest(next map[int64]int64, workspaceID int64) int64 {
	for range next {
		to, ok := next[workspaceID]
		if !ok {
			break
		}
		workspaceID = to
	}
	return workspaceID
}

// followResets moves the webhooks still under a workspace's former id: it was
// reset where no hook ran, by a server without the add-on built in, an older
// version included. It reads every reset: the add-on may have been away for
// any time.
func (c *controller) followResets(ctx context.Context) error {
	resets, err := c.host.WorkspaceIDResets(ctx, time.Time{})
	if err != nil || len(resets) == 0 {
		return err
	}
	ids, err := c.repo.WebhookWorkspaces(ctx)
	if err != nil {
		return err
	}
	next := nextIDs(resets)
	for _, id := range ids {
		if now := latest(next, id); now != id {
			if err := c.repo.MoveWorkspaceWebhooks(ctx, id, now); err != nil {
				return err
			}
			c.cache.forget(now)
		}
	}
	return nil
}

// moveStragglers moves to workspaceID the webhooks still under an id it had,
// and reports whether it had one. There are none, unless it was reset where no
// hook ran. It walks back from the id it has, so it reads no other
// workspace's resets.
func (c *controller) moveStragglers(ctx context.Context, workspaceID int64, resets []addon.WorkspaceIDReset) (bool, error) {
	former := make(map[int64]int64, len(resets))
	for _, r := range resets {
		former[r.NewID] = r.OldID
	}
	had := false
	for id, ok := former[workspaceID]; ok; id, ok = former[id] {
		had = true
		if err := c.repo.MoveWorkspaceWebhooks(ctx, id, workspaceID); err != nil {
			return false, err
		}
	}
	return had, nil
}

// withIDsNow is a message of userID's with each workspace id in it as it is
// after the account's own resets: another's new id is a secret. Only the id
// fields of the event and of its resource change, never a text nor what an
// agent or a person stored within the resource, such as a card.
func withIDsNow(payload []byte, userID int64, resets []addon.WorkspaceIDReset) []byte {
	next := nextIDs(slices.DeleteFunc(slices.Clone(resets), func(r addon.WorkspaceIDReset) bool { return r.UserID != userID }))
	if len(next) == 0 {
		return payload
	}
	// A former id and the one now, both as a message writes them.
	moved := make(map[string]json.RawMessage, len(next))
	for id := range next {
		moved[`"`+idString(id)+`"`] = json.RawMessage(`"` + idString(latest(next, id)) + `"`)
	}
	changed := false
	var fields func(raw json.RawMessage, deeper int) json.RawMessage
	fields = func(raw json.RawMessage, deeper int) json.RawMessage {
		var m map[string]json.RawMessage
		if json.Unmarshal(raw, &m) != nil || m == nil {
			return raw // not an object
		}
		for k, v := range m {
			if k == "id" || strings.HasSuffix(k, "Id") {
				if now, ok := moved[string(v)]; ok {
					m[k], changed = now, true
				}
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
