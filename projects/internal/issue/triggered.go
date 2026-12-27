// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// Triggers is what the event consumer and the event's page ask of issues:
// creating one for a trigger into a project, and listing an event's.
type Triggers interface {
	// CreateTriggeredIssue creates the issue, in notstarted, outside the
	// account's creation limit (a limited consumer would drop issues
	// without a word) but inside the project's issue cap. A project that is
	// archived, gone, or whose team the owner left is refused as
	// CreateIssue refuses it.
	CreateTriggeredIssue(ctx context.Context, req projectentity.TriggeredIssueRequest) (projectentity.Issue, error)
	// ListEventIssues is the issues an event's triggers created, newest
	// first, in the teams the user is in.
	ListEventIssues(ctx context.Context, userID, eventID int64) ([]projectentity.Issue, error)
}

// TriggerRepository is what checking and firing a trigger read and write.
type TriggerRepository interface {
	// TriggerProject is the project a trigger makes its issues in: its id,
	// team and status.
	TriggerProject(ctx context.Context, projectID int64) (projectmodel.Project, error)
	GetTeamMember(ctx context.Context, teamID, userID int64) (teammodel.TeamMember, error)
	DeleteTrigger(ctx context.Context, triggerID int64) error
}

// ErrTriggerArchived refuses a trigger into an archived project.
var ErrTriggerArchived = &projectentity.TeamError{Kind: projectentity.TeamConflict, Message: "the project is archived: unarchive it first"}

// CheckTrigger refuses a trigger into a project unless its owner is in the
// project's team (not found) and the project is not archived. AgentRQ saves
// it after, in a change of its own: one whose project goes meanwhile is
// deleted when it fires.
func CheckTrigger(ctx context.Context, repo TriggerRepository, userID, projectID int64) error {
	row, err := repo.TriggerProject(ctx, projectID)
	if err != nil {
		return err
	}
	p := projectmapper.FromTriggerProjectModelToEntity(row)
	if _, err := repo.GetTeamMember(ctx, p.TeamID, userID); err != nil {
		return err
	}
	if p.Status == projectentity.ProjectStatusArchived {
		return ErrTriggerArchived
	}
	return nil
}

// FireTrigger creates the issue a trigger asks for. A trigger whose project
// went, or whose owner left the team, since it was checked is deleted: it
// would fire into nothing from now on.
func FireTrigger(ctx context.Context, repo TriggerRepository, issues Triggers, req projectentity.TriggeredIssueRequest) error {
	_, err := issues.CreateTriggeredIssue(ctx, req)
	if errors.Is(err, projectentity.ErrNotFound) {
		return repo.DeleteTrigger(ctx, req.EventTriggerID)
	}
	return err
}

// cutDescription keeps a rendered description within an issue's limit,
// cutting it at a character and marking the cut: a trigger's payload is the
// sender's, and dropping the issue over its length would lose the event.
func cutDescription(s string) string {
	if len(s) <= maxDescription {
		return s
	}
	const mark = "…"
	i := maxDescription - len(mark)
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i] + mark
}

func (c *controller) CreateTriggeredIssue(ctx context.Context, req projectentity.TriggeredIssueRequest) (projectentity.Issue, error) {
	t, err := title(req.Title)
	if err != nil {
		return projectentity.Issue{}, err
	}
	now := c.now()
	iss := projectmodel.Issue{
		ID: c.nextID(), ProjectID: req.ProjectID, Title: t, TitleKey: strings.ToLower(t),
		Description: cutDescription(req.Description), Status: projectmodel.IssueStatusNotStarted,
		CreatorUserID: req.UserID, TriggerID: req.TriggerID, CreatedAt: now, UpdatedAt: now,
	}
	row, err := c.repo.CreateTriggeredIssue(ctx, iss, int64(c.caps.MaxIssuesPerProject))
	if err != nil {
		return projectentity.Issue{}, fromRepo(err, "")
	}
	// Sent as an agent's, as a triggered task's creation is: no one acted.
	c.events.Publish(ctx, projectevent.Event{
		Action: projectevent.ActionIssueTriggered, UserID: req.UserID, TeamID: row.TeamID, Resource: projectevent.ResourceTeamIssue,
		ResourceID: row.ID, Actor: projectevent.ActorAgent,
		ProjectID: req.ProjectID, EventID: req.TriggerID, EventTriggerID: req.EventTriggerID,
	})
	out := issueEntity(row)
	// The issue is stored: an error now would tell of a trigger that failed.
	_ = c.users.Name(ctx, ownPeople(&out))
	return out, nil
}

func (c *controller) ListEventIssues(ctx context.Context, userID, eventID int64) ([]projectentity.Issue, error) {
	rows, err := c.repo.ListEventIssues(ctx, userID, eventID)
	if err != nil {
		return nil, err
	}
	out := make([]projectentity.Issue, len(rows))
	for i, r := range rows {
		out[i] = issueEntity(r)
	}
	return out, c.users.Name(ctx, issuePeople(out))
}
