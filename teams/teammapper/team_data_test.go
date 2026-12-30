// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

const (
	idCore, idBackend, idSite, idDoc = int64(482467435371298801), int64(482467435371298802), int64(482467435371298803), int64(482467435371298804)
	idAlice, idBob                   = int64(482467435371298805), int64(482467435371298806)
)

func TestFromTeamRowsModelToEntity(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	got := FromTeamRowsModelToEntity(teammodel.TeamRows{
		Team: teammodel.Team{ID: idCore, Name: "core", CreatedAt: at}, Members: []teammodel.TeamMember{{UserID: idAlice}}, Invitations: 2,
		Workspaces: []teammodel.TeamWorkspace{{ID: idBackend, TeamID: idCore, Name: "Backend", Mission: "ship", SelfLearningLoopNote: "learn", CreatedAt: at}, {ID: 9, Name: "Docs"}},
		Shares:     []teammodel.WorkspaceShare{{ID: 1, WorkspaceID: idSite, UserID: idAlice, TeamWorkspaceID: idBackend, CreatedAt: at, HideMemory: true, OwnMission: true}, {ID: 2, WorkspaceID: 8, UserID: idBob}},
		Names:      map[int64]string{idSite: "site"},
		Docs:       []teammodel.PanoDocShare{{ID: 3, DocID: idDoc, UserID: idAlice, CreatedAt: at}},
		Skills:     []teammodel.TeamSkill{{ID: 4, TeamWorkspaceID: idBackend, Name: "deploy", CreatedAt: at}}, GitSyncs: []int64{idBackend},
	})
	want := teamentity.TeamData{
		ID: idCore, Name: "core", CreatedAt: at, Invitations: 2,
		Workspaces: []teamentity.TeamDataWorkspace{{ID: idBackend, Name: "Backend", Mission: "ship", SelfLearningLoopNote: "learn", CreatedAt: at, GitSync: true}, {ID: 9, Name: "Docs"}},
		Shares: []teamentity.TeamDataShare{
			{ID: 1, WorkspaceID: idSite, Name: "site", TeamWorkspaceID: idBackend, Owner: idAlice, CreatedAt: at, Parts: teamentity.SharedParts{Tasks: true, AutoOptInSkills: true, TeamSelfLearningNote: true}},
			{ID: 2, WorkspaceID: 8, Owner: idBob, Parts: teamentity.SharedParts{Tasks: true, Memory: true, AutoOptInSkills: true, TeamMission: true, TeamSelfLearningNote: true}},
		},
		Docs:   []teamentity.TeamDataDoc{{ID: 3, DocID: idDoc, Owner: idAlice, CreatedAt: at}},
		Skills: []teamentity.TeamDataSkill{{ID: 4, TeamWorkspaceID: idBackend, Name: "deploy", CreatedAt: at}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("of the rows\n%+v\nwant\n%+v", got, want)
	}
}

// The names a file has are for ever: an older one has to be read.
func TestWriteTeamData(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.FixedZone("", 3600))
	d := teamentity.TeamData{
		ID: idCore, Name: "core", CreatedAt: at, ExportedBy: idAlice, Invitations: 2,
		Workspaces: []teamentity.TeamDataWorkspace{{ID: idBackend, Name: "Backend", Mission: "ship", SelfLearningLoopNote: "learn", CreatedAt: at, GitSync: true}},
		Shares:     []teamentity.TeamDataShare{{ID: 1, WorkspaceID: idSite, Name: "site", TeamWorkspaceID: idBackend, Owner: idAlice, CreatedAt: at, Parts: teamentity.SharedParts{Tasks: true, TeamMission: true}}},
		Docs:       []teamentity.TeamDataDoc{{ID: 3, DocID: idDoc, Owner: idAlice, CreatedAt: at}},
		Members:    []teamentity.TeamDataMember{{TeamDataPerson: teamentity.TeamDataPerson{ID: idAlice, Name: "Alice"}, Email: "alice@x.io", JoinedAt: at}},
	}
	skill := teamentity.TeamDataSkill{ID: 4, TeamWorkspaceID: idBackend, Name: "deploy", CreatedAt: at, Files: map[string]string{"SKILL.md": "text"}}
	f := &accountdatatest.File{}
	if err := errors.Join(WriteTeamData(f, d), WriteTeamSkill(f, skill), WriteTeamPeople(f, []teamentity.TeamDataPerson{{ID: idBob, Name: "Bob"}})); err != nil {
		t.Fatal(err)
	}
	id := accountdata.FormatID
	const utc = `"2026-12-01T09:00:00Z"`
	want := `{"team":{"id":"` + id(idCore) + `","name":"core","createdAt":` + utc + `,"openInvitations":2},"exportedBy":"` + id(idAlice) + `",` +
		`"members":[{"id":"` + id(idAlice) + `","name":"Alice","email":"alice@x.io","joinedAt":` + utc + `}],` +
		`"teamWorkspaces":[{"id":"` + id(idBackend) + `","name":"Backend","mission":"ship","selfLearningLoopNote":"learn","createdAt":` + utc + `,"gitSync":true}],` +
		`"sharedWorkspaces":[{"id":"` + id(1) + `","workspaceId":"` + id(idSite) + `","name":"site","teamWorkspaceId":"` + id(idBackend) + `","owner":"` + id(idAlice) + `","createdAt":` + utc +
		`,"tasks":true,"memory":false,"autoOptInSkills":false,"teamMission":true,"teamSelfLearningNote":false}],` +
		`"sharedPanoDocs":[{"id":"` + id(3) + `","docId":"` + id(idDoc) + `","owner":"` + id(idAlice) + `","createdAt":` + utc + `}],` +
		`"skills":[{"id":"` + id(4) + `","teamWorkspaceId":"` + id(idBackend) + `","name":"deploy","createdAt":` + utc + `,"files":{"SKILL.md":"text"}}],` +
		`"people":[{"id":"` + id(idBob) + `","name":"Bob"}]}`
	if got := f.Data(); got != want {
		t.Errorf("wrote\n%s\nwant\n%s", got, want)
	}
	// A new team has every list, empty.
	f = &accountdatatest.File{}
	if err := errors.Join(WriteTeamData(f, teamentity.TeamData{}), WriteTeamPeople(f, nil)); err != nil || !slices.Equal(f.Names(), []string{"team", "exportedBy", "members", "teamWorkspaces", "sharedWorkspaces", "sharedPanoDocs", "skills", "people"}) {
		t.Errorf("an empty team has %v, %v", f.Names(), err)
	}
	full := errors.New("full")
	if err := WriteTeamData(&accountdatatest.File{Failing: "sharedWorkspaces", Fails: full}, d); !errors.Is(err, full) {
		t.Errorf("written to nowhere: %v", err)
	}
}

func TestExportNotes(t *testing.T) {
	if notes := FromTeamDataExportedToNotes(teamentity.TeamDataExported{Issues: 1}); notes != nil {
		t.Errorf("nothing is missing, and it says %v", notes)
	}
	if notes := FromTeamDataExportedToNotes(teamentity.TeamDataExported{SkillsLost: []string{"deploy", "lint"}}); len(notes) != 1 || !strings.Contains(notes[0].Text, `"deploy", "lint"`) || notes[0].Link != "" {
		t.Errorf("of two lost skills it says %+v", notes)
	}
	if notes := FromTeamDataExportedToNotes(teamentity.TeamDataExported{Missing: []string{"No projects."}, SkillsLost: []string{"lint"}}); len(notes) != 2 || notes[0].Text != "No projects." {
		t.Errorf("without the projects it says %+v", notes)
	}
	notes := FromAccountDataToExportNotes(teamentity.AccountData{Teams: []teamentity.AccountTeam{{ID: idCore, Name: "core"}, {ID: 2, Name: "ops"}}}, nil)
	if len(notes) != 3 || notes[2].Text != teamentity.ImportOrder || !strings.Contains(notes[0].Text, `"core" and its projects are not in this file`) || notes[0].Link != "/teams/"+accountdata.FormatID(idCore)+"/settings?tab=data" || notes[0].LinkText == "" {
		t.Errorf("before an account's export it says %+v", notes)
	}
	if notes := FromAccountDataToExportNotes(teamentity.AccountData{Teams: []teamentity.AccountTeam{{ID: 2, Name: "ops"}}}, []string{"projects"}); notes[0].Text != `The team "ops" is not in this file. A team has an export of its own, without its projects.` {
		t.Errorf("while projects are in no file it says %+v", notes[0])
	}
	// However many and long: they are sent in one header.
	many := make([]teamentity.AccountTeam, 500)
	for i := range many {
		many[i] = teamentity.AccountTeam{ID: int64(i + 1), Name: strings.Repeat("🐙", 128)}
	}
	notes = FromAccountDataToExportNotes(teamentity.AccountData{Teams: many}, []string{"projects"})
	size := 0
	for _, r := range fmt.Sprintf("%+v", notes) {
		if size++; r > 127 {
			size += 11 // as two escapes
		}
	}
	if len(notes) != notedTeams+2 || !strings.HasPrefix(notes[notedTeams].Text, "497 more teams of yours are not in this file either") || size > 3000 {
		t.Errorf("of 500 teams it says %d notes in %d bytes, the last %+v", len(notes), size, notes[len(notes)-1])
	}
}

// The log of an export has a code and never an error's own words.
func TestExportFailure(t *testing.T) {
	for want, err := range map[string]error{"not_found": fmt.Errorf("x: %w", addon.ErrNotFound), "refused": &addon.Refusal{Message: "Alice's team"}, "error": errors.New("row alice@x.io")} {
		if got := ExportFailure(err); got != want {
			t.Errorf("%v is %q, want %q", err, got, want)
		}
	}
}

func TestToTeamExportedActivityModel(t *testing.T) {
	at := time.Unix(1, 0)
	got := ToTeamExportedActivityModel(9, at, idAlice, idCore, teamentity.TeamDataExported{Projects: 1, Issues: 22, Addresses: 3})
	if got != (teammodel.TeamManagementActivity{ID: 9, CreatedAt: at, TeamID: idCore, ActorUserID: idAlice, Action: teammodel.TeamActivityTeamExported, Details: `{"addresses":"3","issues":"22","projects":"1"}`}) {
		t.Errorf("recorded %+v", got)
	}
}

// What was written reads as it was, and a record that names nobody, or has no
// id, is told apart from one that does.
func TestATeamsFileReadsAsItWasWritten(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	want := teamentity.TeamData{
		ID: idCore, Name: "core", CreatedAt: at, Invitations: 2, ExportedBy: idAlice,
		Members:    []teamentity.TeamDataMember{{TeamDataPerson: teamentity.TeamDataPerson{ID: idAlice, Name: "Alice"}, Email: "alice@x.io", JoinedAt: at}},
		Workspaces: []teamentity.TeamDataWorkspace{{ID: 11, Name: "Backend", Mission: "m", SelfLearningLoopNote: "n", CreatedAt: at, GitSync: true}},
		Shares:     []teamentity.TeamDataShare{{ID: 12, WorkspaceID: 13, Name: "site", TeamWorkspaceID: 11, Owner: idAlice, CreatedAt: at, Parts: teamentity.SharedParts{Tasks: true, TeamMission: true}}},
		Docs:       []teamentity.TeamDataDoc{{ID: 14, DocID: 15, Owner: idAlice, CreatedAt: at}},
		Skills:     []teamentity.TeamDataSkill{{ID: 16, TeamWorkspaceID: 11, Name: "ship", CreatedAt: at, Files: map[string]string{"SKILL.md": "x"}}},
		People:     []teamentity.TeamDataPerson{{ID: 17, Name: "Carol"}},
	}
	f := &accountdatatest.File{}
	if err := errors.Join(WriteTeamData(f, want), WriteTeamSkill(f, want.Skills[0]), WriteTeamPeople(f, want.People)); err != nil {
		t.Fatal(err)
	}
	in := addon.DataFileImport{DataFileQuery: addon.DataFileQuery{AccountID: idAlice}, Data: []byte(f.Data())}
	got, err := FromDataFileImportToEntity(in)
	if err != nil || !reflect.DeepEqual(got.Data, want) || got.AccountID != idAlice || string(got.File) != f.Data() {
		t.Errorf("read %+v, %v, want %+v", got, err, want)
	}
	in.Data = []byte(`{"team":{"id":"!"},"exportedBy":"!","members":[{"id":"!"}],"people":[{}],"sharedPanoDocs":[{"docId":"-"}]}`)
	if got, err := FromDataFileImportToEntity(in); err != nil || got.Data.ID != -1 || got.Data.ExportedBy != 0 || got.Data.Members[0].ID != 0 || got.Data.People[0].ID != 0 || got.Data.Docs[0].DocID != -1 {
		t.Errorf("ids that are none read as %+v, %v", got.Data, err)
	}
	in.Data = []byte(`[]`)
	if _, err := FromDataFileImportToEntity(in); !errors.As(err, new(*addon.Refusal)) {
		t.Errorf("what is no team: %v", err)
	}
}

func TestToTeamImportedActivityModel(t *testing.T) {
	at := time.Unix(1, 0)
	got := ToTeamImportedActivityModel(9, at, idAlice, teamentity.TeamDataImported{TeamID: idCore, New: true, Projects: 1, Issues: 22})
	if got != (teammodel.TeamManagementActivity{ID: 9, CreatedAt: at, TeamID: idCore, ActorUserID: idAlice, Action: teammodel.TeamActivityTeamImported, Details: `{"issues":"22","projects":"1"}`}) {
		t.Errorf("recorded %+v", got)
	}
}

func TestAnImportedMemberIsKeptAndRead(t *testing.T) {
	at, work := time.Unix(1, 0), teamentity.ImportedWork{Issues: 1, Entries: 2, Chosen: 3}
	row := ToImportedMemberModel(9, at, idCore, teamentity.TeamDataImport{AccountID: idAlice, JobID: 5}, teamentity.TeamDataMember{TeamDataPerson: teamentity.TeamDataPerson{ID: 70, Name: "Bob"}, Email: "BOB@x.io"}, "bob@x.io", 8, work)
	if row != (teammodel.ImportedMember{ID: 9, TeamID: idCore, FileID: 70, Name: "Bob", Email: "bob@x.io", MatchedUserID: 8, ImportedBy: idAlice, JobID: 5, Issues: 1, Entries: 2, Chosen: 3, CreatedAt: at}) {
		t.Errorf("kept as %+v", row)
	}
	if got := FromImportedMemberModelToEntity(row); got != (teamentity.ImportedMember{ID: 9, Name: "Bob", Email: "bob@x.io", Work: work, JobID: 5, MatchedUserID: 8}) {
		t.Errorf("read as %+v", got)
	}
}
