// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamentity

import "time"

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
