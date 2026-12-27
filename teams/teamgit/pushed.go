// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamgit

import (
	"context"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq/backend/addon"
)

// Pushed counts a push of a team workspace's own Git Sync, by the member who
// set the sync, as an agent, under its outcome: a failed one on Prometheus
// only, so a stored push is always one that happened.
func Pushed(count func(ctx context.Context, c addon.Count)) func(ctx context.Context, userID, teamID int64, outcome string) {
	return func(ctx context.Context, userID, _ int64, outcome string) {
		if outcome != addon.GitPushFailed {
			outcome = addon.GitPushSuccess
		}
		count(ctx, addon.Count{Action: teamentity.CountTeamGitSyncPush, UserID: userID, Actor: "agent",
			Outcome: outcome, NotStored: outcome == addon.GitPushFailed})
	}
}
