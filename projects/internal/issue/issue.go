// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package issue runs a team's issues: their numbers, sub-issues, history,
// and the tasks that work on them. The rules (NOTES.md):
//
//   - An issue belongs to a team's project, and every member does everything
//     to it; a team or an issue the caller cannot see is coredb.ErrNotFound.
//   - Its identifier, the team's key and its number (ENG-42), never changes,
//     not even when it moves to another project.
//   - It follows its tasks: status comes from them all, worker and agent
//     from the current one, in the transaction that changed a task. A person
//     may set the status by hand; it holds until the tasks' own is another.
//     While one is open an agent sets no status.
//   - A task works on an issue from its creation ("work on it") and never by
//     linking an existing one; any member can unlink one.
//   - Every write names the version it read, as projects' do.
package issue

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/projects/internal/projectconfig"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/issuelink"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/projects/internal/reach"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// Limits on an issue's text, in characters (a description in bytes), and on
// a page.
const (
	maxTitle       = 255
	maxDescription = 64 << 10
	// DefaultLimit and MaxLimit are a search or history page's size.
	DefaultLimit = 20
	MaxLimit     = 50
)

// Controller runs a team's issues for one of its members.
type Controller interface {
	SearchIssues(ctx context.Context, req projectentity.SearchIssuesRequest) (projectentity.IssuePage, error)
	// GetIssue reads an issue by its id, or by its identifier (Key, Number).
	GetIssue(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueDetail, error)
	CreateIssue(ctx context.Context, req projectentity.CreateIssueRequest) (projectentity.IssueDetail, error)
	UpdateIssue(ctx context.Context, req projectentity.UpdateIssueRequest) (projectentity.Issue, error)
	DeleteIssue(ctx context.Context, ref projectentity.IssueRef) error
	// WorkOnIssue starts a task on the issue in one of the caller's
	// workspaces.
	WorkOnIssue(ctx context.Context, req projectentity.WorkOnIssueRequest) (projectentity.WorkOnIssueResponse, error)
	// UnlinkTask takes the task ref.ID off the issue.
	UnlinkTask(ctx context.Context, ref projectentity.IssueRef) error
	// ListHistory is a page of the issue's history, oldest first.
	ListHistory(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueActivityPage, error)
	// AddLink adds a Pano doc or a URL to the issue, by hand.
	AddLink(ctx context.Context, req projectentity.AddIssueLinkRequest) (projectentity.IssueLink, error)
	// RemoveLink hides the link ref.ID for good: the next mention of it
	// does not bring it back.
	RemoveLink(ctx context.Context, ref projectentity.IssueRef) error
	// AddBlocker makes the issue wait on another of its team, and answers
	// the issue; RemoveBlocker stops it waiting.
	AddBlocker(ctx context.Context, req projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error)
	RemoveBlocker(ctx context.Context, req projectentity.IssueBlockerRequest) (projectentity.IssueDetail, error)
	Triggers
}

// Repository is what the controller reads and writes.
type Repository interface {
	GetTeamMember(ctx context.Context, teamID, userID int64) (teammodel.TeamMember, error)
	CreateIssue(ctx context.Context, iss projectmodel.Issue, maxIssues int64) (projectrepo.IssueRow, error)
	CreateTriggeredIssue(ctx context.Context, iss projectmodel.Issue, maxIssues int64) (projectrepo.IssueRow, error)
	ListEventIssues(ctx context.Context, userID, eventID int64) ([]projectrepo.IssueRow, error)
	GetIssue(ctx context.Context, userID, teamID, issueID int64) (projectrepo.IssueRow, error)
	GetIssueByNumber(ctx context.Context, userID, teamID, number int64) (projectrepo.IssueRow, error)
	SearchIssues(ctx context.Context, f projectrepo.IssueFilter) ([]projectrepo.IssueRow, error)
	CountSubIssues(ctx context.Context, parentIDs []int64) ([]projectrepo.SubIssueCount, error)
	CountIssueTasks(ctx context.Context, issueIDs []int64) ([]projectrepo.IssueTaskCount, error)
	ListIssueTasks(ctx context.Context, issueID int64) ([]projectrepo.IssueTaskRow, error)
	ListIssueActivities(ctx context.Context, issueID, readerID int64, limit int, after int64) ([]projectrepo.IssueActivityRow, error)
	UpdateIssue(ctx context.Context, ch projectrepo.IssueChange, u projectrepo.IssueUpdate, maxIssues int64) (projectrepo.IssueRow, error)
	DeleteIssue(ctx context.Context, ch projectrepo.IssueChange) error
	UnlinkIssueTask(ctx context.Context, ch projectrepo.IssueChange, taskID int64) error
	TeamWorkspaceInfo(ctx context.Context, workspaceID int64) (projectrepo.TeamWorkspaceRow, error)
	ListIssueLinks(ctx context.Context, issueID, readerID int64, now time.Time) ([]projectrepo.IssueLinkRow, error)
	Transaction(ctx context.Context, steps func(projectrepo.Repository) error) error
	LinkPanoDoc(ctx context.Context, teamID, userID, docID int64, now time.Time, share teammodel.PanoDocShare, shareAct teammodel.TeamManagementActivity) (title string, shared bool, err error)
	LockIssue(ctx context.Context, issueID int64) (projectmodel.Issue, error)
	GetIssueLinkByKey(ctx context.Context, issueID, keyHash int64) (projectmodel.IssueLink, error)
	RestoreIssueLink(ctx context.Context, l projectmodel.IssueLink) error
	CountIssueLinks(ctx context.Context, issueID int64) (int64, error)
	CreateIssueLink(ctx context.Context, l projectmodel.IssueLink) (projectmodel.IssueLink, error)
	LogIssueLinkAdded(ctx context.Context, iss projectmodel.Issue, l projectmodel.IssueLink, at time.Time) error
	GetIssueLinkRow(ctx context.Context, linkID, readerID int64, now time.Time) (projectrepo.IssueLinkRow, error)
	RemoveIssueLink(ctx context.Context, ch projectrepo.IssueChange, linkID int64) error
	LockIssues(ctx context.Context, ids []int64) (map[int64]projectmodel.Issue, error)
	LockIssueCounter(ctx context.Context, teamID int64) error
	HasIssueBlocker(ctx context.Context, issueID, blockerID int64) (bool, error)
	CountIssueBlockers(ctx context.Context, issueID int64) (int64, error)
	IssueBlockerPath(ctx context.Context, from, to int64) ([]int64, error)
	CreateIssueBlocker(ctx context.Context, b projectmodel.IssueBlocker) error
	DeleteIssueBlocker(ctx context.Context, issueID, blockerID int64) (bool, error)
	AddIssueActivity(ctx context.Context, a projectmodel.IssueActivity) error
	ListIssueBlockers(ctx context.Context, issueID int64) ([]projectrepo.IssueBlockerRow, []projectrepo.IssueBlockerRow, error)
	CountOpenBlockers(ctx context.Context, issueIDs []int64) ([]projectrepo.OpenBlockerCount, error)
	StoreIssueTask(ctx context.Context, tx *gorm.DB, t addon.Task, w projectrepo.IssueWork) (projectrepo.IssueWorkResult, error)
}

// CreateTask creates the task that works on an issue, as AgentRQ creates
// any (Host.CreateTask): the task limit, the workspace's checks and its
// defaults, with store run in the transaction that saves it.
type CreateTask func(ctx context.Context, t addon.NewTask, store func(tx *gorm.DB, t addon.Task) error) (addon.Task, error)

// Bodies reads the links in a new task's body onto its issue.
type Bodies interface {
	FromBody(ctx context.Context, t issuelink.Task, ws int64, body string)
}

// Limiter holds back an account creating issues too fast.
type Limiter interface {
	AllowIssue(userID int64) bool
}

// Caps are the admin's settings that issues meet: each cap's 0 is no cap.
type Caps = projectconfig.IssueCapSettings

// Params are a controller's dependencies.
type Params struct {
	Repository Repository
	CreateTask CreateTask
	// Bodies reads a new task's body; nil reads none.
	Bodies Bodies
	// Agents names the agents the rows record; nil leaves the rows' names.
	Agents Agents
	// Users names the people the rows record; nil leaves the rows' names.
	Users people.Users
	// NextID is a new id.
	NextID func() int64
	// Events counts each change and tells the team's open pages of it.
	Events projectevent.Publisher
	// Caller is who makes the change a context carries.
	Caller  func(ctx context.Context) addon.Caller
	Limiter Limiter
	Caps    Caps
	// Origin is this server's, which a task's link to its issue names.
	Origin string
	// Origins are the server's other origins (Host.Origins): a link at any of
	// them is its own too.
	Origins []string
	// Now is the clock; nil is time.Now in UTC.
	Now func() time.Time
}

type controller struct {
	repo       Repository
	createTask CreateTask
	bodies     Bodies
	users      people.Users
	nextID     func() int64
	events     projectevent.Publisher
	caller     func(ctx context.Context) addon.Caller
	limiter    Limiter
	caps       Caps
	origin     string
	origins    []string
	now        func() time.Time
}

// New returns an issues controller.
func New(p Params) Controller {
	c := &controller{repo: p.Repository, createTask: p.CreateTask, bodies: p.Bodies, users: p.Users, nextID: p.NextID, events: p.Events, caller: p.Caller,
		limiter: p.Limiter, caps: p.Caps, origin: strings.TrimRight(p.Origin, "/"), origins: linkclass.Origins(p.Origin, p.Origins), now: p.Now}
	if c.now == nil {
		c.now = func() time.Time { return time.Now().UTC() }
	}
	if p.Agents != nil {
		c.repo = namedRepository{Repository: p.Repository, agents: p.Agents}
	}
	return c
}

func invalid(msg string) error {
	return &projectentity.TeamError{Kind: projectentity.TeamInvalid, Message: msg}
}

func conflict(msg string) error {
	return &projectentity.TeamError{Kind: projectentity.TeamConflict, Message: msg}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// limitOf is a cap and what it counts, as said in a refusal: "1 link", not "1 links".
func limitOf(n int64, plural string) string {
	if n == 1 {
		return "1 " + strings.TrimSuffix(plural, "s")
	}
	return itoa(n) + " " + plural
}

// fromRepo turns the repository's refusals into the person's errors.
func fromRepo(err error) error {
	var vc *coredb.TeamVersionConflict
	if errors.As(err, &vc) {
		return &projectentity.TeamVersionError{Version: vc.Current, Of: vc.Of}
	}
	var cr *projectrepo.ProjectCapReached
	if errors.As(err, &cr) {
		// Each says what frees room; removing a link frees none, since the
		// links removed from an issue count too.
		switch cr.Cap {
		case projectrepo.CapIssues:
			if cr.Need > 1 {
				// One deleted may not make room for an issue and its sub-issues.
				return &projectentity.TeamError{Kind: projectentity.TeamThrottled, Message: "this project's limit of " + limitOf(cr.Limit, "issues") + " leaves too little room for this issue and its " + limitOf(cr.Need-1, "sub-issues") + ": delete some, or move some to another project, first"}
			}
			return &projectentity.TeamError{Kind: projectentity.TeamThrottled, Message: "this project has reached its limit of " + limitOf(cr.Limit, "issues") + ": delete one, or move one to another project, first"}
		case projectrepo.CapIssueLinks:
			return &projectentity.TeamError{Kind: projectentity.TeamThrottled, Message: "this issue has reached its limit of " + limitOf(cr.Limit, "links") + ", and the links removed from it count too"}
		case projectrepo.CapIssueBlockers:
			return &projectentity.TeamError{Kind: projectentity.TeamThrottled, Message: "this issue already waits on its limit of " + limitOf(cr.Limit, "issues") + ": remove one of its blockers first"}
		}
		return &projectentity.TeamError{Kind: projectentity.TeamThrottled, Message: "this project has reached its limit of " + limitOf(cr.Limit, "workspaces") + ": take one off it first"}
	}
	switch {
	case errors.Is(err, projectrepo.ErrAssigneeNotMember):
		return projectentity.ErrNotFound
	case errors.Is(err, projectrepo.ErrProjectArchived):
		return conflict("the project is archived: unarchive it first")
	case errors.Is(err, projectrepo.ErrIssueParent):
		return invalid("a sub-issue's parent is a top-level issue in the same project, and sub-issues have none of their own")
	case errors.Is(err, projectrepo.ErrMilestoneNotInProject):
		return invalid("the milestone is not in the issue's project")
	case errors.Is(err, projectrepo.ErrIssueTaskOpen):
		return conflict("a task is working on the issue: its status follows its tasks, and only a person sets it meanwhile")
	case errors.Is(err, projectrepo.ErrIssueTasksElsewhere):
		return conflict("a task of the issue is in a workspace not on that project: add the workspace to it first")
	case errors.Is(err, projectrepo.ErrWorkspaceTasksHidden):
		return invalid("share the workspace with the team, with its tasks visible, before working on an issue in it")
	case errors.Is(err, projectentity.ErrIssueTaskStatus):
		return invalid(projectentity.ErrIssueTaskStatus.Error())
	case errors.Is(err, projectrepo.ErrIssueLinkExists):
		return conflict("the issue has this link already")
	case errors.Is(err, projectrepo.ErrIssueBlockerExists):
		return conflict("the issue already waits on that one")
	case errors.Is(err, projectrepo.ErrIssueBlockerSelf):
		return invalid("an issue can't wait on itself")
	case errors.Is(err, projectrepo.ErrIssueBlockerTeam):
		return invalid("an issue waits only on issues of its own team")
	}
	return err
}

// emit publishes a change to an issue: the team's members are told on
// their account stream, and telemetry counts it.
func (c *controller) emit(ctx context.Context, action projectevent.Action, userID, teamID, issueID, workspaceID int64) {
	c.publish(ctx, action, projectevent.ResourceTeamIssue, userID, teamID, issueID, workspaceID)
}

// publish publishes a change to a team's resource id.
func (c *controller) publish(ctx context.Context, action projectevent.Action, resource projectevent.Resource, userID, teamID, id, workspaceID int64) {
	c.events.Publish(ctx, projectevent.Event{
		Action: action, UserID: userID, WorkspaceID: workspaceID, TeamID: teamID, Resource: resource,
		ResourceID: id, Actor: projectevent.ActorOf(c.caller(ctx)),
	})
}

// title is an issue's title, trimmed: 1 to 255 characters on one line.
func title(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxTitle || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", invalid("an issue's title is 1 to 255 characters on one line")
	}
	return s, nil
}

// Check is what is wrong with the fields as a person sends them, for what
// writes an issue otherwise.
func Check(f projectentity.IssueFields) error {
	_, err := update(f)
	return err
}

// update is the change the fields make, checked.
func update(f projectentity.IssueFields) (projectrepo.IssueUpdate, error) {
	var u projectrepo.IssueUpdate
	if f.Title != nil {
		t, err := title(*f.Title)
		if err != nil {
			return u, err
		}
		u.Title = &t
	}
	if f.Description != nil {
		if len(*f.Description) > maxDescription {
			return u, invalid("a description is at most 64 KiB")
		}
		u.Description = f.Description
	}
	if f.Status != nil {
		st := projectentity.ParseIssueStatus(*f.Status)
		if st == projectentity.IssueStatusUnknown {
			return u, invalid("an issue's status is backlog, notstarted, ongoing, blocked, completed or rejected")
		}
		m := projectmapper.FromIssueStatusEntityToModel(st)
		u.Status = &m
	}
	if f.Priority != nil {
		p, ok := projectentity.ParseIssuePriority(*f.Priority)
		if !ok {
			return u, invalid("a priority is none, urgent, high, medium or low")
		}
		m := projectmapper.FromIssuePriorityEntityToModel(p)
		u.Priority = &m
	}
	u.ProjectID, u.MilestoneID, u.ParentID, u.AssigneeUserID, u.SortOrder = f.ProjectID, f.MilestoneID, f.ParentID, f.AssigneeUserID, f.SortOrder
	if f.ProjectID != nil && *f.ProjectID == 0 {
		return u, invalid("an issue is always in a project")
	}
	if f.DueDate != nil {
		u.SetDueDate = true
		if *f.DueDate != "" {
			if u.DueDate = projectmapper.FromDayEntityToModel(*f.DueDate); u.DueDate == nil {
				return u, invalid("a due date is a calendar day, like 2027-01-15")
			}
		}
	}
	return u, nil
}

// issueEntity is a row as its members see it, once issuePeople are named.
func issueEntity(r projectrepo.IssueRow) projectentity.Issue {
	out := projectmapper.FromIssueModelToIssueEntity(r.Issue, r.TeamKey)
	out.ProjectName, out.MilestoneName, out.Agent = r.ProjectName, r.MilestoneName, r.AgentName
	out.TaskStatus = r.TaskStatus
	if r.AssigneeUserID != 0 {
		out.Assignee = &projectentity.TeamOwner{UserID: r.AssigneeUserID}
	}
	if r.WorkerUserID != 0 {
		out.Worker = &projectentity.TeamOwner{UserID: r.WorkerUserID}
	}
	if r.TaskWorkspaceID != 0 {
		out.Workspace = &projectentity.IssueWorkspace{WorkspaceID: r.TaskWorkspaceID, TeamWorkspaceID: r.TeamWorkspaceID, Name: r.TeamWorkspaceName}
	}
	return out
}

// withSubIssues counts the sub-issues of the issues.
func (c *controller) withSubIssues(ctx context.Context, issues []projectentity.Issue) error {
	ids := make([]int64, len(issues))
	for i, iss := range issues {
		ids[i] = iss.ID
	}
	counts, err := c.repo.CountSubIssues(ctx, ids)
	if err != nil {
		return err
	}
	by := make(map[int64]projectrepo.SubIssueCount, len(counts))
	for _, n := range counts {
		by[n.ParentID] = n
	}
	for i := range issues {
		n := by[issues[i].ID]
		issues[i].SubIssues, issues[i].SubIssuesCompleted = n.Total, n.Completed
	}
	return nil
}

// withTasks counts the tasks of the issues: one grouped query for them all.
func (c *controller) withTasks(ctx context.Context, issues []projectentity.Issue) error {
	ids := make([]int64, len(issues))
	for i, iss := range issues {
		ids[i] = iss.ID
	}
	counts, err := c.repo.CountIssueTasks(ctx, ids)
	if err != nil {
		return err
	}
	by := make(map[int64]projectrepo.IssueTaskCount, len(counts))
	for _, n := range counts {
		by[n.IssueID] = n
	}
	for i := range issues {
		n := by[issues[i].ID]
		issues[i].Tasks, issues[i].TasksCompleted, issues[i].TasksRejected = n.Total, n.Completed, n.Rejected
	}
	return nil
}

// withCounts counts the issues' sub-issues, their tasks and the open issues
// each waits on: one grouped query each for the whole page.
func (c *controller) withCounts(ctx context.Context, issues []projectentity.Issue) error {
	if err := c.withSubIssues(ctx, issues); err != nil {
		return err
	}
	if err := c.withTasks(ctx, issues); err != nil {
		return err
	}
	return c.withOpenBlockers(ctx, issues)
}

// withOpenBlockers counts the open issues each of the issues waits on, and
// names the first of them: one grouped query for them all, none for none.
func (c *controller) withOpenBlockers(ctx context.Context, issues []projectentity.Issue) error {
	if len(issues) == 0 {
		return nil
	}
	ids := make([]int64, len(issues))
	for i, iss := range issues {
		ids[i] = iss.ID
	}
	counts, err := c.repo.CountOpenBlockers(ctx, ids)
	if err != nil {
		return err
	}
	by := make(map[int64]projectrepo.OpenBlockerCount, len(counts))
	for _, n := range counts {
		by[n.IssueID] = n
	}
	for i := range issues {
		open := by[issues[i].ID]
		key, _, _ := strings.Cut(issues[i].Identifier, "-")
		issues[i].BlockedByOpen, issues[i].OpenBlockers = open.N, nil
		for _, n := range open.Numbers {
			issues[i].OpenBlockers = append(issues[i].OpenBlockers, projectmapper.IssueIdentifier(key, n))
		}
	}
	return nil
}

// identifierPattern is an identifier as a search's text: ENG-42, any case.
var identifierPattern = regexp.MustCompile(`^([A-Za-z]{3})-([0-9]{1,18})$`)

// parseIdentifier reads an identifier, ENG-42; ok is false for other text.
func parseIdentifier(s string) (string, int64, bool) {
	m := identifierPattern.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil || n <= 0 {
		return "", 0, false
	}
	return strings.ToUpper(m[1]), n, true
}

func pageLimit(n int) int {
	if n <= 0 {
		return DefaultLimit
	}
	return min(n, MaxLimit)
}

func (c *controller) SearchIssues(ctx context.Context, req projectentity.SearchIssuesRequest) (projectentity.IssuePage, error) {
	if _, err := c.repo.GetTeamMember(ctx, req.TeamID, req.UserID); err != nil {
		return projectentity.IssuePage{}, err
	}
	limit := pageLimit(req.Limit)
	f := projectrepo.IssueFilter{
		TeamID: req.TeamID, ProjectID: req.ProjectID, ProjectIDs: req.ProjectIDs, MilestoneID: req.MilestoneID, ParentID: req.ParentID, TopLevel: req.TopLevel,
		Blocked:  req.Blocked,
		Statuses: projectmapper.FromIssueStatusEntitiesToModels(req.Statuses), Priorities: projectmapper.FromIssuePriorityEntitiesToModels(req.Priorities),
		AssigneeID: req.Assignee.UserID, WorkedByUserID: req.WorkedBy, Limit: limit + 1, After: req.Cursor,
	}
	if req.Assignee.Unassigned {
		f.AssigneeID = -1
	}
	// An identifier finds its issue, and any title holding the same text.
	if key, n, ok := parseIdentifier(req.Q); ok {
		f.Key, f.Number = key, n
	}
	f.TitleKey = strings.ToLower(strings.TrimSpace(req.Q))
	rows, err := c.repo.SearchIssues(ctx, f)
	if err != nil {
		return projectentity.IssuePage{}, err
	}
	out := projectentity.IssuePage{Issues: []projectentity.Issue{}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.NextCursor = rows[limit-1].ID
	}
	for _, r := range rows {
		iss := issueEntity(r)
		iss.Description = ""
		out.Issues = append(out.Issues, iss)
	}
	if err := c.withCounts(ctx, out.Issues); err != nil {
		return projectentity.IssuePage{}, err
	}
	if err := c.users.Name(ctx, issuePeople(out.Issues)); err != nil {
		return projectentity.IssuePage{}, err
	}
	return out, nil
}

// get reads the issue ref names, by id or identifier.
func (c *controller) get(ctx context.Context, ref projectentity.IssueRef) (projectrepo.IssueRow, error) {
	if ref.IssueID != 0 {
		return c.repo.GetIssue(ctx, ref.UserID, ref.TeamID, ref.IssueID)
	}
	r, err := c.repo.GetIssueByNumber(ctx, ref.UserID, ref.TeamID, ref.Number)
	if err != nil {
		return projectrepo.IssueRow{}, err
	}
	if !strings.EqualFold(r.TeamKey, ref.Key) {
		return projectrepo.IssueRow{}, projectentity.ErrNotFound
	}
	return r, nil
}

// detail is an issue with its parent, sub-issues, tasks and links. Everyone
// on it, and also, is named in one read.
func (c *controller) detail(ctx context.Context, userID int64, r projectrepo.IssueRow, also ...people.Person) (projectentity.IssueDetail, error) {
	out := projectentity.IssueDetail{Issue: issueEntity(r), SubIssues: []projectentity.Issue{}, Tasks: []projectentity.IssueTask{}}
	if r.ParentID != 0 {
		p, err := c.repo.GetIssue(ctx, userID, r.TeamID, r.ParentID)
		if err != nil && !errors.Is(err, coredb.ErrNotFound) {
			return projectentity.IssueDetail{}, err
		}
		if err == nil {
			parent := issueEntity(p)
			parent.Description = ""
			out.Parent = &parent
		}
	}
	subs, err := c.repo.SearchIssues(ctx, projectrepo.IssueFilter{TeamID: r.TeamID, ProjectID: r.ProjectID, ParentID: r.ID, Limit: MaxLimit})
	if err != nil {
		return projectentity.IssueDetail{}, err
	}
	for _, s := range subs {
		sub := issueEntity(s)
		sub.Description = ""
		out.SubIssues = append(out.SubIssues, sub)
	}
	issue := []projectentity.Issue{out.Issue}
	if err := c.withSubIssues(ctx, issue); err != nil {
		return projectentity.IssueDetail{}, err
	}
	// Its sub-issues' rows show their progress too.
	counted := append(issue, out.SubIssues...)
	if err := c.withTasks(ctx, counted); err != nil {
		return projectentity.IssueDetail{}, err
	}
	out.Issue, out.SubIssues = counted[0], counted[1:]
	// A blocked sub-issue shows its mark on its parent's page.
	if err := c.withOpenBlockers(ctx, out.SubIssues); err != nil {
		return projectentity.IssueDetail{}, err
	}
	if out.BlockedBy, out.Blocks, err = c.blockers(ctx, r); err != nil {
		return projectentity.IssueDetail{}, err
	}
	// Open ones come first, by number, as a search row names them.
	for _, b := range out.BlockedBy {
		if b.Open() {
			out.Issue.BlockedByOpen++
			if len(out.Issue.OpenBlockers) < projectrepo.MaxOpenBlockerNumbers {
				out.Issue.OpenBlockers = append(out.Issue.OpenBlockers, b.Identifier)
			}
		}
	}
	tasks, err := c.repo.ListIssueTasks(ctx, r.ID)
	if err != nil {
		return projectentity.IssueDetail{}, err
	}
	links, err := c.repo.ListIssueLinks(ctx, r.ID, reach.LinkReader(userID, c.caller(ctx)), c.now())
	if err != nil {
		return projectentity.IssueDetail{}, err
	}
	everyone := slices.Concat(also, ownPeople(&out.Issue), issuePeople(out.SubIssues), taskPeople(tasks), linkPeople(links))
	if out.Parent != nil {
		everyone = append(everyone, ownPeople(out.Parent)...)
	}
	if err := c.users.Name(ctx, everyone); err != nil {
		return projectentity.IssueDetail{}, err
	}
	for _, t := range tasks {
		out.Tasks = append(out.Tasks, projectentity.IssueTask{
			TaskID: t.TaskID, Title: t.Title, Status: t.Status, Owner: projectentity.TeamOwner{UserID: t.UserID, Name: t.OwnerName, Picture: t.OwnerPicture},
			Workspace: projectentity.IssueWorkspace{WorkspaceID: t.WorkspaceID, TeamWorkspaceID: t.TeamWorkspaceID, Name: t.ShownIn()},
			Agent:     t.AgentName, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
		})
	}
	out.Links = make([]projectentity.IssueLink, len(links))
	for i, l := range links {
		out.Links[i] = issueLinkEntity(l)
	}
	return out, nil
}

func issueLinkEntity(l projectrepo.IssueLinkRow) projectentity.IssueLink {
	return projectmapper.FromIssueLinkModelToEntity(l.IssueLink, l.AdderName, l.AdderPicture, l.AgentName, l.WorkspaceName, l.FromTaskTitle)
}

func (c *controller) GetIssue(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueDetail, error) {
	r, err := c.get(ctx, ref)
	if err != nil {
		return projectentity.IssueDetail{}, err
	}
	return c.detail(ctx, ref.UserID, r)
}

func (c *controller) CreateIssue(ctx context.Context, req projectentity.CreateIssueRequest) (projectentity.IssueDetail, error) {
	if req.Fields.Title == nil {
		return projectentity.IssueDetail{}, invalid("an issue needs a title")
	}
	if req.Fields.ProjectID == nil {
		return projectentity.IssueDetail{}, invalid("an issue is created in a project")
	}
	u, err := update(req.Fields)
	if err != nil {
		return projectentity.IssueDetail{}, err
	}
	if c.limiter != nil && !c.limiter.AllowIssue(req.UserID) {
		return projectentity.IssueDetail{}, &projectentity.TeamError{Kind: projectentity.TeamThrottled, Message: "too many issues created at once: wait a minute and try again"}
	}
	now := c.now()
	iss := projectmodel.Issue{
		ID: c.nextID(), TeamID: req.TeamID, ProjectID: *u.ProjectID, Title: *u.Title, TitleKey: strings.ToLower(*u.Title),
		Status: projectmodel.IssueStatusBacklog, CreatorUserID: req.UserID, CreatedByWorkspaceID: c.caller(ctx).WorkspaceID,
		DueDate: u.DueDate, CreatedAt: now, UpdatedAt: now,
	}
	if u.Description != nil {
		iss.Description = *u.Description
	}
	if u.Status != nil {
		iss.Status = *u.Status
	}
	if u.Priority != nil {
		iss.Priority = *u.Priority
	}
	if u.MilestoneID != nil {
		iss.MilestoneID = *u.MilestoneID
	}
	if u.ParentID != nil {
		iss.ParentID = *u.ParentID
	}
	if u.AssigneeUserID != nil {
		iss.AssigneeUserID = *u.AssigneeUserID
	}
	switch iss.Status {
	case projectmodel.IssueStatusOngoing:
		iss.StartedAt = &now
	case projectmodel.IssueStatusCompleted:
		iss.CompletedAt = &now
	}
	row, err := c.repo.CreateIssue(ctx, iss, int64(c.caps.MaxIssuesPerProject))
	if err != nil {
		return projectentity.IssueDetail{}, fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionIssueCreate, req.UserID, req.TeamID, iss.ID, 0)
	return c.detail(ctx, req.UserID, row)
}

func (c *controller) change(ctx context.Context, userID, teamID, issueID, version int64) projectrepo.IssueChange {
	return projectrepo.IssueChange{TeamID: teamID, UserID: userID, IssueID: issueID, Version: version, ByWorkspaceID: c.caller(ctx).WorkspaceID,
		ByAgent: c.caller(ctx).FromAgent(), At: c.now()}
}

func (c *controller) UpdateIssue(ctx context.Context, req projectentity.UpdateIssueRequest) (projectentity.Issue, error) {
	if req.Version < 1 {
		return projectentity.Issue{}, invalid("a change sends the issue's version it was made from")
	}
	u, err := update(req.Fields)
	if err != nil {
		return projectentity.Issue{}, err
	}
	if u == (projectrepo.IssueUpdate{}) {
		return projectentity.Issue{}, invalid("the change sets nothing")
	}
	row, err := c.repo.UpdateIssue(ctx, c.change(ctx, req.UserID, req.TeamID, req.IssueID, req.Version), u, int64(c.caps.MaxIssuesPerProject))
	if err != nil {
		return projectentity.Issue{}, fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionIssueUpdate, req.UserID, req.TeamID, req.IssueID, 0)
	out := []projectentity.Issue{issueEntity(row)}
	if err := c.withCounts(ctx, out); err != nil {
		return projectentity.Issue{}, err
	}
	if err := c.users.Name(ctx, issuePeople(out)); err != nil {
		return projectentity.Issue{}, err
	}
	return out[0], nil
}

func (c *controller) DeleteIssue(ctx context.Context, ref projectentity.IssueRef) error {
	if ref.Version < 1 {
		return invalid("a delete sends the issue's version it was made from")
	}
	tctx, touched := projectrepo.WithTouchedIssues(ctx)
	if err := c.repo.DeleteIssue(tctx, c.change(ctx, ref.UserID, ref.TeamID, ref.IssueID, ref.Version)); err != nil {
		return fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionIssueDelete, ref.UserID, ref.TeamID, ref.IssueID, 0)
	// The issues it waited on, or that waited on it, lost it.
	for _, id := range touched.IDs() {
		c.emit(ctx, projectevent.ActionIssueSync, ref.UserID, ref.TeamID, id, 0)
	}
	return nil
}

// taskBody is the body of a task working on an issue: its identifier, a
// link to its page, and its description.
func (c *controller) taskBody(teamID int64, iss projectentity.Issue) string {
	var b strings.Builder
	b.WriteString(iss.Identifier + ": " + iss.Title + "\n\n")
	b.WriteString(c.origin + "/teams/" + monoflake.ID(teamID).String() + "/issues/" + iss.Identifier + "\n")
	if d := strings.TrimSpace(iss.Description); d != "" {
		b.WriteString("\n" + d + "\n")
	}
	return b.String()
}

func (c *controller) WorkOnIssue(ctx context.Context, req projectentity.WorkOnIssueRequest) (projectentity.WorkOnIssueResponse, error) {
	if req.WorkspaceID == 0 {
		return projectentity.WorkOnIssueResponse{}, invalid("name the workspace the task works in")
	}
	r, err := c.get(ctx, req.Ref)
	if err != nil {
		return projectentity.WorkOnIssueResponse{}, err
	}
	iss := issueEntity(r)
	t := addon.NewTask{UserID: req.Ref.UserID, WorkspaceID: req.WorkspaceID, Title: iss.Title, Body: c.taskBody(req.Ref.TeamID, iss),
		Assignee: req.Task.Assignee, BySupervisor: req.BySupervisor, AllowAllCommands: req.Task.AllowAllCommands, ClearContext: req.Task.ClearContext,
		ChosenAgent: req.Task.ChosenAgent, ChosenModel: req.Task.ChosenModel, ChosenEffort: req.Task.ChosenEffort}
	if strings.TrimSpace(req.Title) != "" {
		if t.Title, err = title(req.Title); err != nil {
			return projectentity.WorkOnIssueResponse{}, invalid("a task's title is 1 to 255 characters on one line")
		}
	}
	if req.Body != nil && strings.TrimSpace(*req.Body) != "" {
		t.Body = *req.Body
	}
	if t.Assignee == "" {
		t.Assignee = "agent"
	}
	work := &projectentity.IssueWork{TeamID: req.Ref.TeamID, IssueID: iss.ID, MaxWorkspaces: int64(c.caps.MaxWorkspacesPerProject)}
	created, err := c.createTask(ctx, t, c.storeWork(work))
	if err != nil {
		return projectentity.WorkOnIssueResponse{}, fromRepo(err)
	}
	if c.bodies != nil {
		c.bodies.FromBody(ctx, issuelink.Task{ID: created.ID, UserID: created.UserID, WorkspaceID: created.WorkspaceID, IssueID: iss.ID},
			c.caller(ctx).WorkspaceID, t.Body)
	}
	if work.MappedWorkspace != 0 {
		c.publish(ctx, projectevent.ActionProjectWorkspaceAdd, projectevent.ResourceTeamProject, req.Ref.UserID, req.Ref.TeamID, work.ProjectID, work.MappedWorkspace)
	}
	c.emit(ctx, projectevent.ActionIssueWorkOn, req.Ref.UserID, req.Ref.TeamID, iss.ID, req.WorkspaceID)
	out := projectentity.WorkOnIssueResponse{MappedWorkspace: work.MappedWorkspace, Task: projectentity.Task{
		ID: created.ID, UserID: created.UserID, WorkspaceID: created.WorkspaceID, Title: created.Title, Status: created.Status,
		Assignee: t.Assignee, CreatedAt: created.CreatedAt, UpdatedAt: created.UpdatedAt,
	}}
	w, err := c.repo.TeamWorkspaceInfo(ctx, req.WorkspaceID)
	if err != nil {
		return projectentity.WorkOnIssueResponse{}, err
	}
	out.Workspace = projectentity.TeamWorkspace{ID: w.ID, Name: w.Name, ForkOfID: w.ForkOfID, SharedName: w.SharedName, OwnerID: w.UserID}
	r, err = c.repo.GetIssue(ctx, req.Ref.UserID, req.Ref.TeamID, iss.ID)
	if err != nil {
		return projectentity.WorkOnIssueResponse{}, err
	}
	owner := people.Person{ID: w.UserID, Name: &out.Workspace.OwnerName, Picture: &out.Workspace.OwnerPicture}
	if out.Issue, err = c.detail(ctx, req.Ref.UserID, r, owner); err != nil {
		return projectentity.WorkOnIssueResponse{}, err
	}
	return out, nil
}

// storeWork saves a task working on the issue work names, in the
// transaction that saves the task, with the issue's task and its project's
// workspace, and fills in what it did.
func (c *controller) storeWork(work *projectentity.IssueWork) func(tx *gorm.DB, t addon.Task) error {
	return func(tx *gorm.DB, t addon.Task) error {
		// Paused: made by an agent of somebody who has left since.
		if t.Status != "notstarted" && t.Status != "paused" {
			return projectentity.ErrIssueTaskStatus
		}
		done, err := c.repo.StoreIssueTask(tx.Statement.Context, tx, t, projectrepo.IssueWork{
			TeamID: work.TeamID, IssueID: work.IssueID, MapID: c.nextID(), MaxWorkspaces: work.MaxWorkspaces, At: c.now(),
		})
		if err != nil {
			return err
		}
		work.MappedWorkspace, work.ProjectID = done.MappedWorkspace, done.ProjectID
		return nil
	}
}

func (c *controller) UnlinkTask(ctx context.Context, ref projectentity.IssueRef) error {
	if err := c.repo.UnlinkIssueTask(ctx, c.change(ctx, ref.UserID, ref.TeamID, ref.IssueID, 0), ref.ID); err != nil {
		return fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionIssueTaskUnlink, ref.UserID, ref.TeamID, ref.IssueID, 0)
	return nil
}

func (c *controller) ListHistory(ctx context.Context, ref projectentity.IssueRef) (projectentity.IssueActivityPage, error) {
	r, err := c.get(ctx, ref)
	if err != nil {
		return projectentity.IssueActivityPage{}, err
	}
	limit := pageLimit(ref.Limit)
	rows, err := c.repo.ListIssueActivities(ctx, r.ID, reach.LinkReader(ref.UserID, c.caller(ctx)), limit+1, ref.Cursor)
	if err != nil {
		return projectentity.IssueActivityPage{}, err
	}
	out := projectentity.IssueActivityPage{Activities: []projectentity.IssueActivity{}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.NextCursor = rows[limit-1].ID
	}
	if err := c.users.Name(ctx, activityPeople(rows)); err != nil {
		return projectentity.IssueActivityPage{}, err
	}
	for _, a := range rows {
		out.Activities = append(out.Activities, activityEntity(r.TeamKey, a))
	}
	return out, nil
}

// activityEntity is a history row, its values by name.
func activityEntity(key string, a projectrepo.IssueActivityRow) projectentity.IssueActivity {
	out := projectentity.IssueActivity{
		ID: a.ID, IssueID: a.IssueID, Action: projectmapper.FromIssueActionModelToEntity(a.Action),
		Actor:         projectentity.TeamOwner{UserID: a.ActorUserID, Name: a.ActorName, Picture: a.ActorPicture},
		ByWorkspaceID: a.ByWorkspaceID, Agent: a.AgentName, FromID: a.FromValue, ToID: a.ToValue,
		From: a.FromName, To: a.ToName, CreatedAt: a.CreatedAt,
	}
	switch a.Action {
	case projectmodel.IssueActionStatusChanged:
		out.From = projectmapper.FromIssueStatusModelToEntity(projectmodel.IssueStatus(a.FromValue)).String()
		out.To = projectmapper.FromIssueStatusModelToEntity(projectmodel.IssueStatus(a.ToValue)).String()
	case projectmodel.IssueActionPriorityChanged:
		out.From = projectmapper.FromIssuePriorityModelToEntity(projectmodel.IssuePriority(a.FromValue)).String()
		out.To = projectmapper.FromIssuePriorityModelToEntity(projectmodel.IssuePriority(a.ToValue)).String()
	case projectmodel.IssueActionParentChanged, projectmodel.IssueActionBlockedByAdded, projectmodel.IssueActionBlockedByRemoved,
		projectmodel.IssueActionBlocksAdded, projectmodel.IssueActionBlocksRemoved:
		// The other issue, by its identifier: a deleted one names none.
		out.From, out.To = "", ""
		if a.FromNumber != 0 {
			out.From = projectmapper.IssueIdentifier(key, a.FromNumber)
		}
		if a.ToNumber != 0 {
			out.To = projectmapper.IssueIdentifier(key, a.ToNumber)
		}
	case projectmodel.IssueActionTaskLinked, projectmodel.IssueActionTaskUnlinked:
		out.TaskID, out.TaskTitle, out.Workspace = a.ToValue, a.TaskTitle, a.TeamWorkspaceName
		if a.Action == projectmodel.IssueActionTaskUnlinked {
			out.TaskID = a.FromValue
		}
	case projectmodel.IssueActionLinkAdded, projectmodel.IssueActionLinkRemoved:
		out.LinkID, out.LinkTitle, out.LinkURL = a.ToValue, a.LinkTitle, a.LinkURL
		out.LinkKind = projectmapper.FromLinkKindModelToEntity(a.LinkKind)
		if a.Action == projectmodel.IssueActionLinkRemoved {
			out.LinkID = a.FromValue
		}
	}
	return out
}

// maxLinkTitle is the longest title a link is stored with, in characters.
const maxLinkTitle = 255

// linkTitle is a link's title on one line, at most maxLinkTitle characters:
// every run of spaces and control characters is one space.
func linkTitle(s string) string { return OneLine(s) }

// OneLine is s as a title is stored that is not refused: every run of spaces
// and control characters is one space, and at most maxLinkTitle characters.
func OneLine(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if utf8.RuneCountInString(s) > maxLinkTitle {
		s = string([]rune(s)[:maxLinkTitle])
	}
	return s
}

// linkModel is the link a request adds to issue r: a Pano doc, by its id or
// by its link on this server, or a URL, classified as the Links panel does.
// A link to the issue itself is refused.
func (c *controller) linkModel(req projectentity.AddIssueLinkRequest, r projectrepo.IssueRow) (projectmodel.IssueLink, error) {
	l := projectmodel.IssueLink{ID: c.nextID(), TeamID: r.TeamID, IssueID: r.ID, AddedByUserID: req.Ref.UserID, Title: linkTitle(req.Title)}
	docID := req.DocID
	switch {
	case (req.URL == "") == (docID == 0):
		return l, invalid("a link is a Pano doc or a URL")
	case req.URL != "":
		if !linkclass.Valid(req.URL) {
			return l, invalid("a link is an http or https URL of at most 2048 characters")
		}
		found, _ := linkclass.Classify(req.URL, req.Title, c.origins...)
		if found.Kind != linkclass.KindPano {
			own := linkclass.IssueKey(monoflake.ID(r.TeamID).String(), projectmapper.IssueIdentifier(r.TeamKey, r.Number))
			if found.Kind == linkclass.KindIssue && found.Key == own {
				return l, invalid("an issue does not link to itself")
			}
			l.Kind, l.Provider = projectmapper.FromLinkClassKindToLinkKindModel(found.Kind), projectmapper.FromLinkClassProviderToLinkProviderModel(found.Provider)
			l.URL, l.KeyHash = req.URL, linkclass.KeyHash(found.Key)
			if l.Title == "" {
				l.Title = linkTitle(found.Label)
			}
			if found.Kind == linkclass.KindTask {
				if id := monoflake.IDFromBase62(found.ID).Int64(); id > 0 {
					l.TargetID = id
				}
			}
			return l, nil
		}
		// A link to one of this server's Pano docs links the doc.
		if docID = monoflake.IDFromBase62(found.ID).Int64(); docID <= 0 {
			return l, invalid("the link names no Pano doc")
		}
	}
	l.Kind, l.Provider, l.TargetID = projectmodel.LinkKindPano, projectmodel.LinkProviderAgentRQ, docID
	l.KeyHash = linkclass.KeyHash(monoflake.ID(docID).String())
	return l, nil
}

func (c *controller) AddLink(ctx context.Context, req projectentity.AddIssueLinkRequest) (projectentity.IssueLink, error) {
	r, err := c.get(ctx, req.Ref)
	if err != nil {
		return projectentity.IssueLink{}, err
	}
	l, err := c.linkModel(req, r)
	if err != nil {
		return projectentity.IssueLink{}, err
	}
	now := c.now()
	l.ByWorkspaceID = c.caller(ctx).WorkspaceID
	share := teammodel.PanoDocShare{ID: c.nextID(), CreatedAt: now}
	act := teammodel.TeamManagementActivity{ID: c.nextID(), CreatedAt: now}
	row, err := c.addLink(ctx, l, share, act, now)
	if err != nil {
		return projectentity.IssueLink{}, fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionIssueLinkAdd, req.Ref.UserID, req.Ref.TeamID, r.ID, 0)
	links := []projectrepo.IssueLinkRow{row}
	// The link is stored: without a name rather than as one that failed.
	_ = c.users.Name(ctx, linkPeople(links))
	return issueLinkEntity(links[0]), nil
}

// addLink adds a link to a team's issue as a member, l.AddedByUserID, unless
// the issue shows it already. A link removed before is shown again, as
// theirs; a new one counts toward the cap (0 is none), under the issue's
// lock. A Pano doc is linked as on a project: their own is shared with the
// team in the same change (shareAct), anyone else's must be shared already.
// A history row records it.
func (c *controller) addLink(ctx context.Context, l projectmodel.IssueLink, share teammodel.PanoDocShare, shareAct teammodel.TeamManagementActivity, now time.Time) (out projectrepo.IssueLinkRow, err error) {
	err = c.repo.Transaction(ctx, func(tx projectrepo.Repository) error {
		if l.Kind == projectmodel.LinkKindPano {
			title, _, err := tx.LinkPanoDoc(ctx, l.TeamID, l.AddedByUserID, l.TargetID, now, share, shareAct)
			if err != nil {
				return err
			}
			if l.Title == "" {
				l.Title = title
			}
		} else if _, err := tx.GetTeamMember(ctx, l.TeamID, l.AddedByUserID); err != nil {
			return err
		}
		iss, err := tx.LockIssue(ctx, l.IssueID)
		if err != nil {
			return err
		}
		if iss.TeamID != l.TeamID {
			return coredb.ErrNotFound
		}
		old, err := tx.GetIssueLinkByKey(ctx, l.IssueID, l.KeyHash)
		switch {
		case err == nil && old.RemovedAt == nil:
			return projectrepo.ErrIssueLinkExists
		case err == nil:
			l.ID, l.Source = old.ID, projectmodel.IssueLinkSourceManual
			if err := tx.RestoreIssueLink(ctx, l); err != nil {
				return err
			}
		case !errors.Is(err, coredb.ErrNotFound):
			return err
		default:
			if max := int64(c.caps.MaxLinksPerIssue); max > 0 {
				n, err := tx.CountIssueLinks(ctx, l.IssueID)
				if err != nil {
					return err
				}
				if n >= max {
					return &projectrepo.ProjectCapReached{Cap: projectrepo.CapIssueLinks, Limit: max}
				}
			}
			l.Source, l.CreatedAt = projectmodel.IssueLinkSourceManual, now
			if l, err = tx.CreateIssueLink(ctx, l); err != nil {
				return err
			}
		}
		if err := tx.LogIssueLinkAdded(ctx, iss, l, now); err != nil {
			return err
		}
		out, err = tx.GetIssueLinkRow(ctx, l.ID, reach.LinkReader(l.AddedByUserID, c.caller(ctx)), now)
		return err
	})
	return out, err
}

func (c *controller) RemoveLink(ctx context.Context, ref projectentity.IssueRef) error {
	if err := c.repo.RemoveIssueLink(ctx, c.change(ctx, ref.UserID, ref.TeamID, ref.IssueID, 0), ref.ID); err != nil {
		return err
	}
	c.emit(ctx, projectevent.ActionIssueLinkRemove, ref.UserID, ref.TeamID, ref.IssueID, 0)
	return nil
}
