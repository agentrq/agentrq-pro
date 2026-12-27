// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package reach

type err string

func (e err) Error() string { return string(e) }

// The refusals an agent is told, in its own words.
const (
	// ErrNoTeam is an account in no team.
	ErrNoTeam err = "this account is in no team: projects and issues belong to a team, which a person creates on the Teams page"
	// ErrArchivedSearch is a search for archived projects.
	ErrArchivedSearch err = "search never lists archived projects: get one by its id"
	// ErrArchivedIssues is a search of an archived project's issues.
	ErrArchivedIssues err = "search never lists the issues of an archived project: get one by its id or identifier"
	// ErrNoProjects is a workspace on no project and shared with no team.
	ErrNoProjects err = "this workspace is on no project and shared with no team: share it with a team, with its tasks visible, from its settings; then create a project here, or add it from a project's page"
	// ErrNoProject is a workspace on no project yet.
	ErrNoProject err = "this workspace is on no project: create one with project create, or ask for it to be added from a project's page"
	// ErrArchiving is an agent archiving a project.
	ErrArchiving err = "archiving a project is left to people, on its page, as deleting is: set another status"
	// ErrArchived is a change to an archived project, which would bring it
	// back or work on it under the people who put it away.
	ErrArchived err = "this project is archived: changing it, or bringing it back, is left to people, on its page"
	// ErrNoTaskTeam is a project to be made by a workspace no team reads.
	ErrNoTaskTeam err = "this workspace is shared with no team with its tasks visible: share it from its settings first"
	// ErrNothingToSearch is a search by a workspace whose projects are all
	// archived.
	ErrNothingToSearch err = "every project of this workspace is archived: get an issue by its id or identifier"
	// ErrNowhereToFile is an issue to file for a workspace whose projects
	// are all archived.
	ErrNowhereToFile err = "every project of this workspace is archived: an issue goes in one that is not"
)
