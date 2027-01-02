// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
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
	if err := errors.Join(WorkspaceMerged(ctx, f.repo, wsID, otherWS, time.Now()), WorkspaceMerged(ctx, f.repo, otherWS, wsID, time.Now())); err != nil {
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

// An endpoint that both workspaces send the same events is sent each once after
// they are merged: the one that came along comes off, and nothing else does.
func TestWorkspaceMergedSendsEachEventOnce(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	const a, b = "https://a.example.com", "https://b.example.com"
	hook := func(id, workspaceID int64, url, events string, on bool) model.Webhook {
		return model.Webhook{ID: id, WorkspaceID: workspaceID, UserID: owner, URL: url, Events: events, Enabled: on}
	}
	rows := []model.Webhook{
		hook(11, wsID, a, `["task.*"]`, true),
		hook(12, wsID, b, `["*"]`, false),
		hook(1, otherWS, a, `["task.created"]`, true),                     // sent by 11 already
		hook(2, otherWS, a, `["task.created","workspace.updated"]`, true), // sends more
		hook(3, otherWS, b, `["task.created"]`, true),                     // 12 is off
		hook(4, otherWS, a, `["task.created"]`, false),                    // off, for no reason of ours
	}
	for _, fails := range []string{"", "ListWebhooks", "MoveWorkspaceWebhooks", "UpdateWebhook"} {
		f := setup(t)
		for _, w := range rows {
			if err := f.repo.CreateWebhook(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		if fails != "" {
			f.repo.failOn(fails, errDown)
			if err := WorkspaceMerged(ctx, f.repo, wsID, otherWS, now); !errors.Is(err, errDown) {
				t.Errorf("without %s: %v", fails, err)
			}
			continue
		}
		if err := WorkspaceMerged(ctx, f.repo, wsID, otherWS, now); err != nil {
			t.Fatal(err)
		}
		all, err := f.repo.ListWebhooks(ctx, wsID)
		var got []string
		for _, w := range all {
			got = append(got, fmt.Sprint(w.ID, " ", w.Enabled, w.DisabledReason))
		}
		if want := "[1 falsereplaced 2 true 3 true 4 false 11 true 12 false]"; err != nil || fmt.Sprint(got) != want {
			t.Errorf("merged %v, %v, want %s", got, err, want)
		}
	}
	second := setup(t)
	n := 0
	if err := WorkspaceMerged(ctx, listFails{second.repo, &n}, wsID, otherWS, now); !errors.Is(err, errDown) {
		t.Errorf("the other's unread: %v", err)
	}
}

// listFails is a repository that lists the webhooks of one workspace alone.
type listFails struct {
	Repository
	n *int
}

func (l listFails) ListWebhooks(ctx context.Context, workspaceID int64) ([]model.Webhook, error) {
	if *l.n++; *l.n > 1 {
		return nil, errDown
	}
	return l.Repository.ListWebhooks(ctx, workspaceID)
}
