// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectentity

import (
	"time"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq/backend/addon"
)

// ErrNotFound is a team, project or issue the caller cannot see, or that is
// not there: never told apart, so a stranger learns nothing.
var ErrNotFound = addon.ErrNotFound

// TeamErrorKind says how a request was refused.
type TeamErrorKind int

const (
	// TeamInvalid is a bad value, such as an empty name.
	TeamInvalid TeamErrorKind = iota
	// TeamConflict is a change the current state refuses.
	TeamConflict
	// TeamThrottled is a cap or a rate reached.
	TeamThrottled
)

// TeamError is a refused request, with a message for the person.
type TeamError struct {
	Kind    TeamErrorKind
	Message string
}

func (e *TeamError) Error() string { return e.Message }

// TeamVersionError is a change made from a version another change has
// replaced; Version is the one now.
type TeamVersionError struct {
	Version int64
	// Of is what changed: a team when empty, or a project, a milestone or
	// an issue.
	Of string
}

func (e *TeamVersionError) Error() string {
	of := e.Of
	if of == "" {
		of = "team"
	}
	return "someone changed this " + of + ": reload it and try again"
}

// Person is the member, for people.Users to name where they are.
func (o *TeamOwner) Person() people.Person {
	return people.Person{ID: o.UserID, Name: &o.Name, Picture: &o.Picture}
}

// TeamOwner is a member as a team shows them.
type TeamOwner struct {
	UserID  int64
	Name    string
	Picture string
}

// TeamWorkspace is a workspace as a team sees it: its own name, the name it
// is shared under, and its owner.
type TeamWorkspace struct {
	ID              int64
	Name            string
	ForkOfID        int64
	SharedName      string
	OwnerID         int64
	OwnerName       string
	OwnerPicture    string
	TeamWorkspaceID int64
}

// Task is a task a work on an issue created, as AgentRQ gave it.
type Task struct {
	ID          int64
	UserID      int64
	WorkspaceID int64
	Title       string
	Status      string
	Assignee    string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TaskChoices are the New Task form's choices a work on an issue passes on.
type TaskChoices struct {
	Assignee         string
	AllowAllCommands bool
	ClearContext     bool
	ChosenAgent      string
	ChosenModel      string
	ChosenEffort     string
}

// Team is a team of the caller's, with its issue key, "" until set.
type Team struct {
	ID       int64
	Name     string
	IssueKey string
}

// WorkspaceShare is a team a workspace is shared with, its tasks visible
// or not.
type WorkspaceShare struct {
	TeamID   int64
	TeamName string
	Tasks    bool
}
