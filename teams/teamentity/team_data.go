// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamentity

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/agentrq/agentrq/backend/addon"
)

// TeamData is a team as its file has it, but for the skills' files and the
// other add-ons' parts, which are written one at a time (TeamDataSkill,
// TeamDataPart). It names people by their id, 0 for nobody.
type TeamData struct {
	ID         int64
	Name       string
	CreatedAt  time.Time
	ExportedBy int64
	// Invitations is how many are open: whom they are to is not in the file.
	Invitations int
	Workspaces  []TeamDataWorkspace
	Shares      []TeamDataShare
	Docs        []TeamDataDoc
	Skills      []TeamDataSkill
	Members     []TeamDataMember
	// People are whoever else the file names, once it is read.
	People []TeamDataPerson
}

// TeamDataWorkspace is a team workspace. Of its Git Sync there is only whether
// it has one.
type TeamDataWorkspace struct {
	ID                   int64
	Name                 string
	Mission              string
	SelfLearningLoopNote string
	CreatedAt            time.Time
	GitSync              bool
}

// TeamDataShare is Owner's workspace WorkspaceID shared with the team. Name is
// "" where the team does not see it, as it is archived.
type TeamDataShare struct {
	ID              int64
	WorkspaceID     int64
	Name            string
	TeamWorkspaceID int64
	Owner           int64
	Parts           SharedParts
	CreatedAt       time.Time
}

// TeamDataDoc is Owner's Pano doc DocID shared with the team.
type TeamDataDoc struct {
	ID        int64
	DocID     int64
	Owner     int64
	CreatedAt time.Time
}

// TeamDataSkill is a skill of a team workspace.
type TeamDataSkill struct {
	ID              int64
	TeamWorkspaceID int64
	Name            string
	CreatedAt       time.Time
	// Files are the text of each, by its path.
	Files map[string]string
}

// TeamDataMember is who is in the team, with their address.
type TeamDataMember struct {
	TeamDataPerson
	Email    string
	JoinedAt time.Time
}

// TeamDataPerson is somebody the file names. Of whoever is not in the team
// there is no more.
type TeamDataPerson struct {
	ID   int64
	Name string
}

// TeamDataPart is what another add-on wrote into a team's file: how many
// projects and issues, and the names, by id, of those they name.
type TeamDataPart struct {
	Projects int
	Issues   int
	People   map[int64]string
	// Missing is a sentence for whoever exports, when the add-on could not
	// write its part; "" when it did.
	Missing string
}

// TeamDataExported is what a team's file holds. SkillsLost are those left out,
// by name, as their files could not be read.
type TeamDataExported struct {
	Projects   int
	Issues     int
	Addresses  int
	SkillsLost []string
	// Missing says what other add-ons could not write.
	Missing []string
}

// TeamDataImport is a team's file being imported by the account AccountID, the
// session's. File is all of its data, for the other add-ons.
type TeamDataImport struct {
	AccountID int64
	// JobID is the import's, 0 while it is only checked.
	JobID int64
	Data  TeamData
	File  json.RawMessage
}

// TeamDataPartImport is what another add-on brings its part of a team's file
// into the team TeamID by, once Teams' own is in.
type TeamDataPartImport struct {
	AccountID int64
	TeamID    int64
	// FileTeamID is the team's id in the file.
	FileTeamID int64
	// Me is who the account is in the file, 0 for nobody, and People the names
	// of all in it.
	Me     int64
	People map[int64]string
	// Linked are the accounts of those who joined the team with their address in
	// the file, by their ids there.
	Linked map[int64]int64
	// Workspaces are the account's own by the ids the file gives them.
	Workspaces map[int64]int64
	// SharedWorkspaces are those of the account's whose tasks the team sees
	// after the import, and SharedDocs its Pano docs, by their ids here.
	SharedWorkspaces, SharedDocs map[int64]bool
	File                         json.RawMessage
}

// TeamDataPartImported is what another add-on brought in, or would.
type TeamDataPartImported struct {
	Result           addon.DataFileResult
	Projects, Issues int
	// Work is what came in of others of the file, by their id there, but for
	// those who are linked already.
	Work map[int64]ImportedWork
}

// ImportedWork is how much of an import is somebody's: what becomes that of the
// account that joins with their address.
type ImportedWork struct {
	// Issues are those they made, Entries what the history says they did, and
	// Chosen the projects they led and issues they were to do.
	Issues, Entries, Chosen int
}

// String is what whoever approves an import, or joins the team, reads of it.
func (w ImportedWork) String() string {
	var parts []string
	for _, n := range []struct {
		n         int
		one, many string
	}{{w.Issues, "issue", "issues"}, {w.Entries, "line of history", "lines of history"}, {w.Chosen, "project to lead or issue to do", "projects to lead or issues to do"}} {
		switch {
		case n.n == 1:
			parts = append(parts, "1 "+n.one)
		case n.n > 1:
			parts = append(parts, strconv.Itoa(n.n)+" "+n.many)
		}
	}
	if len(parts) == 0 {
		return "nothing in the projects"
	}
	return strings.Join(parts, ", ")
}

// Add is both.
func (w ImportedWork) Add(more ImportedWork) ImportedWork {
	return ImportedWork{Issues: w.Issues + more.Issues, Entries: w.Entries + more.Entries, Chosen: w.Chosen + more.Chosen}
}

// ImportedMember is somebody a file says was in the team, with the address it
// has, until they join.
type ImportedMember struct {
	ID          int64
	Name, Email string
	Work        ImportedWork
	// JobID is the import's, and MatchedUserID whose address it was in the
	// organization of whoever imported, for the audit log alone.
	JobID, MatchedUserID int64
}

// TeamDataImported is what an import did: the team, whether it is new, and how
// many projects and issues came into it.
type TeamDataImported struct {
	TeamID           int64
	New              bool
	Projects, Issues int
	// Matched is how many of the file's members have the address of somebody of
	// the organization.
	Matched int
}
