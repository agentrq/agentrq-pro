// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/golang/mock/gomock"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
)

// newStore is the repository inside a transaction creating a project or
// putting a workspace on one.
type newStore struct {
	capStore
	key      string // the team's
	forkOf   int64  // the workspace's parent
	hidden   bool   // the workspace's tasks, from the team
	on       bool   // the workspace, on the project already
	put      projectmodel.ProjectWorkspace
	projects int64
}

func (s *newStore) ClaimIssueKey(context.Context, int64, string) (bool, error) {
	return s.fail != "claim", s.step("claim")
}

func (s *newStore) ReadIssueKey(context.Context, int64) (string, error) {
	return s.key, s.step("key")
}

func (s *newStore) CountProjects(_ context.Context, _ int64, statuses []projectmodel.ProjectStatus) (int64, error) {
	if statuses == nil {
		return s.projects, s.step("count")
	}
	return s.has, s.step("countActive")
}

func (s *newStore) AddProject(context.Context, projectmodel.Project) error { return s.step("add") }

func (s *newStore) GetOwnWorkspace(_ context.Context, id, _ int64) (coremodel.Workspace, error) {
	return coremodel.Workspace{ID: id, ForkOfID: s.forkOf}, s.step("workspace")
}

func (s *newStore) LockOwnWorkspace(_ context.Context, workspaceID, userID int64) error {
	s.about("hold ", workspaceID, " ", userID)
	return s.step("hold")
}

func (s *newStore) WorkspaceSharedWithTasks(_ context.Context, teamID, workspaceID, userID int64) (bool, error) {
	s.about("shared ", teamID, " ", workspaceID, " ", userID)
	return !s.hidden, s.step("shared")
}

func (s *newStore) LockProject(_ context.Context, teamID, projectID int64) error {
	s.about("lock ", teamID, " ", projectID)
	return s.step("lock")
}

func (s *newStore) GetProjectWorkspace(_ context.Context, projectID, workspaceID int64) (projectrepo.ProjectWorkspaceRow, error) {
	s.about("on ", projectID, " ", workspaceID)
	if err := s.step("on"); err != nil {
		return projectrepo.ProjectWorkspaceRow{}, err
	}
	if s.on || s.put.ID != 0 {
		return projectrepo.ProjectWorkspaceRow{ProjectWorkspace: s.put}, nil
	}
	return projectrepo.ProjectWorkspaceRow{}, coredb.ErrNotFound
}

func (s *newStore) CountProjectWorkspaces(context.Context, int64) (int64, error) {
	return s.has, s.step("countOn")
}

func (s *newStore) CreateProjectWorkspace(_ context.Context, pw projectmodel.ProjectWorkspace) error {
	s.put = pw
	return s.step("put")
}

func inTransaction(t *testing.T, tx projectrepo.Repository, c Caps) *controller {
	t.Helper()
	r := NewMockRepository(gomock.NewController(t))
	r.EXPECT().Transaction(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, steps func(projectrepo.Repository) error) error { return steps(tx) })
	return &controller{repo: r, caps: c}
}

// full reports whether err is the refusal of one past a cap.
func full(err error, cap string, limit int64) bool {
	var c *projectrepo.ProjectCapReached
	return errors.As(err, &c) && c.Cap == cap && c.Limit == limit
}

// A project is made in one transaction: the team held, the member, the key,
// the caps, the lead, then the project, its workspace and its place.
func TestAProjectIsCreatedUnderTheTeamsLock(t *testing.T) {
	ongoing, closed, archived := projectmodel.ProjectStatusOngoing, projectmodel.ProjectStatusCompleted, projectmodel.ProjectStatusArchived
	caps := Caps{MaxProjectsPerTeam: 3, MaxActiveProjectsPerTeam: 2, MaxWorkspacesPerProject: 1}
	for name, c := range map[string]struct {
		issueKey, teamKey string
		status            projectmodel.ProjectStatus
		lead              int64
		leadErr           error // what looking the lead up answers
		workspace         bool
		projects, active  int64
		fail              string
		calls             string
		err               error
		cap               string
		limit             int64
		keySet            bool
	}{
		"a key set":        {issueKey: "ENG", status: closed, calls: "team member claim count add place read", keySet: true},
		"the team's key":   {teamKey: "ENG", status: closed, calls: "team member key count add place read"},
		"active":           {teamKey: "ENG", status: ongoing, calls: "team member key count countActive add place read"},
		"a lead":           {teamKey: "ENG", status: closed, lead: 8, calls: "team member key count member add place read"},
		"archived":         {teamKey: "ENG", status: archived, calls: "team member key count add read"},
		"with a workspace": {teamKey: "ENG", status: closed, workspace: true, calls: "team member key count add team member workspace hold shared lock on countOn put on place read"},
		"a lead outside":   {teamKey: "ENG", status: closed, lead: 8, leadErr: coredb.ErrNotFound, calls: "team member key count member", err: projectrepo.ErrLeadNotMember},
		"a failing lead":   {teamKey: "ENG", status: closed, lead: 8, leadErr: errDB, calls: "team member key count member", err: errDB},
		"no key":           {status: closed, calls: "team member key", err: projectrepo.ErrNoIssueKey},
		"full":             {teamKey: "ENG", status: closed, projects: 3, calls: "team member key count", cap: projectrepo.CapProjects, limit: 3},
		"full of active":   {teamKey: "ENG", status: ongoing, active: 2, calls: "team member key count countActive", cap: projectrepo.CapActiveProjects, limit: 2},
		"no team":          {fail: "team", calls: "team", err: errDB},
		"not a member":     {fail: "member", calls: "team member", err: errDB},
		"a failing claim":  {issueKey: "ENG", fail: "claim", calls: "team member claim", err: errDB},
		"a failing key":    {fail: "key", calls: "team member key", err: errDB},
		"a failing count":  {teamKey: "ENG", fail: "count", calls: "team member key count", err: errDB},
		"no active count":  {teamKey: "ENG", status: ongoing, fail: "countActive", calls: "team member key count countActive", err: errDB},
		"a failing store":  {teamKey: "ENG", status: closed, fail: "add", calls: "team member key count add", err: errDB},
		"no workspace":     {teamKey: "ENG", status: closed, workspace: true, fail: "workspace", calls: "team member key count add team member workspace", err: errDB},
		"no place":         {teamKey: "ENG", status: closed, fail: "place", calls: "team member key count add place", err: errDB},
	} {
		tx := &newStore{capStore: capStore{has: c.active, fail: c.fail, lead: c.leadErr}, key: c.teamKey, projects: c.projects}
		ctrl := inTransaction(t, tx, caps)
		var pw *projectmodel.ProjectWorkspace
		if c.workspace {
			pw = &projectmodel.ProjectWorkspace{ID: 4, WorkspaceID: 30}
		}
		_, keySet, err := ctrl.createProject(context.Background(),
			projectmodel.Project{ID: 5, TeamID: 1, CreatedByUserID: 7, Status: c.status, LeadUserID: c.lead}, c.issueKey, pw)
		switch {
		case c.cap != "":
			if !full(err, c.cap, c.limit) {
				t.Errorf("%s: %v", name, err)
			}
		case !errors.Is(err, c.err):
			t.Errorf("%s: %v, want %v", name, err, c.err)
		case keySet != c.keySet:
			t.Errorf("%s: key set %v", name, keySet)
		}
		if got := strings.Join(tx.calls, " "); got != c.calls {
			t.Errorf("%s: asked %q, want %q", name, got, c.calls)
		}
		if c.workspace && c.fail == "" && tx.put != (projectmodel.ProjectWorkspace{ID: 4, TeamID: 1, ProjectID: 5, WorkspaceID: 30, UserID: 7}) {
			t.Errorf("%s: put %+v", name, tx.put)
		}
	}
}

// A workspace is put on a project only when the team may read its tasks, and
// counted against the cap only when it is not on it yet; a fork's parent is
// the one put there.
func TestAWorkspaceIsPutOnAProjectUnderItsLocks(t *testing.T) {
	for name, c := range map[string]struct {
		forkOf     int64
		hidden, on bool
		has        int64
		fail       string
		calls      string
		err        error
		capped     bool
		workspace  int64
	}{
		"new":             {calls: "team member workspace hold shared lock on countOn put on", workspace: 30},
		"a fork":          {forkOf: 20, calls: "team member workspace hold shared lock on countOn put on", workspace: 20},
		"on it already":   {on: true, has: 1, calls: "team member workspace hold shared lock on"},
		"tasks hidden":    {hidden: true, calls: "team member workspace hold shared", err: projectrepo.ErrWorkspaceTasksHidden},
		"full":            {has: 1, calls: "team member workspace hold shared lock on countOn", capped: true},
		"no team":         {fail: "team", calls: "team", err: errDB},
		"not a member":    {fail: "member", calls: "team member", err: errDB},
		"not theirs":      {fail: "workspace", calls: "team member workspace", err: errDB},
		"gone meanwhile":  {fail: "hold", calls: "team member workspace hold", err: errDB},
		"a failing share": {fail: "shared", calls: "team member workspace hold shared", err: errDB},
		"no project":      {fail: "lock", calls: "team member workspace hold shared lock", err: errDB},
		"a failing look":  {fail: "on", calls: "team member workspace hold shared lock on", err: errDB},
		"a failing count": {fail: "countOn", calls: "team member workspace hold shared lock on countOn", err: errDB},
		"a failing store": {fail: "put", calls: "team member workspace hold shared lock on countOn put", err: errDB},
	} {
		tx := &newStore{capStore: capStore{has: c.has, fail: c.fail}, forkOf: c.forkOf, hidden: c.hidden, on: c.on}
		ctrl := inTransaction(t, tx, Caps{MaxWorkspacesPerProject: 1})
		row, err := ctrl.addWorkspace(context.Background(), projectmodel.ProjectWorkspace{ID: 4, TeamID: 1, ProjectID: 5, WorkspaceID: 30, UserID: 7})
		switch {
		case c.capped:
			if !full(err, projectrepo.CapProjectWorkspaces, 1) {
				t.Errorf("%s: %v", name, err)
			}
		case !errors.Is(err, c.err):
			t.Errorf("%s: %v, want %v", name, err, c.err)
		case c.workspace != 0 && row.WorkspaceID != c.workspace:
			t.Errorf("%s: put workspace %d, want %d", name, row.WorkspaceID, c.workspace)
		}
		// The one held, asked about and put there is the parent of a fork,
		// and everything is the workspace owner's, in the project's team.
		if c.workspace != 0 {
			w := c.workspace
			want := []string{"member 1 7", fmt.Sprint("hold ", w, " ", 7), fmt.Sprint("shared ", 1, " ", w, " ", 7), "lock 1 5",
				fmt.Sprint("on ", 5, " ", w), fmt.Sprint("on ", 5, " ", w)}
			if !slices.Equal(tx.asked, want) {
				t.Errorf("%s: asked about %q, want %q", name, tx.asked, want)
			}
		}
		if got := strings.Join(tx.calls, " "); got != c.calls {
			t.Errorf("%s: asked %q, want %q", name, got, c.calls)
		}
	}
}

// What writes a project or a milestone otherwise is held to a person's rules.
func TestCheck(t *testing.T) {
	good, bad := "Launch", ""
	if err := Check(projectentity.ProjectFields{Name: &good}); err != nil {
		t.Error(err)
	}
	if err := Check(projectentity.ProjectFields{Name: &bad}); err == nil {
		t.Error("a project with no name")
	}
	if err := CheckMilestone(projectentity.MilestoneFields{Name: &good}); err != nil {
		t.Error(err)
	}
	if err := CheckMilestone(projectentity.MilestoneFields{Name: &bad}); err == nil {
		t.Error("a milestone with no name")
	}
}
