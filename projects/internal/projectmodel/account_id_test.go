// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmodel

import (
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
)

// Every column that names an account moves when the account's id is reset
// (projectrepo.MoveAccountID): a new id or text fails here until it is
// called ...UserID or ...By, and so moves, or says what it holds.
func TestEveryAccountColumnMoves(t *testing.T) {
	for _, problem := range accountidtest.Problems(Models(), accountidtest.Columns{
		Accounts: []string{
			"addon_projects_projects.lead_user_id",
			"addon_projects_projects.created_by_user_id",
			"addon_projects_project_links.user_id",
			"addon_projects_project_workspaces.user_id",
			"addon_projects_issues.creator_user_id",
			"addon_projects_issues.assignee_user_id",
			"addon_projects_issues.worker_user_id",
			"addon_projects_issue_activities.actor_user_id",
			"addon_projects_issue_links.added_by_user_id",
			"addon_projects_issue_blockers.created_by_user_id",
			"addon_projects_imported_people.user_id",
		},
		Others: map[string]string{
			"addon_projects_projects.id":                            "its own id",
			"addon_projects_projects.team_id":                       "a team",
			"addon_projects_projects.name":                          "a name",
			"addon_projects_projects.name_key":                      "a name",
			"addon_projects_projects.summary":                       "a person's words",
			"addon_projects_projects.description":                   "a person's words",
			"addon_projects_projects.icon":                          "an icon",
			"addon_projects_projects.created_by_workspace_id":       "a workspace",
			"addon_projects_projects.version":                       "a count",
			"addon_projects_project_milestones.id":                  "its own id",
			"addon_projects_project_milestones.team_id":             "a team",
			"addon_projects_project_milestones.project_id":          "a project",
			"addon_projects_project_milestones.name":                "a name",
			"addon_projects_project_milestones.description":         "a person's words",
			"addon_projects_project_milestones.version":             "a count",
			"addon_projects_project_links.id":                       "its own id",
			"addon_projects_project_links.team_id":                  "a team",
			"addon_projects_project_links.project_id":               "a project",
			"addon_projects_project_links.url":                      "a link",
			"addon_projects_project_links.target_id":                "a Pano doc",
			"addon_projects_project_links.key_hash":                 "a hash",
			"addon_projects_project_links.title":                    "a title",
			"addon_projects_project_links.by_workspace_id":          "a workspace",
			"addon_projects_project_workspaces.id":                  "its own id",
			"addon_projects_project_workspaces.team_id":             "a team",
			"addon_projects_project_workspaces.project_id":          "a project",
			"addon_projects_project_workspaces.workspace_id":        "a workspace",
			"addon_projects_issues.id":                              "its own id",
			"addon_projects_issues.team_id":                         "a team",
			"addon_projects_issues.number":                          "a count",
			"addon_projects_issues.project_id":                      "a project",
			"addon_projects_issues.milestone_id":                    "a milestone",
			"addon_projects_issues.parent_id":                       "an issue",
			"addon_projects_issues.title":                           "a title",
			"addon_projects_issues.title_key":                       "a title",
			"addon_projects_issues.description":                     "a person's words",
			"addon_projects_issues.created_by_workspace_id":         "a workspace",
			"addon_projects_issues.trigger_id":                      "an event",
			"addon_projects_issues.task_id":                         "a task",
			"addon_projects_issues.agent_id":                        "an agent",
			"addon_projects_issues.version":                         "a count",
			"addon_projects_issues.expired_tasks":                   "a count",
			"addon_projects_issue_activities.id":                    "its own id",
			"addon_projects_issue_activities.team_id":               "a team",
			"addon_projects_issue_activities.issue_id":              "an issue",
			"addon_projects_issue_activities.by_workspace_id":       "a workspace",
			"addon_projects_issue_activities.agent_id":              "an agent",
			"addon_projects_issue_activities.from_value":            "an account under AccountActions, moved by projectrepo.MoveAccountID",
			"addon_projects_issue_activities.to_value":              "an account under AccountActions, moved by projectrepo.MoveAccountID",
			"addon_projects_issue_links.id":                         "its own id",
			"addon_projects_issue_links.team_id":                    "a team",
			"addon_projects_issue_links.issue_id":                   "an issue",
			"addon_projects_issue_links.url":                        "a link",
			"addon_projects_issue_links.target_id":                  "a task or a Pano doc",
			"addon_projects_issue_links.key_hash":                   "a hash",
			"addon_projects_issue_links.title":                      "a title",
			"addon_projects_issue_links.from_task_id":               "a task",
			"addon_projects_issue_links.by_workspace_id":            "a workspace",
			"addon_projects_issue_links.agent_id":                   "an agent",
			"addon_projects_issue_blockers.issue_id":                "an issue",
			"addon_projects_issue_blockers.blocker_id":              "an issue",
			"addon_projects_issue_blockers.team_id":                 "a team",
			"addon_projects_issue_blockers.created_by_workspace_id": "a workspace",
			"addon_projects_issue_tasks.task_id":                    "a task",
			"addon_projects_issue_tasks.issue_id":                   "an issue",
			"addon_projects_team_keys.team_id":                      "a team",
			"addon_projects_team_keys.issue_key":                    "three letters",
			"addon_projects_team_keys.last_number":                  "a count",
			"addon_projects_imported_rows.team_id":                  "a team",
			"addon_projects_imported_rows.file_id":                  "an id of another server's",
			"addon_projects_imported_rows.row_id":                   "a project, or a row of one",
			"addon_projects_imported_people.id":                     "its own id, which no account has",
			"addon_projects_imported_people.team_id":                "a team",
			"addon_projects_imported_people.file_id":                "an id of another server's",
			"addon_projects_imported_choices.row_id":                "a project or an issue",
			"addon_projects_imported_choices.team_id":               "a team",
			"addon_projects_imported_choices.file_id":               "an id of another server's",
			"addon_projects_imported_people.name":                   "a name",
		},
	}) {
		t.Error(problem)
	}
}

// What an action's from and to values are: an account's move with its id.
// A new action fails here until it says what they are.
func TestEveryActionSaysWhetherItsValuesAreAccounts(t *testing.T) {
	holds := map[IssueAction]string{
		IssueActionCreated: "nothing", IssueActionStatusChanged: "a status", IssueActionAssigneeChanged: "an account",
		IssueActionTaskLinked: "a task", IssueActionTaskUnlinked: "a task", IssueActionLinkAdded: "a link", IssueActionLinkRemoved: "a link",
		IssueActionPriorityChanged: "a priority", IssueActionProjectChanged: "a project", IssueActionMilestoneChanged: "a milestone",
		IssueActionParentChanged: "an issue", IssueActionEdited: "nothing", IssueActionBlockedByAdded: "an issue",
		IssueActionBlockedByRemoved: "an issue", IssueActionBlocksAdded: "an issue", IssueActionBlocksRemoved: "an issue",
	}
	for a := IssueActionCreated; a.String() != "unknown"; a++ {
		if holds[a] == "" {
			t.Errorf("%s does not say what its values are", a)
		}
		if moves := slices.Contains(AccountActions, a); moves != (holds[a] == "an account") {
			t.Errorf("%s holds %s, and moving with an account is %v", a, holds[a], moves)
		}
	}
}
