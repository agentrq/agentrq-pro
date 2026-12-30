// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammodel

import "time"

// ImportedTeam is which team here a team of a file that an account imported
// became, so that what a later file adds to it finds its place. It gives
// nobody access: whoever adds to the team still has to be in it. It outlives
// the team, or a later file would bring back one the account deleted; it goes
// with the account.
type ImportedTeam struct {
	UserID int64 `gorm:"primaryKey;autoIncrement:false"`
	// FileTeamID is the team's id in the file, which is another server's.
	FileTeamID int64 `gorm:"primaryKey;autoIncrement:false"`
	TeamID     int64 `gorm:"not null;index:idx_addon_teams_imported_teams_team_id"`
	CreatedAt  time.Time
}

func (ImportedTeam) TableName() string { return "addon_teams_imported_teams" }

// ImportedWorkspace is the workspace here that a workspace of a file an account
// imported became, so that a team's file, which names it by its old id, finds
// it, whichever of the two comes first. It is the account's own, and gives
// nobody else anything; it goes with the workspace or the account.
type ImportedWorkspace struct {
	UserID int64 `gorm:"primaryKey;autoIncrement:false"`
	// FileWorkspaceID is its id in the file, which is another server's.
	FileWorkspaceID int64 `gorm:"primaryKey;autoIncrement:false"`
	WorkspaceID     int64 `gorm:"not null;index:idx_addon_teams_imported_workspaces_workspace_id"`
}

func (ImportedWorkspace) TableName() string { return "addon_teams_imported_workspaces" }

// TeamRows are a team with what is in it that its file holds. Never stored.
type TeamRows struct {
	Team    Team
	Members []TeamMember
	// Invitations is how many are open.
	Invitations int
	Workspaces  []TeamWorkspace
	Shares      []WorkspaceShare
	// Names are those of the shared workspaces that are not archived, by id.
	Names  map[int64]string
	Docs   []PanoDocShare
	Skills []TeamSkill
	// GitSyncs are the team workspaces that have one.
	GitSyncs []int64
}

// AccountState is what an account has that an import goes by. Never stored.
type AccountState struct {
	// Teams is how many it is in.
	Teams int
	// Imported are those of its earlier imports it is still in, by the id
	// their file gave them. The next four are of these teams.
	Imported map[int64]int64
	// Names are theirs here, by their id here.
	Names map[int64]string
	// Left are those it is in no more, gone ones too.
	Left           map[int64]bool
	TeamWorkspaces []TeamWorkspace
	Shares         []WorkspaceShare
	DocShares      []PanoDocShare
	// Workspaces are its own, by id, and Docs the titles of those of its own
	// that have not expired.
	Workspaces map[int64]OwnWorkspace
	Docs       map[int64]string
}

// OwnWorkspace is a workspace of the account's.
type OwnWorkspace struct {
	ID       int64
	Name     string
	ForkOfID int64
	// CreatedAt is the file's, for one that came in with an import.
	CreatedAt time.Time
}
