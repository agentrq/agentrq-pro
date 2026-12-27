// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamgit

import (
	"context"
	"testing"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestPushedCountsAPushUnderItsOutcome(t *testing.T) {
	var got []addon.Count
	pushed := Pushed(func(_ context.Context, c addon.Count) { got = append(got, c) })
	pushed(context.Background(), 1, 2, addon.GitPushFailed)
	pushed(context.Background(), 3, 4, "anything else")
	want := []addon.Count{
		{Action: teamentity.CountTeamGitSyncPush, UserID: 1, Actor: "agent", Outcome: addon.GitPushFailed, NotStored: true},
		{Action: teamentity.CountTeamGitSyncPush, UserID: 3, Actor: "agent", Outcome: addon.GitPushSuccess},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("counted %+v", got)
	}
}
