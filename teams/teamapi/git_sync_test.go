// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamapi

import (
	"testing"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

func TestFromSaveTeamGitSyncRequestViewToEntity(t *testing.T) {
	got := FromSaveTeamGitSyncRequestViewToEntity(
		teamentity.TeamChange{UserID: 1, TeamID: 2, Version: 3}, 4,
		SaveTeamGitSyncRequest{Version: 9, Provider: "gitlab", Repo: "grp/skills", Branch: "agentrq"},
	)
	want := teamentity.SaveTeamGitSyncRequest{
		TeamGitSyncRequest: teamentity.TeamGitSyncRequest{UserID: 1, TeamID: 2, TeamWorkspaceID: 4, Version: 3},
		Provider:           "gitlab", Repo: "grp/skills", Branch: "agentrq",
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
