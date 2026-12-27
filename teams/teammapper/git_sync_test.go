// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"reflect"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

func TestAGitSyncsRowEntityAndRecord(t *testing.T) {
	at := time.Unix(100, 0)
	req := teamentity.SaveTeamGitSyncRequest{
		TeamGitSyncRequest: teamentity.TeamGitSyncRequest{UserID: 1, TeamID: 2, TeamWorkspaceID: 3},
		Provider:           "github", Repo: "as typed",
	}
	row := FromSaveTeamGitSyncEntityToModel(req, 4, "acme/skills", "main", at)
	want := teammodel.TeamWorkspaceGitSync{
		ID: 4, CreatedAt: at, UpdatedAt: at, TeamID: 2, TeamWorkspaceID: 3, UserID: 1,
		Provider: "github", Repo: "acme/skills", Branch: "main",
	}
	if !reflect.DeepEqual(row, want) {
		t.Errorf("row = %+v", row)
	}
	row.LastSyncedAt, row.LastCommit, row.LastURL, row.LastError = &at, "c", "u", "e"
	if got := FromTeamGitSyncModelToEntity(row); !reflect.DeepEqual(got, &teamentity.TeamGitSync{
		Enabled: true, Provider: "github", Repo: "acme/skills", Branch: "main",
		LastSyncedAt: &at, LastCommit: "c", LastURL: "u", LastError: "e",
	}) {
		t.Errorf("entity = %+v", got)
	}
	target := int64(9)
	act := ToTeamGitSyncActivityModel(teammodel.TeamManagementActivity{ID: 5, CreatedAt: at, TargetWorkspaceID: &target}, 2, 1, "api", "", "", "")
	if act.ID != 5 || act.TeamID != 2 || act.ActorUserID != 1 || act.Action != teammodel.TeamActivityTeamWorkspaceGitSync ||
		act.TargetWorkspaceID != nil || act.Details != `{"branch":"","name":"api","provider":"","repo":""}` {
		t.Errorf("activity = %+v", act)
	}
}
