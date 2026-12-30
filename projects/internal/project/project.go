// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package project runs a team's projects, their milestones, links and the
// workspaces working on them. The rules (NOTES.md):
//
//   - A project belongs to a team, and every member does everything to it; a
//     team or a project the caller cannot see is coredb.ErrNotFound.
//   - Every write names the version it read and is refused with
//     projectentity.TeamVersionError when another landed first; membership is read
//     in the write's own transaction.
//   - The caps are the admin's: projects and active projects per team,
//     milestones, links and workspaces per project, each counted under a
//     row lock, 0 for none.
//   - Linking a Pano doc you own shares it with the team in the same change;
//     removing the link leaves it shared.
//   - Only a workspace's owner puts it on a project or takes it off, and
//     only one shared with the team with its tasks visible.
package project

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectconfig"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/projects/internal/reach"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// Limits on a project's text, in characters (a description in bytes).
const (
	maxName        = 128
	maxSummary     = 255
	maxIcon        = 32
	maxTitle       = 255
	maxDescription = 64 << 10
	// DefaultLimit and MaxLimit are a search page's size.
	DefaultLimit = 20
	MaxLimit     = 50
)

// Controller runs a team's projects for one of its members.
type Controller interface {
	// SearchProjects is a page of the team's projects, with the team's caps.
	SearchProjects(ctx context.Context, req projectentity.SearchProjectsRequest) (projectentity.ProjectPage, error)
	GetProject(ctx context.Context, ref projectentity.ProjectRef) (projectentity.ProjectDetail, error)
	// CreateProject creates a project, setting the team's issue key in the
	// same change when the request names one and the team has none.
	CreateProject(ctx context.Context, req projectentity.CreateProjectRequest) (projectentity.ProjectDetail, error)
	UpdateProject(ctx context.Context, req projectentity.UpdateProjectRequest) (projectentity.Project, error)
	DeleteProject(ctx context.Context, ref projectentity.ProjectRef) error

	CreateMilestone(ctx context.Context, ref projectentity.ProjectRef, f projectentity.MilestoneFields) (projectentity.ProjectMilestone, error)
	UpdateMilestone(ctx context.Context, ref projectentity.ProjectRef, f projectentity.MilestoneFields) (projectentity.ProjectMilestone, error)
	DeleteMilestone(ctx context.Context, ref projectentity.ProjectRef) error

	AddLink(ctx context.Context, req projectentity.AddProjectLinkRequest) (projectentity.ProjectLink, error)
	RemoveLink(ctx context.Context, ref projectentity.ProjectRef) error

	// AddWorkspace and RemoveWorkspace put ref.ID, one of the caller's
	// workspaces, on the project or take it off.
	AddWorkspace(ctx context.Context, ref projectentity.ProjectRef) (projectentity.ProjectWorkspace, error)
	RemoveWorkspace(ctx context.Context, ref projectentity.ProjectRef) error

	// WorkspaceProjects is the projects the owner's workspace is on, its
	// parent's for a fork, archived ones included, in teams that may still
	// read the workspace's tasks; with milestones, each one's milestones.
	WorkspaceProjects(ctx context.Context, userID, workspaceID int64, milestones bool) ([]projectentity.WorkspaceProject, error)

	// IssueKey is the team's issue key, "" until a member sets it.
	IssueKey(ctx context.Context, userID, teamID int64) (string, error)
	// SetIssueKey sets the team's issue key, once: setting the key it has
	// changes nothing, and another is refused.
	SetIssueKey(ctx context.Context, userID, teamID int64, key string) (string, error)
}

// Repository is what the controller reads and writes.
type Repository interface {
	Transaction(ctx context.Context, steps func(projectrepo.Repository) error) error
	GetTeamMember(ctx context.Context, teamID, userID int64) (teammodel.TeamMember, error)
	GetIssueKey(ctx context.Context, userID, teamID int64) (string, error)
	SetIssueKey(ctx context.Context, userID, teamID int64, key string) (bool, error)
	ClaimIssueKey(ctx context.Context, teamID int64, key string) (bool, error)
	ReadIssueKey(ctx context.Context, teamID int64) (string, error)
	AddProject(ctx context.Context, p projectmodel.Project) error
	GetOwnWorkspace(ctx context.Context, workspaceID, userID int64) (coremodel.Workspace, error)
	LockOwnWorkspace(ctx context.Context, workspaceID, userID int64) error
	WorkspaceSharedWithTasks(ctx context.Context, teamID, workspaceID, userID int64) (bool, error)
	GetProjectWorkspace(ctx context.Context, projectID, workspaceID int64) (projectrepo.ProjectWorkspaceRow, error)
	CountProjectWorkspaces(ctx context.Context, projectID int64) (int64, error)
	CreateProjectWorkspace(ctx context.Context, pw projectmodel.ProjectWorkspace) error
	ListWorkspaceProjects(ctx context.Context, workspaceID, userID int64) ([]projectrepo.WorkspaceProjectRow, error)
	CanReadTasksInTeam(ctx context.Context, userID, teamID, workspaceID int64) (bool, error)
	GetProject(ctx context.Context, userID, teamID, projectID int64) (projectrepo.ProjectRow, error)
	SearchProjects(ctx context.Context, f projectrepo.ProjectFilter) ([]projectrepo.ProjectRow, error)
	CountTeamProjects(ctx context.Context, teamID int64) (int64, int64, error)
	LockTeam(ctx context.Context, teamID int64) error
	GetTeamProject(ctx context.Context, teamID, projectID int64) (projectmodel.Project, error)
	CountProjects(ctx context.Context, teamID int64, statuses []projectmodel.ProjectStatus) (int64, error)
	WriteProject(ctx context.Context, ch projectrepo.ProjectChange, columns map[string]any) error
	GetProjectRow(ctx context.Context, projectID int64) (projectrepo.ProjectRow, error)
	TakeProjectPlace(ctx context.Context, account, teamID int64) error
	DeleteProject(ctx context.Context, ch projectrepo.ProjectChange) error
	ListProjectMilestones(ctx context.Context, projectID int64) ([]projectmodel.ProjectMilestone, error)
	MilestoneIssueCounts(ctx context.Context, projectID int64) ([]projectrepo.MilestoneIssueCount, error)
	UpdateProjectMilestone(ctx context.Context, ch projectrepo.ProjectChange, columns map[string]any) (projectmodel.ProjectMilestone, error)
	DeleteProjectMilestone(ctx context.Context, ch projectrepo.ProjectChange) error
	ListProjectLinks(ctx context.Context, projectID, readerID int64, now time.Time) ([]projectrepo.ProjectLinkRow, error)
	RemoveProjectLink(ctx context.Context, ch projectrepo.ProjectChange) error
	ListProjectWorkspaces(ctx context.Context, projectID int64) ([]projectrepo.ProjectWorkspaceRow, error)
	RemoveProjectWorkspace(ctx context.Context, ch projectrepo.ProjectChange) error
	ProjectIssueCounts(ctx context.Context, projectIDs []int64) ([]projectrepo.ProjectIssueCount, error)
	ProjectWorkers(ctx context.Context, projectIDs []int64) ([]projectrepo.ProjectWorkerRow, error)
}

// Limiter holds back an account creating projects too fast.
type Limiter interface {
	AllowProject(userID int64) bool
}

// Caps are the admin's projects settings.
type Caps = projectconfig.ProjectCapSettings

// Params are a controller's dependencies.
type Params struct {
	Repository Repository
	// NextID is a new id.
	NextID func() int64
	// Events counts each change and tells the team's open pages of it.
	Events projectevent.Publisher
	// Caller is who makes the change a context carries.
	Caller  func(ctx context.Context) addon.Caller
	Limiter Limiter
	Caps    Caps
	// Users names the people the rows record; nil leaves the rows' names.
	Users people.Users
	// Origin is this server's, whose task, issue and Pano links are its own.
	Origin string
	// Origins are the server's other origins (Host.Origins): a link at any of
	// them is its own too.
	Origins []string
	// Now is the clock; nil is time.Now in UTC.
	Now func() time.Time
}

type controller struct {
	repo    Repository
	users   people.Users
	nextID  func() int64
	events  projectevent.Publisher
	caller  func(ctx context.Context) addon.Caller
	limiter Limiter
	caps    Caps
	origins []string
	now     func() time.Time
}

// New returns a projects controller.
func New(p Params) Controller {
	c := &controller{repo: p.Repository, users: p.Users, nextID: p.NextID, events: p.Events, caller: p.Caller, limiter: p.Limiter, caps: p.Caps,
		origins: linkclass.Origins(p.Origin, p.Origins), now: p.Now}
	if c.now == nil {
		c.now = func() time.Time { return time.Now().UTC() }
	}
	return c
}

func invalid(msg string) error {
	return &projectentity.TeamError{Kind: projectentity.TeamInvalid, Message: msg}
}

// fromRepo turns the repository's refusals into the person's errors.
func fromRepo(err error) error {
	var vc *coredb.TeamVersionConflict
	if errors.As(err, &vc) {
		return &projectentity.TeamVersionError{Version: vc.Current, Of: vc.Of}
	}
	var cr *projectrepo.ProjectCapReached
	if errors.As(err, &cr) {
		return &projectentity.TeamError{Kind: projectentity.TeamThrottled, Message: capMessage(cr)}
	}
	switch {
	case errors.Is(err, projectrepo.ErrNoIssueKey):
		return invalid("set the team's issue key first: 3 capital letters, like ENG")
	case errors.Is(err, projectrepo.ErrIssueKeySet):
		return &projectentity.TeamError{Kind: projectentity.TeamConflict, Message: "the team's issue key is set already and never changes"}
	case errors.Is(err, projectrepo.ErrLeadNotMember):
		return invalid("a project's lead is a member of the team")
	case errors.Is(err, projectrepo.ErrProjectLinkExists):
		return &projectentity.TeamError{Kind: projectentity.TeamConflict, Message: "the project has this link already"}
	case errors.Is(err, projectrepo.ErrWorkspaceTasksHidden):
		return invalid("share the workspace with the team, with its tasks visible, before adding it to a project")
	case errors.Is(err, projectrepo.ErrProjectWorkspaceInUse):
		return &projectentity.TeamError{Kind: projectentity.TeamConflict, Message: "a task in the workspace works on one of the project's issues: unlink it from the issue first"}
	}
	return err
}

// capMessage says which cap a change reached, and what frees room.
func capMessage(cr *projectrepo.ProjectCapReached) string {
	switch cr.Cap {
	case projectrepo.CapProjects:
		return "this team has reached its limit of " + limitOf(cr.Limit, "projects") + ": delete one first"
	case projectrepo.CapActiveProjects:
		return "this team has reached its limit of " + limitOf(cr.Limit, "active projects") + ": complete or archive one first"
	case projectrepo.CapProjectMilestones:
		return "this project has reached its limit of " + limitOf(cr.Limit, "milestones") + ": delete one first"
	case projectrepo.CapProjectLinks:
		return "this project has reached its limit of " + limitOf(cr.Limit, "links") + ": remove one first"
	}
	return "this project has reached its limit of " + limitOf(cr.Limit, "workspaces") + ": take one off it first"
}

// limitOf is a cap and what it counts, as said in a refusal: "1 link", not "1 links".
func limitOf(n int64, plural string) string {
	if n == 1 {
		return "1 " + strings.TrimSuffix(plural, "s")
	}
	return itoa(n) + " " + plural
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// emit publishes a change: the team's members are told on their account
// stream, and telemetry counts it. A change naming no project is the team's.
func (c *controller) emit(ctx context.Context, action projectevent.Action, userID, teamID, projectID, workspaceID int64) {
	resource, id := projectevent.ResourceTeamProject, projectID
	if projectID == 0 {
		resource, id = projectevent.ResourceTeam, teamID
	}
	c.events.Publish(ctx, projectevent.Event{
		Action: action, UserID: userID, WorkspaceID: workspaceID, TeamID: teamID, Resource: resource,
		ResourceID: id, Actor: projectevent.ActorOf(c.caller(ctx)),
	})
}

// oneLine is s trimmed, refused unless it is at most max characters on one
// line; empty is refused when required.
func oneLine(what, s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if (required && s == "") || utf8.RuneCountInString(s) > max || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		if required {
			return "", invalid("a " + what + " is 1 to " + itoa(int64(max)) + " characters on one line")
		}
		return "", invalid("a " + what + " is at most " + itoa(int64(max)) + " characters on one line")
	}
	return s, nil
}

// day is a calendar day as stored; "" clears it.
func day(what string, d projectentity.Day) (*time.Time, error) {
	if d == "" {
		return nil, nil
	}
	t := projectmapper.FromDayEntityToModel(d)
	if t == nil {
		return nil, invalid("a " + what + " is a calendar day, like 2027-01-15")
	}
	return t, nil
}

// checkDescription refuses a description over 64 KiB, or holding a NUL,
// which Postgres cannot store as text.
func checkDescription(d string) error {
	if len(d) > maxDescription {
		return invalid("a description is at most 64 KiB")
	}
	if strings.ContainsRune(d, 0) {
		return invalid("a description cannot hold a NUL character")
	}
	return nil
}

// Check is what is wrong with the fields as a person sends them, for what
// writes a project otherwise.
func Check(f projectentity.ProjectFields) error {
	_, err := projectColumns(f)
	return err
}

// CheckMilestone is Check for a milestone's.
func CheckMilestone(f projectentity.MilestoneFields) error {
	_, err := milestoneColumns(f)
	return err
}

// columns are the project columns the fields set, checked.
func projectColumns(f projectentity.ProjectFields) (map[string]any, error) {
	set := map[string]any{}
	if f.Name != nil {
		name, err := oneLine("project name", *f.Name, maxName, true)
		if err != nil {
			return nil, err
		}
		set["name"], set["name_key"] = name, strings.ToLower(name)
	}
	if f.Summary != nil {
		s, err := oneLine("summary", *f.Summary, maxSummary, false)
		if err != nil {
			return nil, err
		}
		set["summary"] = s
	}
	if f.Description != nil {
		if err := checkDescription(*f.Description); err != nil {
			return nil, err
		}
		set["description"] = *f.Description
	}
	if f.Icon != nil {
		s, err := oneLine("icon", *f.Icon, maxIcon, false)
		if err != nil {
			return nil, err
		}
		set["icon"] = s
	}
	if f.Color != nil {
		col, ok := projectentity.ParseProjectColor(*f.Color)
		if !ok {
			return nil, invalid("a project's color is gray, blue, purple, pink, red or sky")
		}
		set["color"] = projectmapper.FromProjectColorEntityToModel(col)
	}
	if f.Status != nil {
		st := projectentity.ParseProjectStatus(*f.Status)
		if st == projectentity.ProjectStatusUnknown {
			return nil, invalid("a project's status is backlog, notstarted, ongoing, blocked, completed, rejected or archived")
		}
		set["status"] = projectmapper.FromProjectStatusEntityToModel(st)
	}
	if f.Priority != nil {
		p, ok := projectentity.ParseIssuePriority(*f.Priority)
		if !ok {
			return nil, invalid("a priority is none, urgent, high, medium or low")
		}
		set["priority"] = projectmapper.FromIssuePriorityEntityToModel(p)
	}
	if f.LeadUserID != nil {
		set["lead_user_id"] = *f.LeadUserID
	}
	for col, d := range map[string]*projectentity.Day{"start_date": f.StartDate, "target_date": f.TargetDate} {
		if d == nil {
			continue
		}
		t, err := day(strings.ReplaceAll(col, "_", " "), *d)
		if err != nil {
			return nil, err
		}
		set[col] = t
	}
	if f.SortOrder != nil {
		set["sort_order"] = *f.SortOrder
	}
	return set, nil
}

// projectEntity is a row as a page shows it, once projectPeople are named.
func projectEntity(r projectrepo.ProjectRow) projectentity.Project {
	return projectmapper.FromProjectModelToProjectEntity(r.Project, "", "", "", "")
}

// maxWorking is how many of the people working on a project its row shows.
const maxWorking = 3

// withIssues fills in what the projects' rows show of their issues: the
// count of each status, progress (completed out of all but rejected), and
// the people working on them now, the latest active first.
func (c *controller) withIssues(ctx context.Context, ps []projectentity.Project) error {
	ids := make([]int64, len(ps))
	at := make(map[int64]int, len(ps))
	for i := range ps {
		ids[i], at[ps[i].ID] = ps[i].ID, i
		ps[i].Counts = map[projectentity.IssueStatus]int64{}
		ps[i].Working = projectentity.ProjectPeople{People: []projectentity.TeamOwner{}}
	}
	counts, err := c.repo.ProjectIssueCounts(ctx, ids)
	if err != nil {
		return err
	}
	for _, n := range counts {
		p := &ps[at[n.ProjectID]]
		st := projectmapper.FromIssueStatusModelToEntity(n.Status)
		p.Counts[st] += n.N
		switch st {
		case projectentity.IssueStatusRejected:
			p.Progress.Rejected += n.N
			continue
		case projectentity.IssueStatusCompleted:
			p.Progress.Completed += n.N
		}
		p.Progress.Total += n.N
	}
	workers, err := c.repo.ProjectWorkers(ctx, ids)
	if err != nil {
		return err
	}
	for _, w := range workers {
		p := &ps[at[w.ProjectID]]
		if p.Working.Total++; p.Working.Total <= maxWorking {
			p.Working.People = append(p.Working.People, projectentity.TeamOwner{UserID: w.UserID})
		}
	}
	return nil
}

// withMilestoneIssues fills in each of the project's milestones' progress,
// counted as withIssues counts a project's: done is completed, total all
// but rejected.
func (c *controller) withMilestoneIssues(ctx context.Context, projectID int64, ms []projectentity.ProjectMilestone) error {
	counts, err := c.repo.MilestoneIssueCounts(ctx, projectID)
	if err != nil {
		return err
	}
	at := make(map[int64]int, len(ms))
	for i := range ms {
		at[ms[i].ID] = i
		ms[i].Done, ms[i].Total = 0, 0
	}
	for _, n := range counts {
		i, ok := at[n.MilestoneID]
		if !ok || n.Status == projectmodel.IssueStatusRejected {
			continue
		}
		if n.Status == projectmodel.IssueStatusCompleted {
			ms[i].Done += n.N
		}
		ms[i].Total += n.N
	}
	return nil
}

// milestoneAnswer is a milestone just written, with its progress.
func (c *controller) milestoneAnswer(ctx context.Context, m projectmodel.ProjectMilestone) (projectentity.ProjectMilestone, error) {
	one := []projectentity.ProjectMilestone{projectmapper.FromProjectMilestoneModelToEntity(m)}
	if err := c.withMilestoneIssues(ctx, m.ProjectID, one); err != nil {
		return projectentity.ProjectMilestone{}, err
	}
	return one[0], nil
}

func (c *controller) projectCaps() projectentity.ProjectCaps {
	return projectentity.ProjectCaps{
		MaxMilestones: int64(c.caps.MaxMilestonesPerProject), MaxLinks: int64(c.caps.MaxLinksPerProject),
		MaxWorkspaces: int64(c.caps.MaxWorkspacesPerProject), MaxIssues: int64(c.caps.MaxIssuesPerProject),
		MaxLinksPerIssue: int64(c.caps.MaxLinksPerIssue), MaxBlockersPerIssue: int64(c.caps.MaxBlockersPerIssue),
	}
}

func (c *controller) SearchProjects(ctx context.Context, req projectentity.SearchProjectsRequest) (projectentity.ProjectPage, error) {
	if _, err := c.repo.GetTeamMember(ctx, req.TeamID, req.UserID); err != nil {
		return projectentity.ProjectPage{}, err
	}
	statuses := req.Statuses
	if len(statuses) == 0 {
		// Archived projects show only when asked for.
		statuses = []projectentity.ProjectStatus{projectentity.ProjectStatusBacklog, projectentity.ProjectStatusNotStarted, projectentity.ProjectStatusOngoing,
			projectentity.ProjectStatusBlocked, projectentity.ProjectStatusCompleted, projectentity.ProjectStatusRejected}
	}
	limit := req.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	rows, err := c.repo.SearchProjects(ctx, projectrepo.ProjectFilter{
		TeamID: req.TeamID, NameKey: strings.ToLower(strings.TrimSpace(req.Q)),
		Statuses: projectmapper.FromProjectStatusEntitiesToModels(statuses), Limit: limit + 1, After: req.Cursor,
	})
	if err != nil {
		return projectentity.ProjectPage{}, err
	}
	all, active, err := c.repo.CountTeamProjects(ctx, req.TeamID)
	if err != nil {
		return projectentity.ProjectPage{}, err
	}
	out := projectentity.ProjectPage{Projects: []projectentity.Project{}, Caps: projectentity.ProjectTeamCaps{
		MaxProjects: int64(c.caps.MaxProjectsPerTeam), MaxActiveProjects: int64(c.caps.MaxActiveProjectsPerTeam),
		ProjectCount: all, ActiveProjectCount: active,
	}}
	if len(rows) > limit {
		rows = rows[:limit]
		out.NextCursor = rows[limit-1].ID
	}
	for _, r := range rows {
		p := projectEntity(r)
		p.Description = ""
		out.Projects = append(out.Projects, p)
	}
	if err := c.withIssues(ctx, out.Projects); err != nil {
		return projectentity.ProjectPage{}, err
	}
	if err := c.users.Name(ctx, projectPeople(out.Projects)); err != nil {
		return projectentity.ProjectPage{}, err
	}
	return out, nil
}

// detail is a project with its milestones, links and workspaces. Everyone on
// it is named in one read.
func (c *controller) detail(ctx context.Context, userID int64, r projectrepo.ProjectRow) (projectentity.ProjectDetail, error) {
	out := projectentity.ProjectDetail{Project: projectEntity(r), Caps: c.projectCaps(),
		Milestones: []projectentity.ProjectMilestone{}, Links: []projectentity.ProjectLink{}, Workspaces: []projectentity.ProjectWorkspace{}}
	one := []projectentity.Project{out.Project}
	if err := c.withIssues(ctx, one); err != nil {
		return projectentity.ProjectDetail{}, err
	}
	out.Project = one[0]
	ms, err := c.repo.ListProjectMilestones(ctx, r.ID)
	if err != nil {
		return projectentity.ProjectDetail{}, err
	}
	for _, m := range ms {
		out.Milestones = append(out.Milestones, projectmapper.FromProjectMilestoneModelToEntity(m))
	}
	if err := c.withMilestoneIssues(ctx, r.ID, out.Milestones); err != nil {
		return projectentity.ProjectDetail{}, err
	}
	links, err := c.repo.ListProjectLinks(ctx, r.ID, reach.LinkReader(userID, c.caller(ctx)), c.now())
	if err != nil {
		return projectentity.ProjectDetail{}, err
	}
	ws, err := c.repo.ListProjectWorkspaces(ctx, r.ID)
	if err != nil {
		return projectentity.ProjectDetail{}, err
	}
	if err := c.users.Name(ctx, slices.Concat(ownPeople(&out.Project), linkPeople(links), workspacePeople(ws))); err != nil {
		return projectentity.ProjectDetail{}, err
	}
	for _, l := range links {
		out.Links = append(out.Links, projectmapper.FromProjectLinkModelToEntity(l.ProjectLink, l.AdderName, l.AdderPicture))
	}
	for _, w := range ws {
		out.Workspaces = append(out.Workspaces, projectmapper.FromProjectWorkspaceModelToEntity(w.ProjectWorkspace, w.Name, w.TeamWorkspaceID, w.SharedName, w.OwnerName, w.OwnerPicture))
	}
	return out, nil
}

func (c *controller) GetProject(ctx context.Context, ref projectentity.ProjectRef) (projectentity.ProjectDetail, error) {
	r, err := c.repo.GetProject(ctx, ref.UserID, ref.TeamID, ref.ProjectID)
	if err != nil {
		return projectentity.ProjectDetail{}, err
	}
	return c.detail(ctx, ref.UserID, r)
}

func (c *controller) IssueKey(ctx context.Context, userID, teamID int64) (string, error) {
	return c.repo.GetIssueKey(ctx, userID, teamID)
}

func (c *controller) SetIssueKey(ctx context.Context, userID, teamID int64, key string) (string, error) {
	if !validKey(key) {
		return "", invalid("an issue key is exactly 3 capital letters, like ENG")
	}
	set, err := c.repo.SetIssueKey(ctx, userID, teamID, key)
	if err != nil {
		return "", fromRepo(err)
	}
	if set {
		c.emit(ctx, projectevent.ActionTeamIssueKeySet, userID, teamID, 0, 0)
	}
	return key, nil
}

// validKey is a team's issue key: exactly 3 capital letters.
func validKey(k string) bool {
	if len(k) != 3 {
		return false
	}
	for _, r := range k {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func (c *controller) CreateProject(ctx context.Context, req projectentity.CreateProjectRequest) (projectentity.ProjectDetail, error) {
	if req.Fields.Name == nil {
		return projectentity.ProjectDetail{}, invalid("a project needs a name")
	}
	if req.IssueKey != "" && !validKey(req.IssueKey) {
		return projectentity.ProjectDetail{}, invalid("an issue key is exactly 3 capital letters, like ENG")
	}
	set, err := projectColumns(req.Fields)
	if err != nil {
		return projectentity.ProjectDetail{}, err
	}
	if c.limiter != nil && !c.limiter.AllowProject(req.UserID) {
		return projectentity.ProjectDetail{}, &projectentity.TeamError{Kind: projectentity.TeamThrottled, Message: "too many projects created at once: wait a minute and try again"}
	}
	now := c.now()
	p := projectmodel.Project{
		ID: c.nextID(), TeamID: req.TeamID, Status: projectmodel.ProjectStatusBacklog,
		CreatedByUserID: req.UserID, CreatedByWorkspaceID: c.caller(ctx).WorkspaceID, CreatedAt: now, UpdatedAt: now,
	}
	applyProjectColumns(&p, set)
	var pw *projectmodel.ProjectWorkspace
	if req.WorkspaceID != 0 {
		pw = &projectmodel.ProjectWorkspace{ID: c.nextID(), WorkspaceID: req.WorkspaceID, CreatedAt: now}
	}
	row, keySet, err := c.createProject(ctx, p, req.IssueKey, pw)
	if err != nil {
		return projectentity.ProjectDetail{}, fromRepo(err)
	}
	if keySet {
		c.emit(ctx, projectevent.ActionTeamIssueKeySet, req.UserID, req.TeamID, 0, 0)
	}
	c.emit(ctx, projectevent.ActionProjectCreate, req.UserID, req.TeamID, p.ID, 0)
	out, err := c.detail(ctx, req.UserID, row)
	if err != nil {
		return projectentity.ProjectDetail{}, err
	}
	// The workspace put on it, a fork's parent for a fork, as AddWorkspace
	// names the stored one.
	for _, w := range out.Workspaces {
		c.emit(ctx, projectevent.ActionProjectWorkspaceAdd, req.UserID, req.TeamID, p.ID, w.WorkspaceID)
	}
	return out, nil
}

// createProject creates a project as its creator, a member, under the team's
// lock, so two creations cannot both pass the caps: the team's projects and
// its active ones. With issueKey, the team's key is set in the same change
// when it has none, and keySet says so; without, a team with no key refuses
// it. pw's workspace, when there is one, is put on the project in the same
// transaction, so a workspace that may not work on it refuses the project
// too. One not made archived needs a place in the creator's organization,
// asked for last of all.
func (c *controller) createProject(ctx context.Context, p projectmodel.Project, issueKey string, pw *projectmodel.ProjectWorkspace) (out projectrepo.ProjectRow, keySet bool, err error) {
	err = c.repo.Transaction(ctx, func(tx projectrepo.Repository) error {
		if err := tx.LockTeam(ctx, p.TeamID); err != nil {
			return err
		}
		if _, err := tx.GetTeamMember(ctx, p.TeamID, p.CreatedByUserID); err != nil {
			return err
		}
		if issueKey != "" {
			var err error
			if keySet, err = tx.ClaimIssueKey(ctx, p.TeamID, issueKey); err != nil {
				return err
			}
		} else if key, err := tx.ReadIssueKey(ctx, p.TeamID); err != nil || key == "" {
			if err == nil {
				err = projectrepo.ErrNoIssueKey
			}
			return err
		}
		n, err := tx.CountProjects(ctx, p.TeamID, nil)
		if err != nil {
			return err
		}
		if max := int64(c.caps.MaxProjectsPerTeam); max > 0 && n >= max {
			return &projectrepo.ProjectCapReached{Cap: projectrepo.CapProjects, Limit: max}
		}
		if slices.Contains(projectmodel.ActiveProjectStatuses, p.Status) {
			if err := c.roomForActive(ctx, tx, p.TeamID); err != nil {
				return err
			}
		}
		if err := leadInTeam(ctx, tx, p.TeamID, p.LeadUserID); err != nil {
			return err
		}
		if err := tx.AddProject(ctx, p); err != nil {
			return err
		}
		if pw != nil {
			w := *pw
			w.TeamID, w.ProjectID, w.UserID = p.TeamID, p.ID, p.CreatedByUserID
			if _, err := c.putWorkspace(ctx, tx, w); err != nil {
				return err
			}
		}
		if p.Status != projectmodel.ProjectStatusArchived {
			if err := tx.TakeProjectPlace(ctx, p.CreatedByUserID, p.TeamID); err != nil {
				return err
			}
		}
		out, err = tx.GetProjectRow(ctx, p.ID)
		return err
	})
	return out, keySet, err
}

// roomForActive refuses one more active project when the team is at its cap
// of them (0 is none). The team's row is held.
func (c *controller) roomForActive(ctx context.Context, tx projectrepo.Repository, teamID int64) error {
	max := int64(c.caps.MaxActiveProjectsPerTeam)
	if max <= 0 {
		return nil
	}
	n, err := tx.CountProjects(ctx, teamID, projectmodel.ActiveProjectStatuses)
	if err != nil {
		return err
	}
	if n >= max {
		return &projectrepo.ProjectCapReached{Cap: projectrepo.CapActiveProjects, Limit: max}
	}
	return nil
}

// leadInTeam refuses a lead who is not in the team; 0 is no lead.
func leadInTeam(ctx context.Context, tx projectrepo.Repository, teamID, leadID int64) error {
	if leadID == 0 {
		return nil
	}
	_, err := tx.GetTeamMember(ctx, teamID, leadID)
	if errors.Is(err, coredb.ErrNotFound) {
		return projectrepo.ErrLeadNotMember
	}
	return err
}

// putWorkspace puts one of its owner's workspaces to work on a team's
// project, the parent for a fork, unless the project is at its cap of them
// (0 is none). The workspace must be the owner's, not archived, and shared
// with the team with its tasks visible, read under the team's lock and the
// workspace's, so a share ending, or the workspace archived or deleted,
// meanwhile cannot leave the row behind; then the project's lock for the
// cap. Adding it again changes nothing.
func (c *controller) putWorkspace(ctx context.Context, tx projectrepo.Repository, pw projectmodel.ProjectWorkspace) (out projectrepo.ProjectWorkspaceRow, err error) {
	if err := tx.LockTeam(ctx, pw.TeamID); err != nil {
		return out, err
	}
	if _, err := tx.GetTeamMember(ctx, pw.TeamID, pw.UserID); err != nil {
		return out, err
	}
	ws, err := tx.GetOwnWorkspace(ctx, pw.WorkspaceID, pw.UserID)
	if err != nil {
		return out, err
	}
	if ws.ForkOfID != 0 {
		pw.WorkspaceID = ws.ForkOfID
	}
	if err := tx.LockOwnWorkspace(ctx, pw.WorkspaceID, pw.UserID); err != nil {
		return out, err
	}
	shared, err := tx.WorkspaceSharedWithTasks(ctx, pw.TeamID, pw.WorkspaceID, pw.UserID)
	if err != nil {
		return out, err
	}
	if !shared {
		return out, projectrepo.ErrWorkspaceTasksHidden
	}
	if err := tx.LockProject(ctx, pw.TeamID, pw.ProjectID); err != nil {
		return out, err
	}
	if out, err = tx.GetProjectWorkspace(ctx, pw.ProjectID, pw.WorkspaceID); !errors.Is(err, coredb.ErrNotFound) {
		// Already on it, or a failed read.
		return out, err
	}
	if max := int64(c.caps.MaxWorkspacesPerProject); max > 0 {
		n, err := tx.CountProjectWorkspaces(ctx, pw.ProjectID)
		if err != nil {
			return out, err
		}
		if n >= max {
			return out, &projectrepo.ProjectCapReached{Cap: projectrepo.CapProjectWorkspaces, Limit: max}
		}
	}
	if err := tx.CreateProjectWorkspace(ctx, pw); err != nil {
		return out, err
	}
	return tx.GetProjectWorkspace(ctx, pw.ProjectID, pw.WorkspaceID)
}

// applyProjectColumns writes checked columns into a new project.
func applyProjectColumns(p *projectmodel.Project, set map[string]any) {
	for k, v := range set {
		switch k {
		case "name":
			p.Name = v.(string)
		case "name_key":
			p.NameKey = v.(string)
		case "summary":
			p.Summary = v.(string)
		case "description":
			p.Description = v.(string)
		case "icon":
			p.Icon = v.(string)
		case "color":
			p.Color = v.(projectmodel.ProjectColor)
		case "status":
			p.Status = v.(projectmodel.ProjectStatus)
		case "priority":
			p.Priority = v.(projectmodel.IssuePriority)
		case "lead_user_id":
			p.LeadUserID = v.(int64)
		case "start_date":
			p.StartDate = v.(*time.Time)
		case "target_date":
			p.TargetDate = v.(*time.Time)
		}
	}
}

func change(ref projectentity.ProjectRef, at time.Time) projectrepo.ProjectChange {
	return projectrepo.ProjectChange{TeamID: ref.TeamID, UserID: ref.UserID, ProjectID: ref.ProjectID, ID: ref.ID, Version: ref.Version, At: at}
}

func (c *controller) UpdateProject(ctx context.Context, req projectentity.UpdateProjectRequest) (projectentity.Project, error) {
	if req.Version < 1 {
		return projectentity.Project{}, invalid("a change sends the project's version it was made from")
	}
	set, err := projectColumns(req.Fields)
	if err != nil {
		return projectentity.Project{}, err
	}
	if len(set) == 0 {
		return projectentity.Project{}, invalid("the change sets nothing")
	}
	ref := projectentity.ProjectRef{UserID: req.UserID, TeamID: req.TeamID, ProjectID: req.ProjectID, Version: req.Version}
	row, err := c.writeProject(ctx, change(ref, c.now()), set)
	if err != nil {
		return projectentity.Project{}, fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionProjectUpdate, req.UserID, req.TeamID, req.ProjectID, 0)
	out := []projectentity.Project{projectEntity(row)}
	if err := c.withIssues(ctx, out); err != nil {
		return projectentity.Project{}, err
	}
	if err := c.users.Name(ctx, projectPeople(out)); err != nil {
		return projectentity.Project{}, err
	}
	return out[0], nil
}

// writeProject sets a project's columns from ch.Version, as a member. A
// status that makes it active again is counted against the team's active cap
// (0 is none) under the team's lock, taken first. One taken out of the
// archive needs a place in the user's organization, whose row is held last: the
// team's comes before it too, or an import that holds both waits for the
// project's while this waits for the organization's. A lead must be in the
// team, read under the same lock, so a removal cannot land between the check
// and the write.
func (c *controller) writeProject(ctx context.Context, ch projectrepo.ProjectChange, columns map[string]any) (out projectrepo.ProjectRow, err error) {
	status, setsStatus := columns["status"].(projectmodel.ProjectStatus)
	reopens := setsStatus && slices.Contains(projectmodel.ActiveProjectStatuses, status)
	lead, setsLead := columns["lead_user_id"].(int64)
	err = c.repo.Transaction(ctx, func(tx projectrepo.Repository) error {
		if setsStatus && status != projectmodel.ProjectStatusArchived || setsLead && lead != 0 {
			if err := tx.LockTeam(ctx, ch.TeamID); err != nil {
				return err
			}
		}
		if _, err := tx.GetTeamMember(ctx, ch.TeamID, ch.UserID); err != nil {
			return err
		}
		cur, err := tx.GetTeamProject(ctx, ch.TeamID, ch.ProjectID)
		if err != nil {
			return err
		}
		if reopens && !slices.Contains(projectmodel.ActiveProjectStatuses, cur.Status) {
			if err := c.roomForActive(ctx, tx, ch.TeamID); err != nil {
				return err
			}
		}
		if err := leadInTeam(ctx, tx, ch.TeamID, lead); err != nil {
			return err
		}
		if err := tx.WriteProject(ctx, ch, columns); err != nil {
			return err
		}
		if archived := projectmodel.ProjectStatusArchived; setsStatus && status != archived && cur.Status == archived {
			if err := tx.TakeProjectPlace(ctx, ch.UserID, ch.TeamID); err != nil {
				return err
			}
		}
		out, err = tx.GetProjectRow(ctx, ch.ProjectID)
		return err
	})
	return out, err
}

func (c *controller) DeleteProject(ctx context.Context, ref projectentity.ProjectRef) error {
	if ref.Version < 1 {
		return invalid("a delete sends the project's version it was made from")
	}
	tctx, touched := projectrepo.WithTouchedIssues(ctx)
	if err := c.repo.DeleteProject(tctx, change(ref, c.now())); err != nil {
		return fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionProjectDelete, ref.UserID, ref.TeamID, ref.ProjectID, 0)
	// Issues of other projects that waited on its issues, or that its issues
	// waited on, lost them.
	c.syncIssues(ctx, ref, touched.IDs())
	return nil
}

// milestoneColumns are the milestone columns the fields set, checked.
func milestoneColumns(f projectentity.MilestoneFields) (map[string]any, error) {
	set := map[string]any{}
	if f.Name != nil {
		name, err := oneLine("milestone name", *f.Name, maxName, true)
		if err != nil {
			return nil, err
		}
		set["name"] = name
	}
	if f.Description != nil {
		if err := checkDescription(*f.Description); err != nil {
			return nil, err
		}
		set["description"] = *f.Description
	}
	if f.TargetDate != nil {
		t, err := day("target date", *f.TargetDate)
		if err != nil {
			return nil, err
		}
		set["target_date"] = t
	}
	if f.SortOrder != nil {
		set["sort_order"] = *f.SortOrder
	}
	return set, nil
}

func (c *controller) CreateMilestone(ctx context.Context, ref projectentity.ProjectRef, f projectentity.MilestoneFields) (projectentity.ProjectMilestone, error) {
	if f.Name == nil {
		return projectentity.ProjectMilestone{}, invalid("a milestone needs a name")
	}
	set, err := milestoneColumns(f)
	if err != nil {
		return projectentity.ProjectMilestone{}, err
	}
	now := c.now()
	m := projectmodel.ProjectMilestone{ID: c.nextID(), TeamID: ref.TeamID, ProjectID: ref.ProjectID, Name: set["name"].(string), CreatedAt: now, UpdatedAt: now}
	if d, ok := set["description"].(string); ok {
		m.Description = d
	}
	if t, ok := set["target_date"].(*time.Time); ok {
		m.TargetDate = t
	}
	m, err = c.addMilestone(ctx, m, ref.UserID)
	if err != nil {
		return projectentity.ProjectMilestone{}, fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionProjectMilestoneCreate, ref.UserID, ref.TeamID, ref.ProjectID, 0)
	// A new milestone has no issues yet: its progress is 0 / 0.
	return projectmapper.FromProjectMilestoneModelToEntity(m), nil
}

// addMilestone adds m to a team's project as a member, last, unless the
// project is at its cap (0 is none), counted under the project's lock so that
// two changes at once do not both take the last place.
func (c *controller) addMilestone(ctx context.Context, m projectmodel.ProjectMilestone, userID int64) (projectmodel.ProjectMilestone, error) {
	err := c.repo.Transaction(ctx, func(tx projectrepo.Repository) error {
		if _, err := tx.GetTeamMember(ctx, m.TeamID, userID); err != nil {
			return err
		}
		if err := tx.LockProject(ctx, m.TeamID, m.ProjectID); err != nil {
			return err
		}
		if max := int64(c.caps.MaxMilestonesPerProject); max > 0 {
			n, err := tx.CountProjectMilestones(ctx, m.ProjectID)
			if err != nil {
				return err
			}
			if n >= max {
				return &projectrepo.ProjectCapReached{Cap: projectrepo.CapProjectMilestones, Limit: max}
			}
		}
		var err error
		m, err = tx.AddProjectMilestone(ctx, m)
		return err
	})
	return m, err
}

func (c *controller) UpdateMilestone(ctx context.Context, ref projectentity.ProjectRef, f projectentity.MilestoneFields) (projectentity.ProjectMilestone, error) {
	if ref.Version < 1 {
		return projectentity.ProjectMilestone{}, invalid("a change sends the milestone's version it was made from")
	}
	set, err := milestoneColumns(f)
	if err != nil {
		return projectentity.ProjectMilestone{}, err
	}
	if len(set) == 0 {
		return projectentity.ProjectMilestone{}, invalid("the change sets nothing")
	}
	m, err := c.repo.UpdateProjectMilestone(ctx, change(ref, c.now()), set)
	if err != nil {
		return projectentity.ProjectMilestone{}, fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionProjectMilestoneUpdate, ref.UserID, ref.TeamID, ref.ProjectID, 0)
	return c.milestoneAnswer(ctx, m)
}

func (c *controller) DeleteMilestone(ctx context.Context, ref projectentity.ProjectRef) error {
	if ref.Version < 1 {
		return invalid("a delete sends the milestone's version it was made from")
	}
	tctx, touched := projectrepo.WithTouchedIssues(ctx)
	if err := c.repo.DeleteProjectMilestone(tctx, change(ref, c.now())); err != nil {
		return fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionProjectMilestoneDelete, ref.UserID, ref.TeamID, ref.ProjectID, 0)
	// Its issues lost it.
	c.syncIssues(ctx, ref, touched.IDs())
	return nil
}

// syncIssues tells the team the issues changed, so their pages read them
// again. Not counted by telemetry.
func (c *controller) syncIssues(ctx context.Context, ref projectentity.ProjectRef, ids []int64) {
	for _, id := range ids {
		c.events.Publish(ctx, projectevent.Event{
			Action: projectevent.ActionIssueSync, UserID: ref.UserID, TeamID: ref.TeamID, Resource: projectevent.ResourceTeamIssue,
			ResourceID: id, Actor: projectevent.ActorHuman,
		})
	}
}

// cut is s at most n characters.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// oneLineTitle is a link's title on one line: every run of spaces and
// control characters is one space.
func oneLineTitle(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

// linkModel is the link a request adds: a Pano doc, by its id or by its
// link on this server, or a URL, classified as the Links panel does.
func (c *controller) linkModel(req projectentity.AddProjectLinkRequest) (projectmodel.ProjectLink, error) {
	l := projectmodel.ProjectLink{ID: c.nextID(), TeamID: req.Ref.TeamID, ProjectID: req.Ref.ProjectID, UserID: req.Ref.UserID,
		Title: cut(oneLineTitle(req.Title), maxTitle)}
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
			l.Kind, l.Provider = projectmapper.FromLinkClassKindToLinkKindModel(found.Kind), projectmapper.FromLinkClassProviderToLinkProviderModel(found.Provider)
			l.URL, l.KeyHash = req.URL, linkclass.KeyHash(found.Key)
			if l.Title == "" {
				l.Title = cut(found.Label, maxTitle)
			}
			// A task's link names it, so the list shows its title.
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

func (c *controller) AddLink(ctx context.Context, req projectentity.AddProjectLinkRequest) (projectentity.ProjectLink, error) {
	l, err := c.linkModel(req)
	if err != nil {
		return projectentity.ProjectLink{}, err
	}
	now := c.now()
	l.CreatedAt, l.ByWorkspaceID = now, c.caller(ctx).WorkspaceID
	share := teammodel.PanoDocShare{ID: c.nextID(), CreatedAt: now}
	act := teammodel.TeamManagementActivity{ID: c.nextID(), CreatedAt: now}
	row, err := c.addLink(ctx, l, share, act, now)
	if err != nil {
		return projectentity.ProjectLink{}, fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionProjectLinkAdd, req.Ref.UserID, req.Ref.TeamID, req.Ref.ProjectID, 0)
	// The link is stored: without a name rather than as one that failed.
	_ = c.users.Name(ctx, []people.Person{{ID: row.UserID, Name: &row.AdderName, Picture: &row.AdderPicture}})
	return projectmapper.FromProjectLinkModelToEntity(row.ProjectLink, row.AdderName, row.AdderPicture), nil
}

// addLink adds a link to a team's project as its adder, a member, last,
// unless the project has it or is at its cap (0 is none), counted under the
// project's lock. A Pano doc is linked only if it has not expired at now, and
// is the adder's own or shared with the team; their own is shared with the
// team in the same change, recorded with shareAct.
func (c *controller) addLink(ctx context.Context, l projectmodel.ProjectLink, share teammodel.PanoDocShare, shareAct teammodel.TeamManagementActivity, now time.Time) (out projectrepo.ProjectLinkRow, err error) {
	err = c.repo.Transaction(ctx, func(tx projectrepo.Repository) error {
		if l.Kind == projectmodel.LinkKindPano {
			title, _, err := tx.LinkPanoDoc(ctx, l.TeamID, l.UserID, l.TargetID, now, share, shareAct)
			if err != nil {
				return err
			}
			if l.Title == "" {
				l.Title = title
			}
		} else if _, err := tx.GetTeamMember(ctx, l.TeamID, l.UserID); err != nil {
			return err
		}
		if err := tx.LockProject(ctx, l.TeamID, l.ProjectID); err != nil {
			return err
		}
		// One the project has is that, not a cap reached.
		has, err := tx.ProjectHasLink(ctx, l.ProjectID, l.KeyHash)
		if err != nil {
			return err
		}
		if has {
			return projectrepo.ErrProjectLinkExists
		}
		if max := int64(c.caps.MaxLinksPerProject); max > 0 {
			n, err := tx.CountProjectLinks(ctx, l.ProjectID)
			if err != nil {
				return err
			}
			if n >= max {
				return &projectrepo.ProjectCapReached{Cap: projectrepo.CapProjectLinks, Limit: max}
			}
		}
		out, err = tx.AddProjectLink(ctx, l, reach.LinkReader(l.UserID, c.caller(ctx)), now)
		return err
	})
	return out, err
}

func (c *controller) RemoveLink(ctx context.Context, ref projectentity.ProjectRef) error {
	if err := c.repo.RemoveProjectLink(ctx, change(ref, c.now())); err != nil {
		return err
	}
	c.emit(ctx, projectevent.ActionProjectLinkRemove, ref.UserID, ref.TeamID, ref.ProjectID, 0)
	return nil
}

func (c *controller) AddWorkspace(ctx context.Context, ref projectentity.ProjectRef) (projectentity.ProjectWorkspace, error) {
	id := c.nextID()
	row, err := c.addWorkspace(ctx, projectmodel.ProjectWorkspace{
		ID: id, TeamID: ref.TeamID, ProjectID: ref.ProjectID, WorkspaceID: ref.ID, UserID: ref.UserID, CreatedAt: c.now(),
	})
	if err != nil {
		return projectentity.ProjectWorkspace{}, fromRepo(err)
	}
	if row.ID == id {
		// Not when it was on the project already: nothing changed.
		c.emit(ctx, projectevent.ActionProjectWorkspaceAdd, ref.UserID, ref.TeamID, ref.ProjectID, row.WorkspaceID)
	}
	// The workspace is added: without a name rather than as one that failed.
	_ = c.users.Name(ctx, []people.Person{{ID: row.UserID, Name: &row.OwnerName, Picture: &row.OwnerPicture}})
	return projectmapper.FromProjectWorkspaceModelToEntity(row.ProjectWorkspace, row.Name, row.TeamWorkspaceID, row.SharedName, row.OwnerName, row.OwnerPicture), nil
}

// addWorkspace is putWorkspace in a transaction of its own.
func (c *controller) addWorkspace(ctx context.Context, pw projectmodel.ProjectWorkspace) (out projectrepo.ProjectWorkspaceRow, err error) {
	err = c.repo.Transaction(ctx, func(tx projectrepo.Repository) error {
		out, err = c.putWorkspace(ctx, tx, pw)
		return err
	})
	return out, err
}

func (c *controller) RemoveWorkspace(ctx context.Context, ref projectentity.ProjectRef) error {
	if err := c.repo.RemoveProjectWorkspace(ctx, change(ref, c.now())); err != nil {
		return fromRepo(err)
	}
	c.emit(ctx, projectevent.ActionProjectWorkspaceRemove, ref.UserID, ref.TeamID, ref.ProjectID, ref.ID)
	return nil
}

func (c *controller) WorkspaceProjects(ctx context.Context, userID, workspaceID int64, milestones bool) ([]projectentity.WorkspaceProject, error) {
	rows, err := c.repo.ListWorkspaceProjects(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	readable := map[int64]bool{}
	out := []projectentity.WorkspaceProject{}
	for _, r := range rows {
		ok, seen := readable[r.TeamID]
		if !seen {
			if ok, err = c.repo.CanReadTasksInTeam(ctx, userID, r.TeamID, workspaceID); err != nil {
				return nil, err
			}
			readable[r.TeamID] = ok
		}
		if !ok {
			continue
		}
		wp := projectentity.WorkspaceProject{Project: projectEntity(projectrepo.ProjectRow{Project: r.Project}), TeamKey: r.TeamKey}
		if milestones {
			ms, err := c.repo.ListProjectMilestones(ctx, r.ID)
			if err != nil {
				return nil, err
			}
			wp.Milestones = make([]projectentity.ProjectMilestone, len(ms))
			for i, m := range ms {
				wp.Milestones[i] = projectmapper.FromProjectMilestoneModelToEntity(m)
			}
		}
		out = append(out, wp)
	}
	return out, nil
}
