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

func TestATeamWorkspacesTextsAndTheirRecord(t *testing.T) {
	at := time.Unix(100, 0)
	got := FromTeamWorkspaceModelToTextsEntity(teammodel.TeamWorkspace{ID: 3, TeamID: 2, Name: "api", Mission: "m", SelfLearningLoopNote: "n", UpdatedAt: at, Version: 9})
	want := teamentity.TeamWorkspaceTexts{TeamID: 2, TeamWorkspaceID: 3, Name: "api", Mission: "m", SelfLearningLoopNote: "n", UpdatedAt: at}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("texts = %+v", got)
	}
	shared := FromSharedTextsModelToEntity(teammodel.SharedTexts{Description: "m", SelfLearningLoopNote: "n", UserID: 4, OwnMission: true})
	if shared != (teamentity.SharedTexts{Mission: "m", SelfLearningLoopNote: "n", OwnerID: 4, OwnMission: true}) {
		t.Errorf("shared = %+v", shared)
	}
	if !FromSharedTextsModelToEntity(teammodel.SharedTexts{OwnSelfLearningNote: true}).OwnSelfLearningNote {
		t.Error("a kept note is not read")
	}
	act := ToTeamWorkspaceTextsActivityModel(5, at, 2, 1, "api")
	if act.ID != 5 || !act.CreatedAt.Equal(at) || act.TeamID != 2 || act.ActorUserID != 1 || act.Action != teammodel.TeamActivityTeamWorkspaceTexts ||
		act.TargetWorkspaceID != nil || act.Details != `{"name":"api"}` {
		t.Errorf("activity = %+v", act)
	}
}
