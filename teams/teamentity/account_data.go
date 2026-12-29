// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamentity

import "time"

// AccountData is the Teams section of an account's data export.
type AccountData struct {
	Teams []AccountTeam
}

// AccountTeam is a team the account is in. Of the others in it, there is only
// how many they are.
type AccountTeam struct {
	ID           int64
	Name         string
	CreatedAt    time.Time
	OtherMembers int
	Invitations  int
	Workspaces   []AccountTeamWorkspace
	Shares       []AccountShare
	Docs         []AccountDocShare
}

// AccountTeamWorkspace is a team workspace. Its skills are only named, as
// their files are not exported, and of its Git Sync there is only whether it
// has one.
type AccountTeamWorkspace struct {
	ID                   int64
	Name                 string
	Mission              string
	SelfLearningLoopNote string
	CreatedAt            time.Time
	Skills               []string
	GitSync              bool
}

// AccountShare is a workspace of the account's own that is shared with the
// team.
type AccountShare struct {
	WorkspaceID     int64
	TeamWorkspaceID int64
	Parts           SharedParts
	CreatedAt       time.Time
}

// AccountDocShare is a Pano doc of the account's own that is shared with the
// team.
type AccountDocShare struct {
	DocID     int64
	CreatedAt time.Time
}

// AccountDataImport is a section to bring into the account AccountID, the
// session's. The rest is of the file, but for Workspaces: the account's, by
// the ids the file gives them.
type AccountDataImport struct {
	AccountID  int64
	Data       AccountData
	Cutoff     time.Time
	Workspaces map[int64]int64
}
