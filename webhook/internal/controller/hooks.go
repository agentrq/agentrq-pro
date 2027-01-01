// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import "context"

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
