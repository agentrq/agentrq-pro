// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projectrepo stores teams' projects and issues. It shares
// AgentRQ's database, reading AgentRQ's own tables through coremodel's rows
// and the Teams add-on's through its API (package teams), and adds to
// AgentRQ's own changes and Teams' through its hooks (hooks.go), in their
// transactions.
package projectrepo

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// Repository is the projects' and issues' store.
type Repository interface {
	// Transaction runs steps in one transaction, on a repository of it.
	Transaction(ctx context.Context, steps func(Repository) error) error
	GetTeamMember(ctx context.Context, teamID, userID int64) (teammodel.TeamMember, error)
	TaskIssue(ctx context.Context, taskID int64) (int64, error)
	CanReadTasksInTeam(ctx context.Context, userID, teamID, workspaceID int64) (bool, error)
	TeamWorkspaceInfo(ctx context.Context, workspaceID int64) (TeamWorkspaceRow, error)
	ListTeamMemberIDs(ctx context.Context, teamID int64) ([]int64, error)
	ListUserTeams(ctx context.Context, userID int64) ([]projectmodel.TeamRow, error)
	ListWorkspaceShares(ctx context.Context, userID, workspaceID int64) ([]projectmodel.ShareRow, error)
	ClaimIssueKey(ctx context.Context, teamID int64, key string) (bool, error)
	ReadIssueKey(ctx context.Context, teamID int64) (string, error)
	AddProject(ctx context.Context, p projectmodel.Project) error
	GetOwnWorkspace(ctx context.Context, workspaceID, userID int64) (coremodel.Workspace, error)
	LockOwnWorkspace(ctx context.Context, workspaceID, userID int64) error
	WorkspaceSharedWithTasks(ctx context.Context, teamID, workspaceID, userID int64) (bool, error)
	GetProjectWorkspace(ctx context.Context, projectID, workspaceID int64) (ProjectWorkspaceRow, error)
	CountProjectWorkspaces(ctx context.Context, projectID int64) (int64, error)
	CreateProjectWorkspace(ctx context.Context, pw projectmodel.ProjectWorkspace) error
	GetIssueKey(ctx context.Context, userID, teamID int64) (string, error)
	SetIssueKey(ctx context.Context, userID, teamID int64, key string) (bool, error)
	GetProject(ctx context.Context, userID, teamID, projectID int64) (ProjectRow, error)
	SearchProjects(ctx context.Context, f ProjectFilter) ([]ProjectRow, error)
	CountTeamProjects(ctx context.Context, teamID int64) (int64, int64, error)
	LockTeam(ctx context.Context, teamID int64) error
	GetTeamProject(ctx context.Context, teamID, projectID int64) (projectmodel.Project, error)
	CountProjects(ctx context.Context, teamID int64, statuses []projectmodel.ProjectStatus) (int64, error)
	WriteProject(ctx context.Context, ch ProjectChange, columns map[string]any) error
	GetProjectRow(ctx context.Context, projectID int64) (ProjectRow, error)
	TakeProjectPlace(ctx context.Context, account, teamID int64) error
	DeleteProject(ctx context.Context, ch ProjectChange) error
	LockProject(ctx context.Context, teamID, projectID int64) error
	CountProjectMilestones(ctx context.Context, projectID int64) (int64, error)
	AddProjectMilestone(ctx context.Context, m projectmodel.ProjectMilestone) (projectmodel.ProjectMilestone, error)
	ListProjectMilestones(ctx context.Context, projectID int64) ([]projectmodel.ProjectMilestone, error)
	UpdateProjectMilestone(ctx context.Context, ch ProjectChange, columns map[string]any) (projectmodel.ProjectMilestone, error)
	DeleteProjectMilestone(ctx context.Context, ch ProjectChange) error
	LinkPanoDoc(ctx context.Context, teamID, userID, docID int64, now time.Time, share teammodel.PanoDocShare, shareAct teammodel.TeamManagementActivity) (title string, shared bool, err error)
	ProjectHasLink(ctx context.Context, projectID, keyHash int64) (bool, error)
	CountProjectLinks(ctx context.Context, projectID int64) (int64, error)
	AddProjectLink(ctx context.Context, l projectmodel.ProjectLink, readerID int64, now time.Time) (ProjectLinkRow, error)
	ListProjectLinks(ctx context.Context, projectID, readerID int64, now time.Time) ([]ProjectLinkRow, error)
	RemoveProjectLink(ctx context.Context, ch ProjectChange) error
	ListProjectWorkspaces(ctx context.Context, projectID int64) ([]ProjectWorkspaceRow, error)
	ListWorkspaceProjects(ctx context.Context, workspaceID, userID int64) ([]WorkspaceProjectRow, error)
	RemoveProjectWorkspace(ctx context.Context, ch ProjectChange) error
	NamedWorkspaces(ctx context.Context) ([]int64, error)
	MoveWorkspaceID(ctx context.Context, oldID, newID int64) error
	ProjectIssueCounts(ctx context.Context, projectIDs []int64) ([]ProjectIssueCount, error)
	ProjectWorkers(ctx context.Context, projectIDs []int64) ([]ProjectWorkerRow, error)
	MilestoneIssueCounts(ctx context.Context, projectID int64) ([]MilestoneIssueCount, error)
	CreateIssue(ctx context.Context, iss projectmodel.Issue, maxIssues int64) (IssueRow, error)
	GetIssue(ctx context.Context, userID, teamID, issueID int64) (IssueRow, error)
	GetIssueByNumber(ctx context.Context, userID, teamID, number int64) (IssueRow, error)
	SearchIssues(ctx context.Context, f IssueFilter) ([]IssueRow, error)
	CountSubIssues(ctx context.Context, parentIDs []int64) ([]SubIssueCount, error)
	CountIssueTasks(ctx context.Context, issueIDs []int64) ([]IssueTaskCount, error)
	ListIssueTasks(ctx context.Context, issueID int64) ([]IssueTaskRow, error)
	ListIssueActivities(ctx context.Context, issueID, readerID int64, limit int, after int64) ([]IssueActivityRow, error)
	UpdateIssue(ctx context.Context, ch IssueChange, u IssueUpdate, maxIssues int64) (IssueRow, error)
	DeleteIssue(ctx context.Context, ch IssueChange) error
	// StoreIssueTask puts t, a task AgentRQ is creating in tx, on an issue.
	StoreIssueTask(ctx context.Context, tx *gorm.DB, t addon.Task, w IssueWork) (IssueWorkResult, error)
	UnlinkIssueTask(ctx context.Context, ch IssueChange, taskID int64) error
	ListIssueTeams(ctx context.Context, issueIDs []int64) ([]projectmodel.Issue, error)
	ListIssueLinks(ctx context.Context, issueID, readerID int64, now time.Time) ([]IssueLinkRow, error)
	CopyIssueLinks(ctx context.Context, c IssueLinkCopy) (int64, int, error)
	LockIssue(ctx context.Context, issueID int64) (projectmodel.Issue, error)
	GetIssueLinkByKey(ctx context.Context, issueID, keyHash int64) (projectmodel.IssueLink, error)
	RestoreIssueLink(ctx context.Context, l projectmodel.IssueLink) error
	CountIssueLinks(ctx context.Context, issueID int64) (int64, error)
	CreateIssueLink(ctx context.Context, l projectmodel.IssueLink) (projectmodel.IssueLink, error)
	LogIssueLinkAdded(ctx context.Context, iss projectmodel.Issue, l projectmodel.IssueLink, at time.Time) error
	GetIssueLinkRow(ctx context.Context, linkID, readerID int64, now time.Time) (IssueLinkRow, error)
	RemoveIssueLink(ctx context.Context, ch IssueChange, linkID int64) error
	LockIssues(ctx context.Context, ids []int64) (map[int64]projectmodel.Issue, error)
	LockIssueCounter(ctx context.Context, teamID int64) error
	HasIssueBlocker(ctx context.Context, issueID, blockerID int64) (bool, error)
	CountIssueBlockers(ctx context.Context, issueID int64) (int64, error)
	IssueBlockerPath(ctx context.Context, from, to int64) ([]int64, error)
	CreateIssueBlocker(ctx context.Context, b projectmodel.IssueBlocker) error
	DeleteIssueBlocker(ctx context.Context, issueID, blockerID int64) (bool, error)
	AddIssueActivity(ctx context.Context, a projectmodel.IssueActivity) error
	ListIssueBlockers(ctx context.Context, issueID int64) (blockedBy, blocks []IssueBlockerRow, err error)
	CountOpenBlockers(ctx context.Context, issueIDs []int64) ([]OpenBlockerCount, error)
	// CreateTriggeredIssue creates an event trigger's issue in its project's
	// team, as CreateIssue does.
	CreateTriggeredIssue(ctx context.Context, iss projectmodel.Issue, maxIssues int64) (IssueRow, error)
	// TriggerProject is the project a trigger makes its issues in.
	TriggerProject(ctx context.Context, projectID int64) (projectmodel.Project, error)
	// DeleteTrigger deletes a trigger into a project, by its id.
	DeleteTrigger(ctx context.Context, triggerID int64) error
	// ListEventIssues is the issues an event's triggers created, in the
	// teams userID is in.
	ListEventIssues(ctx context.Context, userID, eventID int64) ([]IssueRow, error)
}

type repository struct {
	db     func(ctx context.Context) *gorm.DB
	caller func(ctx context.Context) addon.Caller
}

// New is the store over AgentRQ's database, db, whose changes are put
// down to who caller says makes them.
func New(db func(ctx context.Context) *gorm.DB, caller func(ctx context.Context) addon.Caller) Repository {
	return &repository{db: db, caller: caller}
}

func (r *repository) conn(ctx context.Context) *gorm.DB {
	return r.db(ctx).WithContext(ctx)
}

func (r *repository) Transaction(ctx context.Context, steps func(Repository) error) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		return steps(&repository{db: func(context.Context) *gorm.DB { return tx }, caller: r.caller})
	})
}
