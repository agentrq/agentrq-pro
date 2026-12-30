// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectentity

import (
	"time"
)

// TeamData is Projects' part of a team's file: all of its projects, whoever's
// they are. Everybody in it is named by their id there, 0 for nobody.
type TeamData struct {
	Key        string
	LastNumber int64
	Projects   []DataProject
	// People are the names of those it names, by id: Teams' part of the file
	// has them.
	People map[int64]string
}

// TeamDataExported is what an export wrote: how many projects and issues, and
// the names, by id, of those they name.
type TeamDataExported struct {
	Projects int
	Issues   int
	People   map[int64]string
}

type DataProject struct {
	ID          int64
	Name        string
	Summary     string
	Description string
	Icon        string
	Color       string
	Status      string
	Priority    string
	Lead        int64
	StartDate   Day
	TargetDate  Day
	SortOrder   float64
	Made        DataMade
	UpdatedAt   time.Time
	Milestones  []DataMilestone
	Links       []DataLink
	Workspaces  []DataWorkspace
	Issues      []DataIssue
}

// DataMade is who made something and when, and the workspace whose agent
// did, 0 for a person.
type DataMade struct {
	By          int64
	WorkspaceID int64
	At          time.Time
}

// DataWorkspace is Owner's workspace WorkspaceID, working on a project since At.
type DataWorkspace struct {
	ID          int64
	WorkspaceID int64
	Owner       int64
	At          time.Time
}

type DataMilestone struct {
	ID          int64
	Name        string
	Description string
	TargetDate  Day
	SortOrder   float64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// DataLink is a link of a project's or an issue's: to a Pano doc, or a URL,
// Own when that is one of the server that exported it.
type DataLink struct {
	ID    int64
	DocID int64
	URL   string
	Own   bool
	Title string
	// Auto is a link found in a message of the task FromTaskID.
	Auto       bool
	FromTaskID int64
	SortOrder  float64
	Made       DataMade
	RemovedAt  *time.Time
}

type DataIssue struct {
	ID          int64
	ProjectID   int64
	Number      int64
	MilestoneID int64
	ParentID    int64
	Title       string
	Description string
	Status      string
	// HeldOver is the status its tasks have, under one set by hand.
	HeldOver    string
	Priority    string
	SortOrder   float64
	DueDate     Day
	StartedAt   *time.Time
	CompletedAt *time.Time
	Assignee    int64
	Worker      int64
	Made        DataMade
	UpdatedAt   time.Time
	// DoneTasks are its completed tasks that are not in Tasks, as they expired.
	DoneTasks int64
	Tasks     []DataTask
	Links     []DataLink
	BlockedBy []DataBlocker
	History   []DataActivity
}

// DataTask is Owner's task on an issue, the oldest first.
type DataTask struct {
	ID          int64
	Owner       int64
	WorkspaceID int64
	Done        bool
	CreatedAt   time.Time
}

// DataBlocker is an issue another waits on.
type DataBlocker struct {
	IssueID int64
	Made    DataMade
}

// DataActivity is a line of an issue's history. From and To are a status's
// or a priority's number, somebody or an id of the file, by Action.
type DataActivity struct {
	Action   IssueAction
	Made     DataMade
	From, To int64
}

// TeamDataImport is Projects' part of a team's file, to bring into the team
// TeamID by the account AccountID, the session's.
type TeamDataImport struct {
	AccountID int64
	TeamID    int64
	// FileTeamID is the team's id in the file.
	FileTeamID int64
	// Me is who the account is in the file, 0 for nobody.
	Me   int64
	Data TeamData
	// Linked are the accounts of those of the file who are linked, by their ids
	// there.
	Linked map[int64]int64
	// Workspaces are the account's by the ids the file gives them.
	Workspaces map[int64]int64
	// SharedWorkspaces are those of the account's whose tasks the team sees
	// after the import, and SharedDocs its Pano docs, by their ids here.
	SharedWorkspaces, SharedDocs map[int64]bool
}

// TeamDataImported is how much an import brought in.
type TeamDataImported struct {
	Projects, Issues int
	// Work is what came in of others, by their id in the file, but for those who
	// are linked.
	Work map[int64]ImportedWork
}

// ImportedWork is how much of an import is somebody's: the issues they made, what
// the history says they did, and the projects they led and issues they were to do.
type ImportedWork struct {
	Issues, Entries, Chosen int
}
