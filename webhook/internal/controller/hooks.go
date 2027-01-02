// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/internal/accountmove"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// The server calls these in a transaction of its own, which r is in. They run
// whether the add-on is on or off, so they need no controller.

// AccountCleared deletes the webhooks of an account deleted or emptied:
// their endpoints, secrets and logs are the person's.
func AccountCleared(ctx context.Context, r Repository, userID int64) error {
	return r.DeleteAccountWebhooks(ctx, userID)
}

// AccountIDReset moves an account's webhooks, and what waits to be sent for
// it, to its new id.
func AccountIDReset(ctx context.Context, r Repository, oldID, newID int64) error {
	return r.SaveAccountID(ctx, oldID, newID)
}

// WorkspaceIDReset moves a workspace's webhooks to its new id, where nobody
// has made one yet.
func WorkspaceIDReset(ctx context.Context, r Repository, oldID, newID int64) error {
	return r.MoveWorkspaceWebhooks(ctx, oldID, newID)
}

// WorkspaceMoved gives a workspace's webhooks to the account it was moved to:
// with the one it left named, they would go when that one is deleted.
func WorkspaceMoved(ctx context.Context, r Repository, workspaceID, to int64) error {
	return r.SaveWorkspaceOwner(ctx, workspaceID, to)
}

// AccountMoved gives the webhooks of an account that was moved to another
// whole, and what waits to be sent for it, to that one.
func AccountMoved(ctx context.Context, r Repository, from, to int64) error {
	return r.SaveAccountID(ctx, from, to)
}

// WorkspaceMerged gives the webhooks of the workspace otherID to workspaceID,
// which takes it in and keeps its own. Together they may be more than
// MaxPerWorkspace: none is deleted for that, and no other can be added. One
// whose every event its own send to the same address already comes off, or the
// endpoint would get each twice. One that sends more stays on: none is lost.
func WorkspaceMerged(ctx context.Context, r Repository, workspaceID, otherID int64, now time.Time) error {
	own, err := r.ListWebhooks(ctx, workspaceID)
	if err != nil {
		return err
	}
	came, err := r.ListWebhooks(ctx, otherID)
	if err != nil {
		return err
	}
	if err := r.MoveWorkspaceWebhooks(ctx, otherID, workspaceID); err != nil {
		return err
	}
	off, reason := false, DisabledReplaced
	for _, w := range came {
		if !w.Enabled || !slices.ContainsFunc(own, func(o model.Webhook) bool { return o.Enabled && o.URL == w.URL && sendsAll(o, w) }) {
			continue
		}
		// One turned off meanwhile is off.
		if err := r.UpdateWebhook(ctx, w.ID, workspaceID, model.WebhookChange{Enabled: &off, DisabledReason: &reason, UpdatedAt: now}); err != nil && !errors.Is(err, repository.ErrConflict) {
			return err
		}
	}
	return nil
}

// sendsAll is whether o sends every event that w does.
func sendsAll(o, w model.Webhook) bool {
	x, y := newSubscription(mapper.FromWebhookModelToEntity(o).Events), newSubscription(mapper.FromWebhookModelToEntity(w).Events)
	return !slices.ContainsFunc(catalog, func(e entity.WebhookEventType) bool {
		_, ok := sent(e.Type)
		return ok && y.wants(e.Type) && !x.wants(e.Type)
	})
}

// Merging says of two workspaces that become one that the webhooks of each are
// sent the events of both from then on.
func Merging(ctx context.Context, r Repository, merges []addon.WorkspaceMerge) ([]accountmove.Word, error) {
	var out []accountmove.Word
	for _, m := range merges {
		one, err := r.CountWebhooks(ctx, m.WorkspaceID)
		if err != nil {
			return nil, err
		}
		other, err := r.CountWebhooks(ctx, m.OtherID)
		if err != nil {
			return nil, err
		}
		if one+other > 0 {
			out = append(out, accountmove.Word{WorkspaceID: m.WorkspaceID, Says: "Its webhooks then send the events of both to their addresses."})
		}
	}
	return out, nil
}
