// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectlive

import (
	"context"

	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq/backend/audit"
)

// auditActions are the changes that go in AgentRQ's audit trail: which
// workspaces' agents work a project's issues, which is access. Projects,
// milestones, issues and their links are work, and the audit trail records
// what changes how the system behaves or protects its users, never the work.
var auditActions = map[projectevent.Action]audit.Action{
	projectevent.ActionProjectWorkspaceAdd:    "team.project.workspace.add",
	projectevent.ActionProjectWorkspaceRemove: "team.project.workspace.remove",
}

// triggeredAction names an issue an event's trigger made on its ordinary
// log line: not an audit line, but the last step a delivery is traced by.
const triggeredAction = "issue.trigger_create"

// auditChange writes the audit line of a change that has one: by the client
// ctx carries (the person, or the agent), or, with none, the server's own
// work for the account the change is under. An issue a trigger made gets an
// ordinary line with the same ids instead.
func auditChange(ctx context.Context, ev projectevent.Event) {
	if a, ok := auditActions[ev.Action]; ok {
		e := audit.SuccessFromContext(ctx, a)
		if _, ok := audit.ClientFromContext(ctx); !ok {
			e = e.Str("user_id", monoflake.ID(ev.UserID).String())
		}
		changeFields(e, ev).Msg("project change")
		return
	}
	if ev.Action == projectevent.ActionIssueTriggered {
		e := zlog.Debug().Str("action", triggeredAction).Str("user_id", monoflake.ID(ev.UserID).String())
		changeFields(e, ev).Msg("issue created by a trigger")
	}
}

// changeFields are the ids a change's line names, to join it to the lines
// before it.
func changeFields(e *zerolog.Event, ev projectevent.Event) *zerolog.Event {
	e = e.Str("team_id", monoflake.ID(ev.TeamID).String())
	switch ev.Resource {
	case projectevent.ResourceTeamProject:
		e = e.Str("project_id", monoflake.ID(ev.ResourceID).String())
	case projectevent.ResourceTeamIssue:
		e = e.Str("issue_id", monoflake.ID(ev.ResourceID).String())
	}
	if ev.WorkspaceID != 0 {
		e = e.Str("workspace_id", monoflake.ID(ev.WorkspaceID).String())
	}
	if ev.EventTriggerID != 0 {
		e = e.Str("project_id", monoflake.ID(ev.ProjectID).String()).Str("event_id", monoflake.ID(ev.EventID).String()).
			Str("event_trigger_id", monoflake.ID(ev.EventTriggerID).String())
	}
	return e
}
