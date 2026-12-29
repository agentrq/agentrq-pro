// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

const (
	idCore, idBackend, idSite, idDoc = int64(482467435371298801), int64(482467435371298802), int64(482467435371298803), int64(482467435371298804)
)

// What the rows say is what the importing server reads.
func TestAccountDataSurvivesTheFile(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	d := FromAccountTeamsModelToEntity(teammodel.AccountTeams{
		Teams: []teammodel.Team{{ID: idCore, Name: "core", CreatedAt: at}}, Members: map[int64]int{idCore: 3}, Invitations: map[int64]int{idCore: 2},
		Workspaces: []teammodel.TeamWorkspace{{ID: idBackend, TeamID: idCore, Name: "Backend", Mission: "ship", SelfLearningLoopNote: "learn", CreatedAt: at}},
		Shares:     []teammodel.WorkspaceShare{{TeamID: idCore, WorkspaceID: idSite, TeamWorkspaceID: idBackend, CreatedAt: at, HideMemory: true, OwnMission: true}},
		Docs:       []teammodel.PanoDocShare{{TeamID: idCore, DocID: idDoc, CreatedAt: at}},
		Skills:     []teammodel.TeamSkill{{TeamWorkspaceID: idBackend, Name: "deploy"}}, GitSyncs: []int64{idBackend},
	})
	want := teamentity.AccountData{Teams: []teamentity.AccountTeam{{
		ID: idCore, Name: "core", CreatedAt: at, OtherMembers: 2, Invitations: 2,
		Workspaces: []teamentity.AccountTeamWorkspace{{ID: idBackend, Name: "Backend", Mission: "ship", SelfLearningLoopNote: "learn", CreatedAt: at, Skills: []string{"deploy"}, GitSync: true}},
		Shares:     []teamentity.AccountShare{{WorkspaceID: idSite, TeamWorkspaceID: idBackend, CreatedAt: at, Parts: teamentity.SharedParts{Tasks: true, AutoOptInSkills: true, TeamSelfLearningNote: true}}},
		Docs:       []teamentity.AccountDocShare{{DocID: idDoc, CreatedAt: at}},
	}}}
	if !reflect.DeepEqual(d, want) {
		t.Errorf("of the rows\n%+v\nwant\n%+v", d, want)
	}
	// The account left as the export counted.
	if alone := FromAccountTeamsModelToEntity(teammodel.AccountTeams{Teams: []teammodel.Team{{ID: idCore}}}); alone.Teams[0].OtherMembers != 0 {
		t.Errorf("a team nobody is in has %d others", alone.Teams[0].OtherMembers)
	}
	section := FromAccountDataEntityToSection(d)
	places := map[int64]int64{idSite: 7}
	got, err := FromSectionToAccountDataImportEntity(addon.AccountDataImport{AccountID: 5, PersonID: 6, Data: section, Cutoff: at, Workspaces: places})
	if err != nil || !reflect.DeepEqual(got, teamentity.AccountDataImport{AccountID: 5, Data: want, Cutoff: at, Workspaces: places}) {
		t.Errorf("read back %+v, %v", got, err)
	}
	// The names a file has are for ever: an older one has to be read.
	var raw any
	if err := json.Unmarshal(section, &raw); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{`"teams"`, `"otherMembers":2`, `"openInvitations":2`, `"teamWorkspaces"`, `"sharedWorkspaces"`, `"sharedPanoDocs"`, `"skillNames":["deploy"]`, `"gitSync":true`, `"selfLearningLoopNote":"learn"`} {
		if !strings.Contains(string(section), name) {
			t.Errorf("the file has no %s: %s", name, section)
		}
	}
	if FromAccountDataEntityToSection(teamentity.AccountData{}) != nil {
		t.Error("an account in no team has a section")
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
