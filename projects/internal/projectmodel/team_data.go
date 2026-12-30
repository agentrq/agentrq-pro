// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmodel

import "time"

// ImportedRow is what a project, a milestone or an issue of a file became in
// the team it was imported into, so that a later file adds to it and does not
// make it twice. It outlives the row, or a later file would bring back what
// was deleted here; it goes with the team.
type ImportedRow struct {
	TeamID int64 `gorm:"primaryKey;autoIncrement:false"`
	// FileID is its id in the file, which is another server's.
	FileID int64 `gorm:"primaryKey;autoIncrement:false"`
	RowID  int64 `gorm:"not null"`
}

// ImportedPerson is somebody whose work came with an import, by their name
// alone. Rows name them by ID where they name an account otherwise, and no
// account has it: nobody signs in as one, or is let in for being one.
type ImportedPerson struct {
	ID     int64  `gorm:"primaryKey;autoIncrement:false"`
	TeamID int64  `gorm:"not null;index:idx_addon_projects_imported_people_team_id"`
	Name   string `gorm:"type:varchar(255);not null"`
}

func (ImportedRow) TableName() string    { return "addon_projects_imported_rows" }
func (ImportedPerson) TableName() string { return "addon_projects_imported_people" }

// TeamRows are a team's projects with all in them, which an import stores, or a
// part of them, as an export reads them. Never stored itself.
type TeamRows struct {
	Keys       []TeamKey
	Projects   []Project
	Milestones []ProjectMilestone
	Links      []ProjectLink
	Workspaces []ProjectWorkspace
	Issues     []Issue
	IssueLinks []IssueLink
	Blockers   []IssueBlocker
	Activities []IssueActivity
	// Tasks are read by an export, IssueTasks stored by an import.
	Tasks      []DataTask
	IssueTasks []IssueTask
	Imported   []ImportedRow
	People     []ImportedPerson
}

// DataTask is a task working on an issue, and whose. Never stored.
type DataTask struct {
	TaskID      int64
	IssueID     int64
	UserID      int64
	WorkspaceID int64
	Status      string
	CreatedAt   time.Time
}

// TeamPlace is something, a workspace or a Pano doc, that a team is shown.
// Never stored.
type TeamPlace struct{ TeamID, ID int64 }

// ImportState is what the teams an import adds to have, and the account has
// for them. Never stored.
type ImportState struct {
	// Teams are the names of those that are there: a new one is not, until
	// Teams' part of the import is written. Peopled are those with somebody
	// else in them, or invited, who sees what comes in.
	Teams   map[int64]string
	Peopled map[int64]bool
	// Keys and Rows, by the id in the file, are of a team.
	Keys map[int64]TeamKey
	Rows map[TeamPlace]int64
	// Projects and Issues hold the columns an import goes by.
	Projects []Project
	Issues   []Issue
	Links    []ProjectLink
	// Workspaces work on projects, whoever's they are.
	Workspaces []ProjectWorkspace
	Milestones []ProjectMilestone
	People     []ImportedPerson
	// Parents are the account's own workspaces, each with its parent, or
	// itself when it is no fork, and Names their names. Docs are its Pano docs
	// that have not expired.
	Parents map[int64]int64
	Names   map[int64]string
	Docs    map[int64]bool
	// Worked are its tasks that work on an issue already.
	Worked map[int64]bool
	// SharedWorkspaces are its own a team reads the tasks of, and SharedDocs
	// the Pano docs a team is shown.
	SharedWorkspaces map[TeamPlace]bool
	SharedDocs       map[TeamPlace]bool
}
