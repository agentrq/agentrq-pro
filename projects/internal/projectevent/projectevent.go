// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projectevent names the changes to a team's projects and issues:
// each is counted, as the add-on's telemetry, and told to the team's open
// pages.
package projectevent

import (
	"context"

	"github.com/agentrq/agentrq/backend/addon"
)

// Action is a change, by its telemetry name, which the open pages are sent
// as the payload's action too. A name is stored: never rename one.
type Action string

const (
	ActionProjectCreate          Action = "project_create"
	ActionProjectUpdate          Action = "project_update"
	ActionProjectDelete          Action = "project_delete"
	ActionProjectMilestoneCreate Action = "project_milestone_create"
	ActionProjectMilestoneUpdate Action = "project_milestone_update"
	ActionProjectMilestoneDelete Action = "project_milestone_delete"
	ActionProjectLinkAdd         Action = "project_link_add"
	ActionProjectLinkRemove      Action = "project_link_remove"
	ActionProjectWorkspaceAdd    Action = "project_workspace_add"
	ActionProjectWorkspaceRemove Action = "project_workspace_remove"
	ActionTeamIssueKeySet        Action = "team_issue_key_set"
	ActionIssueCreate            Action = "issue_create"
	ActionIssueUpdate            Action = "issue_update"
	ActionIssueDelete            Action = "issue_delete"
	ActionIssueWorkOn            Action = "issue_work_on"
	ActionIssueTaskUnlink        Action = "issue_task_unlink"
	ActionIssueLinkAdd           Action = "issue_link_add"
	ActionIssueLinkRemove        Action = "issue_link_remove"
	ActionIssueLinkCopy          Action = "issue_link_copy"
	ActionIssueTriggered         Action = "issue_triggered"
	ActionIssueBlockerAdd        Action = "issue_blocker_add"
	ActionIssueBlockerRemove     Action = "issue_blocker_remove"

	// ActionIssueSync is an issue worked out again on the way of another
	// change, and ActionProjectPartsDrop a change that may have taken parts
	// off a team's projects: both only tell the open pages, never counted.
	ActionIssueSync        Action = "issue_sync"
	ActionProjectPartsDrop Action = "project_parts_drop"
)

func (a Action) String() string { return string(a) }

// counted are the actions counted, in the order the telemetry lists them.
var counted = []Action{
	ActionProjectCreate, ActionProjectUpdate, ActionProjectDelete,
	ActionProjectMilestoneCreate, ActionProjectMilestoneUpdate, ActionProjectMilestoneDelete,
	ActionProjectLinkAdd, ActionProjectLinkRemove, ActionProjectWorkspaceAdd, ActionProjectWorkspaceRemove,
	ActionTeamIssueKeySet, ActionIssueCreate, ActionIssueUpdate, ActionIssueDelete, ActionIssueWorkOn,
	ActionIssueTaskUnlink, ActionIssueLinkAdd, ActionIssueLinkRemove, ActionIssueLinkCopy, ActionIssueTriggered,
	ActionIssueBlockerAdd, ActionIssueBlockerRemove,
}

// Counted reports whether the action is counted.
func (a Action) Counted() bool {
	for _, c := range counted {
		if c == a {
			return true
		}
	}
	return false
}

// Telemetry are the actions the add-on counts.
func Telemetry() []addon.TelemetryAction {
	out := make([]addon.TelemetryAction, len(counted))
	for i, a := range counted {
		out[i] = addon.TelemetryAction{Name: string(a)}
	}
	return out
}

// Resource is what a change is to.
type Resource uint8

const (
	ResourceTeam Resource = iota + 1
	ResourceTeamProject
	ResourceTeamIssue
)

// Actors of a change.
const (
	ActorHuman = "human"
	ActorAgent = "agent"
)

// Event is one change: Action, by UserID, to the team's resource
// ResourceID (0 for none), from WorkspaceID when a workspace made it.
type Event struct {
	Action      Action
	UserID      int64
	WorkspaceID int64
	TeamID      int64
	Resource    Resource
	ResourceID  int64
	// Actor is human or agent.
	Actor string
	// ProjectID, EventID and EventTriggerID name, for an issue a trigger
	// made, the project, the event and the trigger, so its audit line
	// follows from the trigger's firing; zero otherwise.
	ProjectID, EventID, EventTriggerID int64
}

// Publisher counts a change and tells the team's open pages of it.
type Publisher interface {
	Publish(ctx context.Context, e Event)
}

// ActorOf is who makes the change ctx carries: an agent over MCP or named,
// else a person.
func ActorOf(c addon.Caller) string {
	if c.FromAgent() {
		return ActorAgent
	}
	return ActorHuman
}
