// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectentity

import "time"

// AccountData is the Projects section of an account's data export.
type AccountData struct {
	// People are the others whose work is in it, by name alone.
	People   []string
	Teams    []AccountTeam
	Triggers []AccountTrigger
}

// PersonRef is somebody in AccountData: nobody, the account itself, or, from
// 1, one of its People in their order.
type PersonRef int

const (
	RefNobody  PersonRef = 0
	RefAccount PersonRef = -1
)

type AccountTeam struct {
	ID         int64
	Key        string
	LastNumber int64
	Projects   []AccountProject
}

type AccountProject struct {
	ID          int64
	Name        string
	Summary     string
	Description string
	Icon        string
	Color       string
	Status      string
	Priority    string
	Lead        PersonRef
	StartDate   Day
	TargetDate  Day
	SortOrder   float64
	Made        AccountMade
	UpdatedAt   time.Time
	Milestones  []AccountMilestone
	Links       []AccountLink
	// Workspaces are the account's own that work on it, and OtherWorkspaces
	// how many of others do.
	Workspaces      []AccountWorkspace
	OtherWorkspaces int
	Issues          []AccountIssue
}

// AccountMade is who made something and when, and the workspace whose agent
// did, 0 for a person.
type AccountMade struct {
	By          PersonRef
	WorkspaceID int64
	At          time.Time
}

// AccountWorkspace is a workspace working on a project since At.
type AccountWorkspace struct {
	ID int64
	At time.Time
}

type AccountMilestone struct {
	ID          int64
	Name        string
	Description string
	TargetDate  Day
	SortOrder   float64
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// AccountLink is a link of a project's or an issue's: to a Pano doc, or a URL,
// Own when that is one of the server that exported it.
type AccountLink struct {
	ID    int64
	DocID int64
	URL   string
	Own   bool
	Title string
	// Auto is a link found in a message of the task FromTaskID.
	Auto       bool
	FromTaskID int64
	SortOrder  float64
	Made       AccountMade
	RemovedAt  *time.Time
}

type AccountIssue struct {
	ID          int64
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
	Assignee    PersonRef
	Worker      PersonRef
	Made        AccountMade
	UpdatedAt   time.Time
	// DoneTasks are its completed tasks that are not in Tasks: expired ones,
	// and those of others.
	DoneTasks int64
	Tasks     []AccountIssueTask
	Links     []AccountLink
	BlockedBy []AccountBlocker
	History   []AccountActivity
}

// AccountIssueTask is a task of the account's own on an issue, the oldest
// first.
type AccountIssueTask struct {
	ID          int64
	WorkspaceID int64
	Done        bool
	CreatedAt   time.Time
}

// AccountBlocker is an issue another waits on.
type AccountBlocker struct {
	IssueID int64
	Made    AccountMade
}

// AccountActivity is a line of an issue's history. From and To are a status's
// or a priority's number, a PersonRef or an id of the file, by Action.
type AccountActivity struct {
	Action   IssueAction
	Made     AccountMade
	From, To int64
}

// AccountTrigger creates an issue in a project when an event is published.
type AccountTrigger struct {
	ID        int64
	EventID   int64
	ProjectID int64
	Title     string
	Body      string
	CreatedAt time.Time
}

// AccountDataImport is a section to bring into the account AccountID, the
// session's.
type AccountDataImport struct {
	AccountID int64
	Data      AccountData
	Cutoff    time.Time
	// Workspaces are the account's by the ids the file gives them. Team is
	// what a team of the file is here, and HasTask whether the account has a
	// task, now or once the import is done.
	Workspaces map[int64]int64
	Team       func(id int64) (int64, bool)
	HasTask    func(id int64) bool
}
