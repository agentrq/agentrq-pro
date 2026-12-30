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

	"github.com/agentrq/agentrq-pro/internal/workspaceid"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// resets are the workspace id resets a message or an event may be older than:
// neither waits for as long as a delivery is kept.
func (c *controller) resets(ctx context.Context) ([]addon.WorkspaceIDReset, error) {
	return c.host.WorkspaceIDResets(ctx, c.now().Add(-deliveryRetention))
}

// DisabledReplaced is the DisabledReason of a webhook that was still under a
// former id of its workspace when its owner made a newer one for the address.
const DisabledReplaced = "replaced"

// moveWebhooks moves a workspace's webhooks from an id it had to the one it
// has now. Its owner, who could not see them since, may have made one again:
// the older of two that share an address and an event comes off as it moves,
// so the endpoint gets each event once. What is at the new id is read in the
// move's own transaction, after it, so one made meanwhile is seen.
func (c *controller) moveWebhooks(ctx context.Context, oldID, newID int64) error {
	moving, err := c.repo.ListWebhooks(ctx, oldID)
	if err != nil || len(moving) == 0 {
		return err
	}
	err = c.repo.Transaction(ctx, func(r Repository) error {
		if err := r.MoveWorkspaceWebhooks(ctx, oldID, newID); err != nil {
			return err
		}
		all, err := r.ListWebhooks(ctx, newID)
		if err != nil {
			return err
		}
		off, reason := false, DisabledReplaced
		for _, w := range all {
			moved := slices.ContainsFunc(moving, func(m model.Webhook) bool { return m.ID == w.ID })
			if !moved || !w.Enabled || !slices.ContainsFunc(all, func(n model.Webhook) bool { return replaces(n, w) }) {
				continue
			}
			if err := r.UpdateWebhook(ctx, w.ID, newID, model.WebhookChange{Enabled: &off, DisabledReason: &reason, UpdatedAt: c.now()}); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		c.cache.forget(newID)
	}
	return err
}

// replaces is whether n was made after w, for its address and an event the
// server sends both. One turned off since still does, as its owner's last
// word; one an import brought in, never on here yet, does not.
func replaces(n, w model.Webhook) bool {
	if n.ID <= w.ID || n.URL != w.URL || n.DisabledReason == DisabledImported {
		return false
	}
	x, y := newSubscription(mapper.FromWebhookModelToEntity(n).Events), newSubscription(mapper.FromWebhookModelToEntity(w).Events)
	return slices.ContainsFunc(catalog, func(e entity.WebhookEventType) bool {
		_, ok := sent(e.Type)
		return ok && x.wants(e.Type) && y.wants(e.Type)
	})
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
	for _, m := range workspaceid.Moves(ids, resets) {
		if err := c.moveWebhooks(ctx, m.Old, m.New); err != nil {
			return err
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
		if err := c.moveWebhooks(ctx, id, workspaceID); err != nil {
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
	next := workspaceid.Next(slices.DeleteFunc(slices.Clone(resets), func(r addon.WorkspaceIDReset) bool { return r.UserID != userID }))
	if len(next) == 0 {
		return payload
	}
	// A former id and the one now, both as a message writes them.
	moved := make(map[string]json.RawMessage, len(next))
	for id := range next {
		moved[`"`+idString(id)+`"`] = json.RawMessage(`"` + idString(workspaceid.Latest(next, id)) + `"`)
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
