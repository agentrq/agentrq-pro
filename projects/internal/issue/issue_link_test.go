// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/golang/mock/gomock"
	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

func linkReq(issueID int64, url string) projectentity.AddIssueLinkRequest {
	return projectentity.AddIssueLinkRequest{Ref: ref(issueID), URL: url}
}

func TestIssueLinksByHand(t *testing.T) {
	f := newFixture(t)
	f.db.Create(&coremodel.PanoDoc{ID: 70, UserID: alice, Title: "plan", ExpiresAt: t0.AddDate(0, 0, 1)})
	f.db.Create(&coremodel.PanoDoc{ID: 71, UserID: bob, Title: "spec", ExpiresAt: t0.AddDate(0, 0, 1)})
	iss := f.create(t, "Links", nil).Issue
	f.events.take()
	ctx := withCaller(f.ctx, addon.Caller{Origin: "mcp", WorkspaceID: backend})

	req := linkReq(iss.ID, "https://github.com/o/r/pull/12")
	req.Title = "  Fix\n\tlogin  "
	pr, err := f.c.AddLink(ctx, req)
	if err != nil || pr.Kind != projectentity.LinkKindPullRequest || pr.Title != "Fix login" || pr.Source != projectentity.IssueLinkSourceManual ||
		pr.ByWorkspaceID != backend || pr.AddedBy.Name != "Alice" {
		t.Fatalf("a PR: %+v %v", pr, err)
	}
	if got := f.events.take(); got != "issue_link_add team_issue:"+itoa(iss.ID)+" team:1 ws:0" {
		t.Errorf("events %q", got)
	}
	// The label names it when no title is given.
	gl, err := f.c.AddLink(f.ctx, linkReq(iss.ID, "https://gitlab.com/g/p/-/merge_requests/3"))
	if err != nil || gl.Title != "p!3" {
		t.Errorf("an MR: %+v %v", gl, err)
	}
	// A task here keeps its id.
	task, err := f.c.AddLink(f.ctx, linkReq(iss.ID, origin+"/workspaces/w/tasks/"+monoflake.ID(77).String()))
	if err != nil || task.TaskID != 77 || task.Kind != projectentity.LinkKindTask {
		t.Errorf("a task: %+v %v", task, err)
	}
	// Her own doc, by its link, is shared with the team as it is linked.
	var logged bytes.Buffer
	oldLog := zlog.Logger
	zlog.Logger = zerolog.New(&logged)
	plan, err := f.c.AddLink(f.ctx, linkReq(iss.ID, origin+"/pano/"+monoflake.ID(70).String()))
	zlog.Logger = oldLog
	if err != nil || plan.DocID != 70 || plan.Title != "plan" || plan.URL != "" {
		t.Errorf("her doc: %+v %v", plan, err)
	}
	// Sharing a doc is a person's choice, as AgentRQ's own share is: not audited.
	if s := logged.String(); strings.Contains(s, `"audit":1`) {
		t.Errorf("the share was audited: %s", s)
	}
	if got := f.events.take(); got != "issue_link_add team_issue:"+itoa(iss.ID)+" team:1 ws:0,issue_link_add team_issue:"+itoa(iss.ID)+" team:1 ws:0,issue_link_add team_issue:"+itoa(iss.ID)+" team:1 ws:0" {
		t.Errorf("events %q", got)
	}
	// Bob's doc, by its id, is not shared.
	if _, err := f.c.AddLink(f.ctx, projectentity.AddIssueLinkRequest{Ref: ref(iss.ID), DocID: 71}); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("his doc: %v", err)
	}
	// Again.
	if _, err := f.c.AddLink(f.ctx, linkReq(iss.ID, "https://github.com/o/r/pull/12/files")); !teamErr(err, projectentity.TeamConflict, "has this link") {
		t.Errorf("again: %v", err)
	}

	d, err := f.c.GetIssue(f.ctx, ref(iss.ID))
	if err != nil || len(d.Links) != 4 || d.Links[0].ID != pr.ID {
		t.Fatalf("detail links %+v %v", d.Links, err)
	}

	rm := ref(iss.ID)
	rm.ID = pr.ID
	if err := f.c.RemoveLink(f.ctx, rm); err != nil {
		t.Fatal(err)
	}
	if got := f.events.take(); got != "issue_link_remove team_issue:"+itoa(iss.ID)+" team:1 ws:0" {
		t.Errorf("events %q", got)
	}
	if err := f.c.RemoveLink(f.ctx, rm); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
	h, err := f.c.ListHistory(f.ctx, ref(iss.ID))
	if err != nil {
		t.Fatal(err)
	}
	var added, removed bool
	for _, a := range h.Activities {
		switch a.Action {
		case projectentity.IssueActionLinkAdded:
			added = added || (a.LinkID == pr.ID && a.LinkKind == projectentity.LinkKindPullRequest && a.LinkTitle == "Fix login")
		case projectentity.IssueActionLinkRemoved:
			removed = a.LinkID == pr.ID && a.LinkURL == "https://github.com/o/r/pull/12"
		}
	}
	if !added || !removed {
		t.Errorf("history %+v", h.Activities)
	}
}

// A link at the server's other origin is its own; one at another region's
// is a page elsewhere.
func TestIssueLinksAtEveryOwnOrigin(t *testing.T) {
	f := newFixture(t)
	iss := f.create(t, "Links", nil).Issue
	home, err := f.c.AddLink(f.ctx, linkReq(iss.ID, homeOrigin+"/workspaces/w/tasks/"+monoflake.ID(78).String()))
	if err != nil || home.TaskID != 78 || home.Kind != projectentity.LinkKindTask {
		t.Errorf("a task at the home origin: %+v %v", home, err)
	}
	eu, err := f.c.AddLink(f.ctx, linkReq(iss.ID, "https://eu.agentrq.example/workspaces/w/tasks/"+monoflake.ID(79).String()))
	if err != nil || eu.TaskID != 0 || eu.Kind != projectentity.LinkKindExternal {
		t.Errorf("a task in another region: %+v %v", eu, err)
	}
}

// A linked task in a workspace the team may not read is named to its owner,
// not to a teammate, nor to an agent of the owner's, the supervisor included.
func TestIssueTaskLinkIsNamedToItsOwner(t *testing.T) {
	const unshared = 7700
	f := newFixture(t)
	iss := f.create(t, "Links", nil).Issue
	ref := ref(iss.ID)
	if err := f.db.Create(&coremodel.Workspace{ID: unshared, UserID: alice, Name: "unshared"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&coremodel.Task{ID: 78, UserID: alice, WorkspaceID: unshared, Title: "Fix login", Status: "ongoing", CreatedAt: t0, UpdatedAt: t0}).Error; err != nil {
		t.Fatal(err)
	}
	id := monoflake.ID(78).String()
	link, err := f.c.AddLink(f.ctx, linkReq(iss.ID, origin+"/workspaces/"+monoflake.ID(unshared).String()+"/tasks/"+id))
	if err != nil || link.Title != "Fix login" {
		t.Errorf("added: %q, %v", link.Title, err)
	}
	agent := withCaller(f.ctx, addon.Caller{Origin: "mcp", WorkspaceID: backend})
	supervisor := withCaller(f.ctx, addon.Caller{Origin: "mcp"})
	for name, tc := range map[string]struct {
		ctx  context.Context
		user int64
		want string
	}{"its owner": {f.ctx, alice, "Fix login"}, "a teammate": {f.ctx, bob, id}, "an agent": {agent, alice, id}, "her supervisor": {supervisor, alice, id}} {
		at := ref
		at.UserID = tc.user
		d, err := f.c.GetIssue(tc.ctx, at)
		if err != nil || len(d.Links) != 1 || d.Links[0].Title != tc.want {
			t.Errorf("%s: %+v, %v; want %q", name, d.Links, err, tc.want)
		}
		h, err := f.c.ListHistory(tc.ctx, at)
		if last := len(h.Activities) - 1; err != nil || last < 0 || h.Activities[last].LinkTitle != tc.want {
			t.Errorf("%s: history %+v, %v; want %q", name, h.Activities, err, tc.want)
		}
	}
}

func TestIssueLinkRequestsAreChecked(t *testing.T) {
	f := newFixture(t)
	iss := f.create(t, "Checked", nil).Issue
	for want, req := range map[string]projectentity.AddIssueLinkRequest{
		"a Pano doc or a URL":     {Ref: ref(iss.ID)},
		"a Pano doc or a URL ":    {Ref: ref(iss.ID), URL: "https://x.io", DocID: 4},
		"http or https":           linkReq(iss.ID, "ftp://x.io"),
		"does not link to itself": linkReq(iss.ID, origin+"/teams/"+monoflake.ID(1).String()+"/issues/"+iss.Identifier),
		"names no Pano doc":       linkReq(iss.ID, origin+"/pano/0"),
	} {
		if _, err := f.c.AddLink(f.ctx, req); !teamErr(err, projectentity.TeamInvalid, strings.TrimSpace(want)) {
			t.Errorf("%s: %v", want, err)
		}
	}
	// Another issue's page is a link like any other.
	other := f.create(t, "Other", nil).Issue
	if _, err := f.c.AddLink(f.ctx, linkReq(iss.ID, origin+"/teams/"+monoflake.ID(1).String()+"/issues/"+other.Identifier)); err != nil {
		t.Errorf("another issue: %v", err)
	}
	if _, err := f.c.AddLink(f.ctx, linkReq(999, "https://x.io")); !errors.Is(err, projectentity.ErrNotFound) {
		t.Errorf("no issue: %v", err)
	}
	if got := linkTitle(strings.Repeat("é", 300)); len([]rune(got)) != maxLinkTitle {
		t.Errorf("a long title is %d characters", len([]rune(got)))
	}
}

func TestIssueLinkRefusals(t *testing.T) {
	if got := fromRepo(&projectrepo.ProjectCapReached{Cap: projectrepo.CapIssueLinks, Limit: 4}); !teamErr(got, projectentity.TeamThrottled, "limit of 4 links") {
		t.Errorf("the cap: %v", got)
	}
	if got := fromRepo(projectrepo.ErrIssueLinkExists); !teamErr(got, projectentity.TeamConflict, "has this link") {
		t.Errorf("exists: %v", got)
	}
}

func TestIssueLinkRepositoryFailures(t *testing.T) {
	ctx := context.Background()
	row := projectrepo.IssueRow{Issue: projectmodel.Issue{ID: 5, TeamID: 1, ProjectID: project, Version: 1}, TeamKey: "ENG"}
	any := gomock.Any()
	for name, c := range map[string]struct {
		expect func(m *MockRepository)
		call   func(c Controller) error
	}{
		"get, the links": {func(m *MockRepository) {
			m.EXPECT().GetIssue(any, any, any, any).Return(row, nil)
			m.EXPECT().SearchIssues(any, any).Return(nil, nil)
			m.EXPECT().CountSubIssues(any, any).Return(nil, nil).AnyTimes()
			m.EXPECT().CountIssueTasks(any, any).Return(nil, nil).AnyTimes()
			m.EXPECT().ListIssueBlockers(any, any).Return(nil, nil, nil)
			m.EXPECT().ListIssueTasks(any, any).Return(nil, nil)
			m.EXPECT().ListIssueLinks(any, any, any, any).Return(nil, errDB)
		}, func(c Controller) error { _, err := c.GetIssue(ctx, ref(5)); return err }},
		"add, the issue": {func(m *MockRepository) {
			m.EXPECT().GetIssue(any, any, any, any).Return(projectrepo.IssueRow{}, errDB)
		}, func(c Controller) error { _, err := c.AddLink(ctx, linkReq(5, "https://x.io")); return err }},
		"add, the link": {func(m *MockRepository) {
			m.EXPECT().GetIssue(any, any, any, any).Return(row, nil)
			m.EXPECT().Transaction(any, any).Return(errDB)
		}, func(c Controller) error { _, err := c.AddLink(ctx, linkReq(5, "https://x.io")); return err }},
		"remove": {func(m *MockRepository) {
			m.EXPECT().RemoveIssueLink(any, any, any).Return(errDB)
		}, func(c Controller) error { return c.RemoveLink(ctx, ref(5)) }},
	} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			m := NewMockRepository(ctrl)
			c.expect(m)
			cn := New(Params{Repository: m, NextID: sequence(), Events: &events{}, Caller: caller, Caps: caps()})
			if err := c.call(cn); !errors.Is(err, errDB) {
				t.Errorf("got %v, want the database's error", err)
			}
		})
	}
}
