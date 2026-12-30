// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmodel

import "time"

// ImportedRow is what a project, a milestone, an issue, a link, a workspace on a
// project or a task on an issue of a file became in the team it was imported
// into, so that a later file adds to it and does not make it twice. It outlives
// the row, or a later file would bring back what was deleted here; it goes with
// the team.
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
	ID     int64 `gorm:"primaryKey;autoIncrement:false"`
	TeamID int64 `gorm:"not null;index:idx_addon_projects_imported_people_team_id"`
	// FileID is their id in the file, which is another server's.
	FileID int64  `gorm:"not null;default:0"`
	Name   string `gorm:"type:varchar(255);not null"`
	// UserID is the account that joined the team with their address, and is whom
	// they are shown as from then on; 0 for nobody yet.
	UserID int64 `gorm:"not null;default:0;index:idx_addon_projects_imported_people_user_id"`
}

// ImportedChoice is a project somebody of a file led, or an issue they were to
// do: only a member may, so it waits until they are one. FileID is their id in
// the file, and RowID the project's or the issue's here.
type ImportedChoice struct {
	RowID  int64 `gorm:"primaryKey;autoIncrement:false"`
	TeamID int64 `gorm:"not null;index:idx_addon_projects_imported_choices_team_id"`
	FileID int64 `gorm:"not null"`
}

func (ImportedRow) TableName() string    { return "addon_projects_imported_rows" }
func (ImportedPerson) TableName() string { return "addon_projects_imported_people" }
func (ImportedChoice) TableName() string { return "addon_projects_imported_choices" }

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
	Choices    []ImportedChoice
	// Connected are the issues that were here and get some of IssueTasks, with
	// how many of these were counted as completed ones that are gone.
	Connected map[int64]int64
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

// ImportState is what the team an import adds to has, and the account has for
// it. Never stored.
type ImportState struct {
	Key TeamKey
	// Rows are what earlier files brought in, by the ids there.
	Rows map[int64]int64
	// Projects and Issues hold the columns an import goes by.
	Projects []Project
	Issues   []Issue
	Links    []ProjectLink
	// Workspaces work on projects, whoever's they are.
	Workspaces []ProjectWorkspace
	Milestones []ProjectMilestone
	People     []ImportedPerson
	// IssueLinks are what its issues link to: the issue and the key.
	IssueLinks []IssueLink
	// Members are who is in the team.
	Members map[int64]bool
	// Parents are what each of the account's workspaces is, itself or for a
	// fork its parent, and Names what they are called.
	Parents map[int64]int64
	Names   map[int64]string
	// Worked are the account's tasks that work on an issue already.
	Worked map[int64]bool
}
