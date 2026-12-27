// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectentity

// UserTeam is a team the account is in, with its issue key, "" while it has
// none.
type UserTeam struct {
	ID             int64
	Name, IssueKey string
}

// SharedTeam is a team a workspace is shared with, and whether its tasks
// are held back from it.
type SharedTeam struct {
	ID        int64
	Name      string
	HideTasks bool
}

// AgentCall is a call an agent makes on its workspace's server: the
// workspace's owner, the workspace, the one whose content it works on (a
// fork's parent) and the task the agent is in, 0 for none.
type AgentCall struct {
	UserID      int64
	WorkspaceID int64
	ContentID   int64
	TaskID      int64
}

// SearchScope is where a workspace's issue search looks. TeamID 0 is
// nowhere: no project has the identifier searched for. ProjectIDs are the
// projects searched when the call names none.
type SearchScope struct {
	TeamID     int64
	ProjectIDs []int64
}
