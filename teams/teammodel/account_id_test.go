// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammodel

import (
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
)

// Every column that names an account moves when the account's id is reset
// (teamrepo.MoveAccountID): a new id or text fails here until it is called
// ...UserID or ...By, and so moves, or says what it holds. A new account in
// a unique index needs rows that say the same of the same person, as these
// do: of two that become one, the older stays.
func TestEveryAccountColumnMoves(t *testing.T) {
	for _, problem := range accountidtest.Problems(Models(), accountidtest.Columns{
		Accounts: []string{
			"addon_teams_workspace_git_syncs.user_id",
			"addon_teams_members.user_id",
			"addon_teams_invitations.invited_by",
			"addon_teams_invitations.accepted_by",
			"addon_teams_workspace_shares.user_id",
			"addon_teams_skill_choices.user_id",
			"addon_teams_pano_doc_shares.user_id",
			"addon_teams_management_activities.actor_user_id",
			"addon_teams_management_activities.target_user_id",
			"addon_teams_memory_exclusions.user_id",
			"addon_teams_memory_exclusions.excluded_user_id",
			"addon_teams_imported_workspaces.user_id",
			"addon_teams_imported_members.user_id",
			"addon_teams_imported_members.matched_user_id",
			"addon_teams_imported_members.imported_by",
		},
		Unique: []string{
			"addon_teams_members.user_id",
			"addon_teams_memory_exclusions.user_id",
			"addon_teams_memory_exclusions.excluded_user_id",
			"addon_teams_imported_workspaces.user_id",
		},
		Others: map[string]string{
			"addon_teams_workspace_git_syncs.id":                    "its own id",
			"addon_teams_workspace_git_syncs.team_id":               "a team",
			"addon_teams_workspace_git_syncs.team_workspace_id":     "a team workspace",
			"addon_teams_workspace_git_syncs.provider":              "github or gitlab",
			"addon_teams_workspace_git_syncs.repo":                  "a repository",
			"addon_teams_workspace_git_syncs.branch":                "a branch",
			"addon_teams_workspace_git_syncs.digest":                "a fingerprint of the files pushed",
			"addon_teams_workspace_git_syncs.last_commit":           "a commit",
			"addon_teams_workspace_git_syncs.last_url":              "a link to it",
			"addon_teams_workspace_git_syncs.last_error":            "why the push failed",
			"addon_teams_teams.id":                                  "its own id",
			"addon_teams_teams.name":                                "a name",
			"addon_teams_teams.version":                             "a count",
			"addon_teams_members.id":                                "its own id",
			"addon_teams_members.team_id":                           "a team",
			"addon_teams_invitations.id":                            "its own id",
			"addon_teams_invitations.team_id":                       "a team",
			"addon_teams_invitations.email":                         "an address",
			"addon_teams_invitations.token_hash":                    "a hash",
			"addon_teams_invitation_emails.email_hash":              "a hash",
			"addon_teams_invitation_emails.sends":                   "a count",
			"addon_teams_workspace_shares.id":                       "its own id",
			"addon_teams_workspace_shares.team_id":                  "a team",
			"addon_teams_workspace_shares.workspace_id":             "a workspace",
			"addon_teams_workspace_shares.team_workspace_id":        "a team workspace",
			"addon_teams_workspaces.id":                             "its own id",
			"addon_teams_workspaces.team_id":                        "a team",
			"addon_teams_workspaces.name":                           "a name",
			"addon_teams_workspaces.name_key":                       "a name",
			"addon_teams_workspaces.version":                        "a count",
			"addon_teams_workspaces.mission":                        "a person's words",
			"addon_teams_workspaces.self_learning_loop_note":        "a person's words",
			"addon_teams_skill_choices.id":                          "its own id",
			"addon_teams_skill_choices.skill_id":                    "a team skill",
			"addon_teams_skill_choices.workspace_id":                "a workspace",
			"addon_teams_skills.id":                                 "its own id",
			"addon_teams_skills.team_workspace_id":                  "a team workspace",
			"addon_teams_skills.name":                               "a name",
			"addon_teams_skills.description":                        "a person's words",
			"addon_teams_skills.source_type":                        "github or gitlab",
			"addon_teams_skills.source_repo":                        "a repository",
			"addon_teams_skills.source_ref":                         "a branch",
			"addon_teams_skills.source_commit":                      "a commit",
			"addon_teams_skills.source_path":                        "a folder",
			"addon_teams_skill_files.id":                            "its own id",
			"addon_teams_skill_files.skill_id":                      "a team skill",
			"addon_teams_skill_files.path":                          "a path",
			"addon_teams_skill_files.sha256":                        "a hash",
			"addon_teams_skill_files.storage_id":                    "a key by team workspace and skill",
			"addon_teams_skill_files.version":                       "a count",
			"addon_teams_pano_doc_shares.id":                        "its own id",
			"addon_teams_pano_doc_shares.team_id":                   "a team",
			"addon_teams_pano_doc_shares.doc_id":                    "a Pano doc",
			"addon_teams_management_activities.id":                  "its own id",
			"addon_teams_management_activities.team_id":             "a team",
			"addon_teams_management_activities.action":              "what was done",
			"addon_teams_management_activities.target_email":        "an address",
			"addon_teams_management_activities.target_workspace_id": "a workspace",
			"addon_teams_management_activities.details":             "names, never an id",
			"addon_teams_memory_exclusions.workspace_id":            "a workspace",
			"addon_teams_starts.id":                                 "always 1",
			"addon_teams_deleted_files.storage_id":                  "a key by team workspace and skill",
			"addon_teams_organization_teams.organization_id":        "an organization, or the account that is in none, which teamrepo moves",
			"addon_teams_organization_teams.file_team_id":           "a team of another server's",
			"addon_teams_organization_teams.team_id":                "a team",
			"addon_teams_imported_rows.team_id":                     "a team",
			"addon_teams_imported_rows.file_id":                     "an id of another server's",
			"addon_teams_imported_rows.row_id":                      "a team workspace, or a skill of one",
			"addon_teams_imported_members.id":                       "its own id",
			"addon_teams_imported_members.team_id":                  "a team",
			"addon_teams_imported_members.file_id":                  "an id of another server's",
			"addon_teams_imported_members.name":                     "a name",
			"addon_teams_imported_members.email":                    "an address",
			"addon_teams_imported_members.job_id":                   "an import",
			"addon_teams_imported_workspaces.file_workspace_id":     "a workspace of another server's",
			"addon_teams_imported_workspaces.workspace_id":          "a workspace",
		},
	}) {
		t.Error(problem)
	}
}
