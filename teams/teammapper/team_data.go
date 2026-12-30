// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// TeamDataVersion is the shape of a team's file. Raise it when a field changes
// its meaning or goes, not when one is added.
const TeamDataVersion = 1

// A team's file, with the parts of the other add-ons on the team beside these
// lists. Its fields only grow: a file of an older server has to be read too. A
// person is their id among its members or its people, who come last, as only
// then all it names are known.
type (
	dataTeam struct {
		ID              string    `json:"id"`
		Name            string    `json:"name"`
		CreatedAt       time.Time `json:"createdAt"`
		OpenInvitations int       `json:"openInvitations"`
	}
	dataTeamWorkspace struct {
		ID                   string    `json:"id"`
		Name                 string    `json:"name"`
		Mission              string    `json:"mission,omitempty"`
		SelfLearningLoopNote string    `json:"selfLearningLoopNote,omitempty"`
		CreatedAt            time.Time `json:"createdAt"`
		GitSync              bool      `json:"gitSync,omitempty"`
	}
	dataShare struct {
		ID                   string    `json:"id"`
		WorkspaceID          string    `json:"workspaceId"`
		Name                 string    `json:"name,omitempty"`
		TeamWorkspaceID      string    `json:"teamWorkspaceId"`
		Owner                string    `json:"owner"`
		CreatedAt            time.Time `json:"createdAt"`
		Tasks                bool      `json:"tasks"`
		Memory               bool      `json:"memory"`
		AutoOptInSkills      bool      `json:"autoOptInSkills"`
		TeamMission          bool      `json:"teamMission"`
		TeamSelfLearningNote bool      `json:"teamSelfLearningNote"`
	}
	dataDoc struct {
		ID        string    `json:"id"`
		DocID     string    `json:"docId"`
		Owner     string    `json:"owner"`
		CreatedAt time.Time `json:"createdAt"`
	}
	dataSkill struct {
		ID              string    `json:"id"`
		TeamWorkspaceID string    `json:"teamWorkspaceId"`
		Name            string    `json:"name"`
		CreatedAt       time.Time `json:"createdAt"`
		// Files are the text of each, by its path.
		Files map[string]string `json:"files"`
	}
	dataPerson struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	dataMember struct {
		dataPerson
		Email    string    `json:"email"`
		JoinedAt time.Time `json:"joinedAt"`
	}
)

// WriteTeamData writes d, all of a team's file that is Teams' own but the
// skills and whoever is not in the team.
func WriteTeamData(w addon.DataFileWriter, d teamentity.TeamData) error {
	set := func(name string, v any) func() error { return func() error { return w.Set(name, v) } }
	add := func(list string, records []any) func() error { return func() error { return w.Add(list, records...) } }
	for _, write := range []func() error{
		set("team", dataTeam{ID: accountdata.FormatID(d.ID), Name: d.Name, CreatedAt: d.CreatedAt.UTC(), OpenInvitations: d.Invitations}),
		set("exportedBy", accountdata.FormatID(d.ExportedBy)),
		add("members", records(d.Members, func(m teamentity.TeamDataMember) dataMember {
			return dataMember{dataPerson: toDataPerson(m.TeamDataPerson), Email: m.Email, JoinedAt: m.JoinedAt.UTC()}
		})),
		add("teamWorkspaces", records(d.Workspaces, toDataTeamWorkspace)),
		add("sharedWorkspaces", records(d.Shares, toDataShare)),
		add("sharedPanoDocs", records(d.Docs, func(s teamentity.TeamDataDoc) dataDoc {
			return dataDoc{ID: accountdata.FormatID(s.ID), DocID: accountdata.FormatID(s.DocID), Owner: accountdata.FormatID(s.Owner), CreatedAt: s.CreatedAt.UTC()}
		})),
		add("skills", nil), // the list is there without any
	} {
		if err := write(); err != nil {
			return err
		}
	}
	return nil
}

// WriteTeamSkill writes a skill of the team's, after those written before.
func WriteTeamSkill(w addon.DataFileWriter, s teamentity.TeamDataSkill) error {
	return w.Add("skills", dataSkill{ID: accountdata.FormatID(s.ID), TeamWorkspaceID: accountdata.FormatID(s.TeamWorkspaceID), Name: s.Name, CreatedAt: s.CreatedAt.UTC(), Files: s.Files})
}

// WriteTeamPeople writes whoever else the file names, once all of it is
// written.
func WriteTeamPeople(w addon.DataFileWriter, people []teamentity.TeamDataPerson) error {
	return w.Add("people", records(people, toDataPerson)...)
}

// records is f of every item of list, as a file's writer takes them.
func records[A, B any](list []A, f func(A) B) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = f(v)
	}
	return out
}

func toDataTeamWorkspace(w teamentity.TeamDataWorkspace) dataTeamWorkspace {
	return dataTeamWorkspace{ID: accountdata.FormatID(w.ID), Name: w.Name, Mission: w.Mission, SelfLearningLoopNote: w.SelfLearningLoopNote, CreatedAt: w.CreatedAt.UTC(), GitSync: w.GitSync}
}

func toDataShare(s teamentity.TeamDataShare) dataShare {
	return dataShare{
		ID: accountdata.FormatID(s.ID), WorkspaceID: accountdata.FormatID(s.WorkspaceID), Name: s.Name, TeamWorkspaceID: accountdata.FormatID(s.TeamWorkspaceID),
		Owner: accountdata.FormatID(s.Owner), CreatedAt: s.CreatedAt.UTC(), Tasks: s.Parts.Tasks, Memory: s.Parts.Memory,
		AutoOptInSkills: s.Parts.AutoOptInSkills, TeamMission: s.Parts.TeamMission, TeamSelfLearningNote: s.Parts.TeamSelfLearningNote,
	}
}

func toDataPerson(p teamentity.TeamDataPerson) dataPerson {
	return dataPerson{ID: accountdata.FormatID(p.ID), Name: p.Name}
}

// FromTeamRowsModelToEntity is a team's file of its rows, but for its people.
func FromTeamRowsModelToEntity(rows teammodel.TeamRows) teamentity.TeamData {
	out := teamentity.TeamData{ID: rows.Team.ID, Name: rows.Team.Name, CreatedAt: rows.Team.CreatedAt, Invitations: rows.Invitations}
	for _, w := range rows.Workspaces {
		out.Workspaces = append(out.Workspaces, teamentity.TeamDataWorkspace{ID: w.ID, Name: w.Name, Mission: w.Mission,
			SelfLearningLoopNote: w.SelfLearningLoopNote, CreatedAt: w.CreatedAt, GitSync: slices.Contains(rows.GitSyncs, w.ID)})
	}
	for _, s := range rows.Shares {
		out.Shares = append(out.Shares, teamentity.TeamDataShare{ID: s.ID, WorkspaceID: s.WorkspaceID, Name: rows.Names[s.WorkspaceID], TeamWorkspaceID: s.TeamWorkspaceID, Owner: s.UserID, CreatedAt: s.CreatedAt,
			Parts: teamentity.SharedParts{Tasks: !s.HideTasks, Memory: !s.HideMemory, AutoOptInSkills: !s.ManualTeamSkills, TeamMission: !s.OwnMission, TeamSelfLearningNote: !s.OwnSelfLearningNote}})
	}
	for _, s := range rows.Docs {
		out.Docs = append(out.Docs, teamentity.TeamDataDoc{ID: s.ID, DocID: s.DocID, Owner: s.UserID, CreatedAt: s.CreatedAt})
	}
	for _, s := range rows.Skills {
		out.Skills = append(out.Skills, teamentity.TeamDataSkill{ID: s.ID, TeamWorkspaceID: s.TeamWorkspaceID, Name: s.Name, CreatedAt: s.CreatedAt})
	}
	return out
}

// ToTeamExportedActivityModel is the record, under id, of a team exported by
// the account: how much the file holds, and nothing of it.
func ToTeamExportedActivityModel(id int64, at time.Time, accountID, teamID int64, e teamentity.TeamDataExported) teammodel.TeamManagementActivity {
	details, _ := json.Marshal(map[string]string{"projects": strconv.Itoa(e.Projects), "issues": strconv.Itoa(e.Issues), "addresses": strconv.Itoa(e.Addresses)}) // strings only: it cannot fail
	return teammodel.TeamManagementActivity{ID: id, CreatedAt: at, TeamID: teamID, ActorUserID: accountID, Action: teammodel.TeamActivityTeamExported, Details: string(details)}
}

// FromTeamDataExportedToNotes says what is missing from a team's file.
func FromTeamDataExportedToNotes(e teamentity.TeamDataExported) []addon.DataNote {
	var out []addon.DataNote
	for _, what := range e.Missing {
		out = append(out, addon.DataNote{Text: what})
	}
	if len(e.SkillsLost) == 0 {
		return out
	}
	names := make([]string, len(e.SkillsLost))
	for i, name := range e.SkillsLost {
		names[i] = strconv.Quote(name)
	}
	return append(out, addon.DataNote{Text: "Skills that are not in the file, as their own files could not be read: " + accountdata.Names(names) + ". Save them again, then export the team once more."})
}

// ExportFailure is why a team was not exported, as an audit line has it: a code
// and never an error's own words, which may name a row.
func ExportFailure(err error) string {
	var refused *addon.Refusal
	switch {
	case errors.Is(err, addon.ErrNotFound):
		return "not_found"
	case errors.As(err, &refused):
		return "refused"
	}
	return "error"
}

// maxTeamRecords is how many objects and list items a team's file may hold: a
// record of core's limit for a file holds a few.
const maxTeamRecords = 1_000_000

// fromDataPerson is somebody by the id the file gives them, nobody for one that
// is none.
func fromDataPerson(id string) int64 { return max(accountdata.ParseID(id), 0) }

// FromDataFileImportToEntity reads a team's file being imported, an
// *addon.Refusal when it is not one. An id that is none reads as -1.
func FromDataFileImportToEntity(in addon.DataFileImport) (teamentity.TeamDataImport, error) {
	var f struct {
		Team       dataTeam            `json:"team"`
		ExportedBy string              `json:"exportedBy"`
		Members    []dataMember        `json:"members"`
		Workspaces []dataTeamWorkspace `json:"teamWorkspaces"`
		Shares     []dataShare         `json:"sharedWorkspaces"`
		Docs       []dataDoc           `json:"sharedPanoDocs"`
		Skills     []dataSkill         `json:"skills"`
		People     []dataPerson        `json:"people"`
	}
	if err := accountdata.Read("team", in.Data, maxTeamRecords, &f); err != nil {
		return teamentity.TeamDataImport{}, err
	}
	id := accountdata.ParseID
	d := teamentity.TeamData{ID: id(f.Team.ID), Name: f.Team.Name, CreatedAt: f.Team.CreatedAt, Invitations: f.Team.OpenInvitations, ExportedBy: fromDataPerson(f.ExportedBy)}
	for _, w := range f.Workspaces {
		d.Workspaces = append(d.Workspaces, teamentity.TeamDataWorkspace{ID: id(w.ID), Name: w.Name, Mission: w.Mission, SelfLearningLoopNote: w.SelfLearningLoopNote, CreatedAt: w.CreatedAt, GitSync: w.GitSync})
	}
	for _, s := range f.Shares {
		d.Shares = append(d.Shares, teamentity.TeamDataShare{ID: id(s.ID), WorkspaceID: id(s.WorkspaceID), Name: s.Name, TeamWorkspaceID: id(s.TeamWorkspaceID), Owner: fromDataPerson(s.Owner), CreatedAt: s.CreatedAt,
			Parts: teamentity.SharedParts{Tasks: s.Tasks, Memory: s.Memory, AutoOptInSkills: s.AutoOptInSkills, TeamMission: s.TeamMission, TeamSelfLearningNote: s.TeamSelfLearningNote}})
	}
	for _, s := range f.Docs {
		d.Docs = append(d.Docs, teamentity.TeamDataDoc{ID: id(s.ID), DocID: id(s.DocID), Owner: fromDataPerson(s.Owner), CreatedAt: s.CreatedAt})
	}
	for _, s := range f.Skills {
		d.Skills = append(d.Skills, teamentity.TeamDataSkill{ID: id(s.ID), TeamWorkspaceID: id(s.TeamWorkspaceID), Name: s.Name, CreatedAt: s.CreatedAt, Files: s.Files})
	}
	for _, m := range f.Members {
		d.Members = append(d.Members, teamentity.TeamDataMember{TeamDataPerson: teamentity.TeamDataPerson{ID: fromDataPerson(m.ID), Name: m.Name}, Email: m.Email, JoinedAt: m.JoinedAt})
	}
	for _, p := range f.People {
		d.People = append(d.People, teamentity.TeamDataPerson{ID: fromDataPerson(p.ID), Name: p.Name})
	}
	return teamentity.TeamDataImport{AccountID: in.AccountID, JobID: in.JobID, Data: d, File: in.Data}, nil
}

// ToImportedMemberModel is a member of a file, whose folded address is email, as
// the import in keeps them under id, with what came in of theirs.
func ToImportedMemberModel(id int64, at time.Time, teamID int64, in teamentity.TeamDataImport, m teamentity.TeamDataMember, email string, matched int64, w teamentity.ImportedWork) teammodel.ImportedMember {
	return teammodel.ImportedMember{ID: id, TeamID: teamID, FileID: m.ID, Name: m.Name, Email: email, MatchedUserID: matched, ImportedBy: in.AccountID, JobID: in.JobID,
		Issues: w.Issues, Entries: w.Entries, Chosen: w.Chosen, CreatedAt: at}
}

// FromImportedMemberModelToEntity is an imported member as the team reads them.
func FromImportedMemberModelToEntity(m teammodel.ImportedMember) teamentity.ImportedMember {
	return teamentity.ImportedMember{ID: m.ID, Name: m.Name, Email: m.Email, JobID: m.JobID, MatchedUserID: m.MatchedUserID,
		Work: teamentity.ImportedWork{Issues: m.Issues, Entries: m.Entries, Chosen: m.Chosen}}
}

// ToTeamImportedActivityModel is the record, under id, of a team's file brought
// in by the account: how much of it, and nothing of it.
func ToTeamImportedActivityModel(id int64, at time.Time, accountID int64, i teamentity.TeamDataImported) teammodel.TeamManagementActivity {
	details, _ := json.Marshal(map[string]string{"projects": strconv.Itoa(i.Projects), "issues": strconv.Itoa(i.Issues)}) // strings only: it cannot fail
	return teammodel.TeamManagementActivity{ID: id, CreatedAt: at, TeamID: i.TeamID, ActorUserID: accountID, Action: teammodel.TeamActivityTeamImported, Details: string(details)}
}

// notedTeams is how many teams an account's export links to one by one. All
// notes are sent in one header, of which a proxy may take no more than 4 KB.
const notedTeams = 3

// FromAccountDataToExportNotes says of the teams of an account that is about to
// be exported that each has a file of its own, and where, and
// in which order they are imported. without are the add-ons whose data is in no
// file of this server (addon.ExportWithout).
func FromAccountDataToExportNotes(d teamentity.AccountData, without []string) []addon.DataNote {
	var out []addon.DataNote
	what := "The team %.40q and its projects are not in this file. A team has an export of its own."
	if slices.Contains(without, "projects") {
		what = "The team %.40q is not in this file. A team has an export of its own, without its projects."
	}
	for _, t := range d.Teams[:min(len(d.Teams), notedTeams)] {
		out = append(out, addon.DataNote{Text: fmt.Sprintf(what, t.Name),
			Link: "/teams/" + accountdata.FormatID(t.ID) + "/settings?tab=data", LinkText: "Export the team"})
	}
	if more := len(d.Teams) - len(out); more > 0 {
		out = append(out, addon.DataNote{Text: accountdata.Some(more, "more team of yours is", "more teams of yours are") + " not in this file either. Export each in its settings, under Export."})
	}
	if len(out) > 0 {
		out = append(out, addon.DataNote{Text: teamentity.ImportOrder})
	}
	return out
}
