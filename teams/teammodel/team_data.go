// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammodel

import "time"

// OrganizationTeam is which team here a team's file became for an organization,
// so that whoever of it imports the file again finds the team, and does not
// make a second. It gives nobody access: whoever adds to the team has to be in
// it. It goes with the team, which a file may then bring back.
type OrganizationTeam struct {
	OrganizationID int64 `gorm:"primaryKey;autoIncrement:false"`
	// FileTeamID is the team's id in the file, which is another server's.
	FileTeamID int64 `gorm:"primaryKey;autoIncrement:false"`
	TeamID     int64 `gorm:"not null;index:idx_addon_teams_organization_teams_team_id"`
	CreatedAt  time.Time
}

func (OrganizationTeam) TableName() string { return "addon_teams_organization_teams" }

// ImportedRow is what a team workspace or a skill of a file became in the team
// it was imported into, so that the file finds it under another name, and does
// not bring back what was deleted here. It outlives the row, and goes with the
// team.
type ImportedRow struct {
	TeamID int64 `gorm:"primaryKey;autoIncrement:false"`
	// FileID is its id in the file, which is another server's.
	FileID int64 `gorm:"primaryKey;autoIncrement:false"`
	RowID  int64 `gorm:"not null"`
}

func (ImportedRow) TableName() string { return "addon_teams_imported_rows" }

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

// TeamOfFile is what the team of a file is for the organization of whoever
// imports it. Never stored.
type TeamOfFile struct {
	OrganizationID int64
	// TeamID and Name are the team's here, 0 and "" when there is none.
	TeamID int64
	Name   string
	// Member is whether whoever imports is in it, and Colleagues are the others
	// of the organization who are.
	Member     bool
	Colleagues []int64
}

// ImportState is what an account, and the team it imports into, have that a
// team's import goes by. Never stored.
type ImportState struct {
	// Teams is how many the account is in.
	Teams int
	// Workspaces are its own, by id, Files what those of an account's file
	// became, and Docs the titles of its Pano docs that have not expired.
	Workspaces map[int64]OwnWorkspace
	Files      map[int64]int64
	Docs       map[int64]string
	// The others are the team's; Skills are named, without the rest.
	Members        int
	TeamWorkspaces []TeamWorkspace
	Skills         []TeamSkill
	Shares         []WorkspaceShare
	DocShares      []PanoDocShare
	// Rows are what its team workspaces and skills are here, by their ids in
	// files imported before.
	Rows map[int64]int64
}

// OwnWorkspace is a workspace of the account's.
type OwnWorkspace struct {
	ID       int64
	Name     string
	ForkOfID int64
}
