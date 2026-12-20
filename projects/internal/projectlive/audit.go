// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectlive

import (
	"context"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq/backend/audit"
)

// auditActions name each counted change, every write the add-on makes, in
// AgentRQ's audit trail. A counted action missing here fails a test.
var auditActions = map[projectevent.Action]audit.Action{
	projectevent.ActionProjectCreate:          "project.create",
	projectevent.ActionProjectUpdate:          "project.update",
	projectevent.ActionProjectDelete:          "project.delete",
	projectevent.ActionProjectMilestoneCreate: "project_milestone.create",
	projectevent.ActionProjectMilestoneUpdate: "project_milestone.update",
	projectevent.ActionProjectMilestoneDelete: "project_milestone.delete",
	projectevent.ActionProjectLinkAdd:         "project_link.add",
	projectevent.ActionProjectLinkRemove:      "project_link.remove",
	projectevent.ActionProjectWorkspaceAdd:    "project_workspace.add",
	projectevent.ActionProjectWorkspaceRemove: "project_workspace.remove",
	projectevent.ActionTeamIssueKeySet:        "team.issue_key_update",
	projectevent.ActionIssueCreate:            "issue.create",
	projectevent.ActionIssueUpdate:            "issue.update",
	projectevent.ActionIssueDelete:            "issue.delete",
	projectevent.ActionIssueWorkOn:            "issue.work_on",
	projectevent.ActionIssueTaskUnlink:        "issue.task_unlink",
	projectevent.ActionIssueLinkAdd:           "issue_link.add",
	projectevent.ActionIssueLinkRemove:        "issue_link.remove",
	projectevent.ActionIssueLinkCopy:          "issue_link.copy",
	projectevent.ActionIssueTriggered:         "issue.trigger_create",
	projectevent.ActionIssueBlockerAdd:        "issue_blocker.add",
	projectevent.ActionIssueBlockerRemove:     "issue_blocker.remove",
}

// auditChange writes the audit line of a write: by the client ctx carries
// (the person, the agent, or the event that fired a trigger), or, with none,
// the server's own work for the account the change is under.
func auditChange(ctx context.Context, ev projectevent.Event) {
	e := audit.SuccessFromContext(ctx, auditActions[ev.Action]).Str("team_id", monoflake.ID(ev.TeamID).String())
	if _, ok := audit.ClientFromContext(ctx); !ok {
		e = e.Str("user_id", monoflake.ID(ev.UserID).String())
	}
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
	e.Msg("project change")
}
