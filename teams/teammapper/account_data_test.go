// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// What the account's file says of its teams is what the importing server reads,
// and an account in no team has a section too: only then is Teams told what its
// workspaces were called.
func TestAccountDataSurvivesTheFile(t *testing.T) {
	d := FromTeamModelsToAccountData([]teammodel.Team{{ID: idCore, Name: "core", Version: 7}})
	section := FromAccountDataEntityToSection(d)
	if want := `{"teams":[{"id":"` + accountdata.FormatID(idCore) + `","name":"core"}]}`; string(section) != want {
		t.Errorf("the section is %s, want %s", section, want)
	}
	places := map[int64]int64{idSite: 7, idDoc: 6}
	got, err := FromSectionToAccountDataImportEntity(addon.AccountDataImport{AccountID: 5, PersonID: 6, Data: section, Workspaces: places})
	if err != nil || !reflect.DeepEqual(got, teamentity.AccountDataImport{AccountID: 5, Teams: []string{"core"}, Workspaces: places}) {
		t.Errorf("read back %+v, %v", got, err)
	}
	if rows := ToImportedWorkspaceModels(got); !slices.Equal(rows, []teammodel.ImportedWorkspace{{UserID: 5, FileWorkspaceID: idSite, WorkspaceID: 7}, {UserID: 5, FileWorkspaceID: idDoc, WorkspaceID: 6}}) {
		t.Errorf("keeps %+v", rows)
	}
	if none := FromAccountDataEntityToSection(teamentity.AccountData{}); string(none) != `{"teams":[]}` {
		t.Errorf("an account in no team has the section %s", none)
	}
	var refused *addon.Refusal
	if _, err := FromSectionToAccountDataImportEntity(addon.AccountDataImport{Data: json.RawMessage(`[]`)}); !errors.As(err, &refused) {
		t.Errorf("no section: %v", err)
	}
}

func TestShareAndActivityModels(t *testing.T) {
	at, now := time.Unix(1, 0), time.Unix(2, 0)
	s := ToWorkspaceShareModel(1, 2, 3, 4, 5, teamentity.SharedParts{Tasks: true, TeamMission: true}, at, now)
	if s != (teammodel.WorkspaceShare{ID: 1, UserID: 2, TeamID: 3, TeamWorkspaceID: 4, WorkspaceID: 5, CreatedAt: at, UpdatedAt: now, HideMemory: true, ManualTeamSkills: true, OwnSelfLearningNote: true}) {
		t.Errorf("the share is %+v", s)
	}
	a := ToWorkspaceSharedActivityModel(9, now, "site", s)
	if a.ID != 9 || a.TeamID != 3 || a.ActorUserID != 2 || *a.TargetWorkspaceID != 5 || a.Action != teammodel.TeamActivityWorkspaceShared ||
		a.Details != `{"autoOptInSkills":"off","memory":"off","tasks":"on","teamMission":"on","teamSelfLearningNote":"off","workspaceName":"site"}` {
		t.Errorf("its record is %+v", a)
	}
	a = ToTeamWorkspaceCreatedActivityModel(now, 2, teammodel.TeamWorkspace{ID: 4, TeamID: 3, Name: "Backend"})
	if a.ID != 4 || a.TeamID != 3 || a.ActorUserID != 2 || a.Action != teammodel.TeamActivityTeamWorkspaceCreated || a.Details != `{"name":"Backend"}` {
		t.Errorf("a team workspace's record is %+v", a)
	}
}
