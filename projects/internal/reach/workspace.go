// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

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
	"github.com/agentrq/agentrq/backend/addon"
)

// WorkspaceRepository is where a workspace's teams, their keys and a task's
// issue are read.
type WorkspaceRepository interface {
	AccountRepository
	ListWorkspaceShares(ctx context.Context, userID, workspaceID int64) ([]projectmodel.ShareRow, error)
	// TaskIssue is the issue a task works on, 0 for none.
	TaskIssue(ctx context.Context, taskID int64) (int64, error)
}

// WorkspaceProjects are the project controller's methods a workspace's calls
// are reached through.
type WorkspaceProjects interface {
	WorkspaceProjects(ctx context.Context, userID, workspaceID int64, milestones bool) ([]projectentity.WorkspaceProject, error)
	CreateProject(ctx context.Context, req projectentity.CreateProjectRequest) (projectentity.ProjectDetail, error)
}

// WorkspaceIssues are the issue controller's methods a workspace's calls are
// reached through.
type WorkspaceIssues interface {
	SearchIssues(ctx context.Context, req projectentity.SearchIssuesRequest) (projectentity.IssuePage, error)
	GetIssue(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueDetail, error)
}

// Workspace is the controller of the calls on a workspace's server. Its
// agent works on the projects the workspace is on (its parent's, for a
// fork), and their issues, as the workspace's owner. Every call reads which
// projects those are again, from the mapping rows and whether the team may
// still read the workspace's tasks: any other project, or its issue, is not
// found, as for someone outside the team.
type Workspace struct {
	projects WorkspaceProjects
	issues   WorkspaceIssues
	repo     WorkspaceRepository
}

// NewWorkspace makes the controller of workspaces' calls.
func NewWorkspace(projects WorkspaceProjects, issues WorkspaceIssues, repo WorkspaceRepository) *Workspace {
	return &Workspace{projects: projects, issues: issues, repo: repo}
}

// reach is the projects the workspace works on now, archived ones included;
// none at all is told how to get one.
func (w *Workspace) reach(ctx context.Context, call projectentity.AgentCall) ([]projectentity.WorkspaceProject, error) {
	return w.projects.WorkspaceProjects(ctx, call.UserID, call.WorkspaceID, false)
}

// noProject is the refusal for a workspace that reaches no project: how to
// get one, depending on whether it is shared with a team at all.
func (w *Workspace) noProject(ctx context.Context, call projectentity.AgentCall) error {
	shares, err := w.taskShares(ctx, call)
	if err != nil {
		return err
	}
	if len(shares) == 0 {
		return ErrNoProjects
	}
	return ErrNoProject
}

// notReached is the answer for a project or an issue asked for by id when
// the workspace reaches none: not found, and how to get one.
func (w *Workspace) notReached(ctx context.Context, call projectentity.AgentCall) error {
	hint := w.noProject(ctx, call)
	if hint == ErrNoProjects || hint == ErrNoProject {
		return fmt.Errorf("%w: %w", projectentity.ErrNotFound, hint)
	}
	return hint
}

// taskShares are the teams the workspace is shared with, its tasks visible.
func (w *Workspace) taskShares(ctx context.Context, call projectentity.AgentCall) ([]projectentity.SharedTeam, error) {
	rows, err := w.repo.ListWorkspaceShares(ctx, call.UserID, call.ContentID)
	var shares []projectentity.SharedTeam
	for _, r := range rows {
		if !r.HideTasks {
			shares = append(shares, projectmapper.FromShareRowModelToSharedTeamEntity(r))
		}
	}
	return shares, err
}

// Project is the ref of a project the workspace works on; any other is not
// found.
func (w *Workspace) Project(ctx context.Context, call projectentity.AgentCall, projectID int64) (projectentity.ProjectRef, error) {
	ref, _, err := w.projectOf(ctx, call, projectID)
	return ref, err
}

// OpenProject is Project for a write: an archived project is refused.
func (w *Workspace) OpenProject(ctx context.Context, call projectentity.AgentCall, projectID int64) (projectentity.ProjectRef, error) {
	ref, p, err := w.projectOf(ctx, call, projectID)
	if err == nil && p.Status == projectentity.ProjectStatusArchived {
		err = ErrArchived
	}
	return ref, err
}

// projectOf is Project, with the project as the workspace's list has it.
func (w *Workspace) projectOf(ctx context.Context, call projectentity.AgentCall, projectID int64) (projectentity.ProjectRef, projectentity.Project, error) {
	projects, err := w.reach(ctx, call)
	if err != nil {
		return projectentity.ProjectRef{}, projectentity.Project{}, err
	}
	if len(projects) == 0 {
		return projectentity.ProjectRef{}, projectentity.Project{}, w.notReached(ctx, call)
	}
	p, err := Reached(projects).project(projectID)
	if err != nil {
		return projectentity.ProjectRef{}, projectentity.Project{}, err
	}
	return projectentity.ProjectRef{UserID: call.UserID, TeamID: p.TeamID, ProjectID: projectID}, p, nil
}

// MayStatus refuses a status an agent may not give a project: archiving is
// left to people.
func (w *Workspace) MayStatus(status projectentity.ProjectStatus) error {
	if status == projectentity.ProjectStatusArchived {
		return ErrArchiving
	}
	return nil
}

// createTeam is the team a project is created in: one the workspace is
// shared with, its tasks visible, which named names when there is more than
// one, 0 for none.
func (w *Workspace) createTeam(ctx context.Context, call projectentity.AgentCall, named int64) (int64, error) {
	shares, err := w.taskShares(ctx, call)
	if err != nil {
		return 0, err
	}
	if named != 0 {
		for _, s := range shares {
			if s.ID == named {
				return named, nil
			}
		}
		return 0, projectentity.ErrNotFound
	}
	switch len(shares) {
	case 0:
		return 0, ErrNoTaskTeam
	case 1:
		return shares[0].ID, nil
	}
	names := make([]string, len(shares))
	for i, s := range shares {
		names[i] = fmt.Sprintf("%s (%s)", s.Name, monoflake.ID(s.ID).String())
	}
	return 0, fmt.Errorf("this workspace is shared with %d teams: send teamId, one of %s", len(shares), strings.Join(names, ", "))
}

// CreateProject creates a project with the workspace on it, in the team
// named (0: the only one). Its lead is the workspace's owner unless the call
// names another.
func (w *Workspace) CreateProject(ctx context.Context, call projectentity.AgentCall, named int64, f projectentity.ProjectFields, issueKey string) (projectentity.ProjectDetail, error) {
	teamID, err := w.createTeam(ctx, call, named)
	if err != nil {
		return projectentity.ProjectDetail{}, err
	}
	if f.LeadUserID == nil {
		owner := call.UserID
		f.LeadUserID = &owner
	}
	d, err := w.projects.CreateProject(ctx, projectentity.CreateProjectRequest{UserID: call.UserID, TeamID: teamID,
		Fields: f, IssueKey: issueKey, WorkspaceID: call.WorkspaceID})
	if err != nil {
		return projectentity.ProjectDetail{}, keyHint(ctx, w.repo, call.UserID, teamID, err)
	}
	return d, nil
}

// Listed is the projects the workspace works on that are not archived, with
// their milestones, or none when they cannot be read.
func (w *Workspace) Listed(ctx context.Context, call projectentity.AgentCall) []projectentity.WorkspaceProject {
	projects, err := w.projects.WorkspaceProjects(ctx, call.UserID, call.WorkspaceID, true)
	if err != nil {
		return nil
	}
	return Reached(projects).open()
}

// Reached is the projects a workspace works on, as one call read them.
// Looking a project up in the list already read, rather than reading again,
// keeps one call's answer to one list.
type Reached []projectentity.WorkspaceProject

// project is the project of the list by its id; any other is not found.
func (r Reached) project(id int64) (projectentity.Project, error) {
	for _, p := range r {
		if p.Project.ID == id {
			return p.Project, nil
		}
	}
	return projectentity.Project{}, projectentity.ErrNotFound
}

// open are the projects that are not archived.
func (r Reached) open() Reached {
	return slices.DeleteFunc(slices.Clone(r), func(p projectentity.WorkspaceProject) bool {
		return p.Project.Status == projectentity.ProjectStatusArchived
	})
}

// teams are the teams of the projects, each once, in their order.
func (r Reached) teams() []int64 {
	var teams []int64
	for _, p := range r {
		if !slices.Contains(teams, p.Project.TeamID) {
			teams = append(teams, p.Project.TeamID)
		}
	}
	return teams
}

// names names the projects for a refusal: each name with its id.
func (r Reached) names() string {
	names := make([]string, len(r))
	for i, p := range r {
		names[i] = fmt.Sprintf("%s (%s)", p.Project.Name, monoflake.ID(p.Project.ID).String())
	}
	return strings.Join(names, ", ")
}

// keyed are the projects of the team whose issue key is key; an error when
// two of the workspace's teams use it.
func (r Reached) keyed(key string) (Reached, error) {
	out := slices.DeleteFunc(slices.Clone(r), func(p projectentity.WorkspaceProject) bool { return p.TeamKey != key })
	if len(out.teams()) > 1 {
		return nil, fmt.Errorf("the key %s is used by more than one team this workspace works with: send the issue's id", key)
	}
	return out, nil
}

// has is whether project is one of the list.
func (r Reached) has(project int64) bool {
	_, err := r.project(project)
	return err == nil
}

// titled are an issue's blockers, or the issues it blocks, with the title of
// each in a project the workspace is not on left out: the agent sees that it
// waits, and on what, but reads no more of another project than a search
// row's openBlockers gives.
func (r Reached) titled(edges []projectentity.IssueBlocker) []projectentity.IssueBlocker {
	for i := range edges {
		if !r.has(edges[i].ProjectID) {
			edges[i].Title = ""
		}
	}
	return edges
}

// Scope is where a search looks: in the project named (0: none), else in the
// open projects, of the team using key when the words searched for are an
// identifier. One search looks in one team.
func (r Reached) Scope(projectID int64, key string) (projectentity.SearchScope, error) {
	in := r.open()
	if projectID != 0 {
		p, err := r.project(projectID)
		if err != nil {
			return projectentity.SearchScope{}, err
		}
		if err := searchable(p); err != nil {
			return projectentity.SearchScope{}, err
		}
		in = Reached{{Project: p}}
	} else if key != "" {
		var err error
		if in, err = in.keyed(key); err != nil {
			return projectentity.SearchScope{}, err
		}
		if len(in) == 0 {
			return projectentity.SearchScope{}, nil
		}
	}
	teams := in.teams()
	switch {
	case len(teams) == 0:
		return projectentity.SearchScope{}, ErrNothingToSearch
	case len(teams) > 1:
		return projectentity.SearchScope{}, fmt.Errorf("this workspace works on projects of %d teams: send projectId, one of %s", len(teams), in.names())
	}
	scope := projectentity.SearchScope{TeamID: teams[0]}
	for _, p := range in {
		scope.ProjectIDs = append(scope.ProjectIDs, p.Project.ID)
	}
	return scope, nil
}

// SearchReach is what a search can look in; a workspace on no project is
// told how to get one.
func (w *Workspace) SearchReach(ctx context.Context, call projectentity.AgentCall) (Reached, error) {
	projects, err := w.reach(ctx, call)
	if err != nil {
		return nil, err
	}
	if len(projects) == 0 {
		return nil, w.noProject(ctx, call)
	}
	return projects, nil
}

// SearchIssues is req in scope: a search naming no project looks only in the
// scope's.
func (w *Workspace) SearchIssues(ctx context.Context, scope projectentity.SearchScope, req projectentity.SearchIssuesRequest) (projectentity.IssuePage, error) {
	if req.ProjectID == 0 {
		req.ProjectIDs = append(req.ProjectIDs, scope.ProjectIDs...)
	}
	return w.issues.SearchIssues(ctx, req)
}

// Issue is an issue of a project the workspace works on, by its id or its
// identifier, with its ref by id; any other is not found.
func (w *Workspace) Issue(ctx context.Context, call projectentity.AgentCall, ref projectentity.IssueRef) (projectentity.IssueRef, projectentity.IssueDetail, error) {
	var none projectentity.IssueRef
	var nothing projectentity.IssueDetail
	projects, err := w.reach(ctx, call)
	if err != nil {
		return none, nothing, err
	}
	if len(projects) == 0 {
		return none, nothing, w.notReached(ctx, call)
	}
	in := Reached(projects)
	if ref.Key != "" {
		if in, err = in.keyed(ref.Key); err != nil {
			return none, nothing, err
		}
	}
	for _, team := range in.teams() {
		ref.TeamID = team
		d, err := w.issues.GetIssue(ctx, ref)
		if errors.Is(err, projectentity.ErrNotFound) {
			continue
		}
		if err != nil {
			return none, nothing, err
		}
		if in.has(d.Issue.ProjectID) {
			d.BlockedBy, d.Blocks = in.titled(d.BlockedBy), in.titled(d.Blocks)
			return projectentity.IssueRef{UserID: call.UserID, TeamID: team, IssueID: d.Issue.ID}, d, nil
		}
	}
	return none, nothing, projectentity.ErrNotFound
}

// IssueProject is the project an issue is filed in: the one named (0: none),
// else the project of the issue the calling task is on, else the
// workspace's only project that is not archived.
func (w *Workspace) IssueProject(ctx context.Context, call projectentity.AgentCall, named int64) (projectentity.ProjectRef, error) {
	if named != 0 {
		return w.Project(ctx, call, named)
	}
	var none projectentity.ProjectRef
	if call.TaskID != 0 {
		issueID, err := w.repo.TaskIssue(ctx, call.TaskID)
		if err != nil {
			return none, err
		}
		if issueID != 0 {
			_, d, err := w.Issue(ctx, call, projectentity.IssueRef{UserID: call.UserID, IssueID: issueID})
			if err != nil {
				return none, err
			}
			return projectentity.ProjectRef{UserID: call.UserID, TeamID: d.Issue.TeamID, ProjectID: d.Issue.ProjectID}, nil
		}
	}
	projects, err := w.reach(ctx, call)
	if err != nil {
		return none, err
	}
	in := Reached(projects).open()
	switch len(in) {
	case 0:
		if len(projects) == 0 {
			return none, w.noProject(ctx, call)
		}
		return none, ErrNowhereToFile
	case 1:
		return projectentity.ProjectRef{UserID: call.UserID, TeamID: in[0].Project.TeamID, ProjectID: in[0].Project.ID}, nil
	}
	return none, fmt.Errorf("this workspace works on %d projects: send projectId, one of %s", len(in), in.names())
}

// LinkReader is who the titles of an issue's or a project's linked tasks are
// read for, when caller asks as userID: the user, who reads their own tasks
// besides the team's, or 0, the team alone, for an agent, a supervisor's too,
// which may have no workspace. An agent is not handed the titles of tasks its
// owner holds back from the team.
func LinkReader(userID int64, caller addon.Caller) int64 {
	if caller.FromAgent() || caller.WorkspaceID != 0 {
		return 0
	}
	return userID
}
