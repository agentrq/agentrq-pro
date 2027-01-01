// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"errors"
	"testing"
)

func TestTheServersHooksMoveAndDeleteTheWebhooks(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	w := f.create(t, "https://x.io", "*")
	if err := WorkspaceIDReset(ctx, f.repo, wsID, otherWS); err != nil {
		t.Fatal(err)
	}
	if err := AccountIDReset(ctx, f.repo, owner, stranger); err != nil {
		t.Fatal(err)
	}
	got, err := f.repo.GetWebhook(ctx, w.ID, otherWS)
	if err != nil || got.UserID != stranger {
		t.Fatalf("moved = account %d, %v", got.UserID, err)
	}
	// Moved back, it is of the account it was moved to, and stays when the one
	// it left is cleared.
	if err := WorkspaceMoved(ctx, f.repo, otherWS, owner); err != nil {
		t.Fatal(err)
	}
	if err := AccountCleared(ctx, f.repo, stranger); err != nil {
		t.Fatal(err)
	}
	if got, err := f.repo.GetWebhook(ctx, w.ID, otherWS); err != nil || got.UserID != owner {
		t.Fatalf("given = account %d, %v", got.UserID, err)
	}
	if err := errors.Join(AccountMoved(ctx, f.repo, owner, stranger), AccountMoved(ctx, f.repo, stranger, owner)); err != nil {
		t.Fatal(err)
	}
	if err := AccountCleared(ctx, f.repo, owner); err != nil {
		t.Fatal(err)
	}
	if n, err := f.repo.CountWebhooks(ctx, otherWS); err != nil || n != 0 {
		t.Errorf("left = %d, %v", n, err)
	}
}
