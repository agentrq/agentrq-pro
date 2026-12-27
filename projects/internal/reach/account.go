// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package reach is the controller of what an agent's call on the project and
// issue tools reaches: which team an account's call means, which projects and
// issues a workspace's call may read and change, and what is refused. The
// changes themselves are the project and issue controllers'.
package reach

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// AccountRepository is where the account's teams are read.
type AccountRepository interface {
	ListUserTeams(ctx context.Context, userID int64) ([]projectmodel.TeamRow, error)
}

// AccountProjects are the project controller's methods the account's calls
// are reached through.
type AccountProjects interface {
	SearchProjects(ctx context.Context, req projectentity.SearchProjectsRequest) (projectentity.ProjectPage, error)
	GetProject(ctx context.Context, ref projectentity.ProjectRef) (projectentity.ProjectDetail, error)
	CreateProject(ctx context.Context, req projectentity.CreateProjectRequest) (projectentity.ProjectDetail, error)
}

// AccountIssues are the issue controller's methods the account's calls are
// reached through.
type AccountIssues interface {
	SearchIssues(ctx context.Context, req projectentity.SearchIssuesRequest) (projectentity.IssuePage, error)
	GetIssue(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueDetail, error)
}

// Account is the controller of the calls on the account's server. It reaches
// every project of the person's teams, as the pages do: the project and
// issue controllers check membership on every call, so it only works out
// which team a call means.
type Account struct {
	projects AccountProjects
	issues   AccountIssues
	repo     AccountRepository
}

// NewAccount makes the controller of the account's calls.
func NewAccount(projects AccountProjects, issues AccountIssues, repo AccountRepository) *Account {
	return &Account{projects: projects, issues: issues, repo: repo}
}

func (a *Account) teams(ctx context.Context, userID int64) ([]projectentity.UserTeam, error) {
	return userTeams(ctx, a.repo, userID)
}

func userTeams(ctx context.Context, repo AccountRepository, userID int64) ([]projectentity.UserTeam, error) {
	rows, err := repo.ListUserTeams(ctx, userID)
	if err != nil {
		return nil, err
	}
	teams := make([]projectentity.UserTeam, len(rows))
	for i, r := range rows {
		teams[i] = projectmapper.FromTeamRowModelToUserTeamEntity(r)
	}
	return teams, nil
}

// Team is the team a call works in: the one it names, else, named 0, the
// account's only team. An account in more than one team must name one, and
// is told which it has.
func (a *Account) Team(ctx context.Context, userID, named int64) (int64, error) {
	if named != 0 {
		return named, nil
	}
	teams, err := a.teams(ctx, userID)
	if err != nil {
		return 0, err
	}
	switch len(teams) {
	case 0:
		return 0, ErrNoTeam
	case 1:
		return teams[0].ID, nil
	}
	return 0, fmt.Errorf("this account is in %d teams: send teamId, one of %s", len(teams), teamNames(teams))
}

// teamNames names teams for a refusal: each name with its id.
func teamNames(teams []projectentity.UserTeam) string {
	names := make([]string, len(teams))
	for i, t := range teams {
		names[i] = fmt.Sprintf("%s (%s)", t.Name, monoflake.ID(t.ID).String())
	}
	return strings.Join(names, ", ")
}

// keyTeam is the one team of the account's whose issue key is key, for an
// identifier sent without a team. Two teams can use one key: then the call
// is refused, naming both, so that the caller says which.
func (a *Account) keyTeam(ctx context.Context, userID int64, key string) (int64, error) {
	teams, err := a.teams(ctx, userID)
	if err != nil {
		return 0, err
	}
	with := slices.DeleteFunc(teams, func(t projectentity.UserTeam) bool { return t.IssueKey != key })
	switch len(with) {
	case 0:
		return 0, projectentity.ErrNotFound
	case 1:
		return with[0].ID, nil
	}
	return 0, fmt.Errorf("the key %s is used by more than one of this account's teams, %s: send teamId with it, or the issue's id", key, teamNames(with))
}

// SearchProjects is a team's projects; archived ones are never listed to an
// agent.
func (a *Account) SearchProjects(ctx context.Context, req projectentity.SearchProjectsRequest) (projectentity.ProjectPage, error) {
	if slices.Contains(req.Statuses, projectentity.ProjectStatusArchived) {
		return projectentity.ProjectPage{}, ErrArchivedSearch
	}
	return a.projects.SearchProjects(ctx, req)
}

// SearchTeam is the team an issue search looks in: the one named, else the
// team using key, the key of the identifier searched for, else the
// account's only team. none is no team using the key: there is nothing to
// find.
func (a *Account) SearchTeam(ctx context.Context, userID, named int64, key string) (team int64, none bool, err error) {
	if named != 0 || key == "" {
		team, err = a.Team(ctx, userID, named)
		return team, false, err
	}
	team, err = a.keyTeam(ctx, userID, key)
	if errors.Is(err, projectentity.ErrNotFound) {
		return 0, true, nil
	}
	return team, false, err
}

// SearchIssues is a search of a team's issues. The repository leaves
// archived projects out unless the search names one; an agent is never
// listed one.
func (a *Account) SearchIssues(ctx context.Context, req projectentity.SearchIssuesRequest) (projectentity.IssuePage, error) {
	if req.ProjectID != 0 {
		d, err := a.projects.GetProject(ctx, projectentity.ProjectRef{UserID: req.UserID, TeamID: req.TeamID, ProjectID: req.ProjectID})
		if err != nil {
			return projectentity.IssuePage{}, err
		}
		if err := searchable(d.Project); err != nil {
			return projectentity.IssuePage{}, err
		}
	}
	return a.issues.SearchIssues(ctx, req)
}

// searchable refuses a search of an archived project's issues, which the
// repository lists when a search names the project.
func searchable(p projectentity.Project) error {
	if p.Status == projectentity.ProjectStatusArchived {
		return ErrArchivedIssues
	}
	return nil
}

// CreateProject creates a project in req's team.
func (a *Account) CreateProject(ctx context.Context, req projectentity.CreateProjectRequest) (projectentity.ProjectDetail, error) {
	d, err := a.projects.CreateProject(ctx, req)
	if err != nil {
		return projectentity.ProjectDetail{}, keyHint(ctx, a.repo, req.UserID, req.TeamID, err)
	}
	return d, nil
}

// keyHint adds to a refusal to create a team's project what its first one
// needs while the team has no issue key. Any other refusal is answered as
// it is.
func keyHint(ctx context.Context, repo AccountRepository, userID, teamID int64, err error) error {
	teams, lerr := userTeams(ctx, repo, userID)
	if lerr != nil {
		return err
	}
	for _, t := range teams {
		if t.ID == teamID && t.IssueKey == "" {
			return fmt.Errorf("%w. The team has no issue key yet: send issueKey, 3 capital letters set once for good", err)
		}
	}
	return err
}

// IssueTeam is ref in the team a call names, named 0 for none: an identifier
// without one is in the team using its key.
func (a *Account) IssueTeam(ctx context.Context, ref projectentity.IssueRef, named int64) (projectentity.IssueRef, error) {
	var err error
	if ref.Key != "" && named == 0 {
		ref.TeamID, err = a.keyTeam(ctx, ref.UserID, ref.Key)
	} else {
		ref.TeamID, err = a.Team(ctx, ref.UserID, named)
	}
	return ref, err
}

// IssueID is ref as a write names it, by id: an identifier is read first,
// since a write names the row it changes.
func (a *Account) IssueID(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueRef, error) {
	if ref.IssueID != 0 {
		return ref, nil
	}
	d, err := a.issues.GetIssue(ctx, ref)
	if err != nil {
		return projectentity.IssueRef{}, err
	}
	return projectentity.IssueRef{UserID: ref.UserID, TeamID: ref.TeamID, IssueID: d.Issue.ID}, nil
}
