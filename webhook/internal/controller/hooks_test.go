// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/agentrq/agentrq/backend/addon"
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
	// Merged, both workspaces' are the one's that stays, which has to be known
	// before.
	merges := []addon.WorkspaceMerge{{WorkspaceID: wsID, OtherID: otherWS}, {WorkspaceID: wsID, OtherID: wsID}}
	if got, err := Merging(ctx, f.repo, merges); err != nil || len(got) != 1 || got[0].WorkspaceID != wsID || got[0].Says == "" {
		t.Errorf("of a merge it says %v, %v", got, err)
	}
	if err := errors.Join(WorkspaceMerged(ctx, f.repo, wsID, otherWS), WorkspaceMerged(ctx, f.repo, otherWS, wsID)); err != nil {
		t.Fatal(err)
	}
	for _, unread := range []int{0, 1} {
		n := 0
		if got, err := Merging(ctx, countFails{f.repo, &n, unread}, merges); err == nil {
			t.Errorf("unread, it says %v", got)
		}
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

// countFails is a repository that cannot count the webhooks once it did so at
// times.
type countFails struct {
	Repository
	n  *int
	at int
}

func (c countFails) CountWebhooks(ctx context.Context, workspaceID int64) (int64, error) {
	if *c.n == c.at {
		return 0, errors.New("down")
	}
	*c.n++
	return c.Repository.CountWebhooks(ctx, workspaceID)
}
