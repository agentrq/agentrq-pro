// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectlive

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/again"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

var errBoom = errors.New("boom")

// repo is a fake repository: team 1 has members 10, 11 and 12, team 2
// member 10; issue 5 is team 1's and issue 6 team 2's; task 7 works on
// issue 5.
type repo struct {
	membersErr, teamsErr, issuesErr, taskErr error
	memberReads                              int
}

func (r *repo) ListTeamMemberIDs(_ context.Context, teamID int64) ([]int64, error) {
	r.memberReads++
	if r.membersErr != nil {
		return nil, r.membersErr
	}
	return map[int64][]int64{1: {10, 11, 12}, 2: {10}}[teamID], nil
}

func (r *repo) ListUserTeams(_ context.Context, userID int64) ([]projectmodel.TeamRow, error) {
	if r.teamsErr != nil {
		return nil, r.teamsErr
	}
	return []projectmodel.TeamRow{{ID: 1, Name: "One"}, {ID: 2, Name: "Two"}}, nil
}

func (r *repo) ListIssueTeams(_ context.Context, ids []int64) ([]projectmodel.Issue, error) {
	if r.issuesErr != nil {
		return nil, r.issuesErr
	}
	teams := map[int64]int64{5: 1, 6: 2, 8: 1}
	var out []projectmodel.Issue
	for _, id := range ids {
		if t, ok := teams[id]; ok {
			out = append(out, projectmodel.Issue{ID: id, TeamID: t})
		}
	}
	return out, nil
}

func (r *repo) TaskIssue(_ context.Context, taskID int64) (int64, error) {
	if r.taskErr != nil {
		return 0, r.taskErr
	}
	if taskID == 7 {
		return 5, nil
	}
	return 0, nil
}

// sent is a live event a user was told of.
type sent struct {
	UserID int64
	Event  addon.LiveEvent
}

// host is a fake host: users 10 and 12 have a page open.
type host struct {
	mu      sync.Mutex
	counts  []addon.Count
	sent    []sent
	nobody  bool
	events  chan addon.Event
	openErr error
}

func (h *host) Host() Host {
	return Host{
		Count: func(_ context.Context, c addon.Count) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.counts = append(h.counts, c)
		},
		Live: func(userID int64, e addon.LiveEvent) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.sent = append(h.sent, sent{userID, e})
		},
		Listening:    func(userID int64) bool { return userID == 10 || userID == 12 },
		AnyListening: func() bool { return !h.nobody },
		Events: func(context.Context) (<-chan addon.Event, error) {
			if h.openErr != nil {
				return nil, h.openErr
			}
			return h.events, nil
		},
	}
}

func (h *host) took() []sent {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := append([]sent(nil), h.sent...)
	h.sent = nil
	sort.SliceStable(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out
}

func id(n int64) string { return monoflake.ID(n).String() }

func toBoth(teamID int64, typ string, payload map[string]string) []sent {
	e := addon.LiveEvent{Type: typ, Scope: teamID, Payload: payload}
	return []sent{{10, e}, {12, e}}
}

func TestPublish(t *testing.T) {
	for name, c := range map[string]struct {
		ev   projectevent.Event
		want []sent
	}{
		"a project created": {
			projectevent.Event{Action: projectevent.ActionProjectCreate, UserID: 10, TeamID: 1, Resource: projectevent.ResourceTeamProject, ResourceID: 3},
			toBoth(1, "team.project.created", map[string]string{"id": id(3), "action": "project_create"}),
		},
		"a project deleted": {
			projectevent.Event{Action: projectevent.ActionProjectDelete, TeamID: 1, Resource: projectevent.ResourceTeamProject, ResourceID: 3},
			toBoth(1, "team.project.deleted", map[string]string{"id": id(3), "action": "project_delete"}),
		},
		"a milestone": {
			projectevent.Event{Action: projectevent.ActionProjectMilestoneCreate, TeamID: 1, Resource: projectevent.ResourceTeamProject, ResourceID: 3},
			toBoth(1, "team.project.updated", map[string]string{"id": id(3), "action": "project_milestone_create"}),
		},
		"parts dropped": {
			projectevent.Event{Action: projectevent.ActionProjectPartsDrop, TeamID: 1, Resource: projectevent.ResourceTeamProject},
			toBoth(1, "team.project.updated", map[string]string{"action": "project_parts_drop"}),
		},
		"the team's key": {
			projectevent.Event{Action: projectevent.ActionTeamIssueKeySet, TeamID: 2, Resource: projectevent.ResourceTeam, ResourceID: 2},
			[]sent{{10, addon.LiveEvent{Type: "team.project.updated", Scope: 2, Payload: map[string]string{"action": "team_issue_key_set"}}}},
		},
		"an issue created": {
			projectevent.Event{Action: projectevent.ActionIssueCreate, TeamID: 1, Resource: projectevent.ResourceTeamIssue, ResourceID: 5},
			toBoth(1, "team.issue.created", map[string]string{"id": id(5), "action": "issue_create"}),
		},
		"an issue triggered": {
			projectevent.Event{Action: projectevent.ActionIssueTriggered, TeamID: 1, Resource: projectevent.ResourceTeamIssue, ResourceID: 5},
			toBoth(1, "team.issue.created", map[string]string{"id": id(5), "action": "issue_triggered"}),
		},
		"an issue deleted": {
			projectevent.Event{Action: projectevent.ActionIssueDelete, TeamID: 1, Resource: projectevent.ResourceTeamIssue, ResourceID: 5},
			toBoth(1, "team.issue.deleted", map[string]string{"id": id(5), "action": "issue_delete"}),
		},
		"an issue synced": {
			projectevent.Event{Action: projectevent.ActionIssueSync, TeamID: 1, Resource: projectevent.ResourceTeamIssue, ResourceID: 5},
			toBoth(1, "team.issue.updated", map[string]string{"id": id(5), "action": "issue_sync"}),
		},
		"an issue naming none": {
			projectevent.Event{Action: projectevent.ActionIssueUpdate, TeamID: 1, Resource: projectevent.ResourceTeamIssue},
			nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := &host{}
			New(&repo{}, h.Host()).Publish(context.Background(), c.ev)
			if got := h.took(); !reflect.DeepEqual(got, c.want) {
				t.Errorf("sent %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPublishCountsOnlyCountedActions(t *testing.T) {
	h := &host{}
	p := New(&repo{}, h.Host())
	p.Publish(context.Background(), projectevent.Event{Action: projectevent.ActionIssueCreate, UserID: 10, WorkspaceID: 4, TeamID: 1,
		Resource: projectevent.ResourceTeamIssue, ResourceID: 5, Actor: projectevent.ActorAgent})
	p.Publish(context.Background(), projectevent.Event{Action: projectevent.ActionIssueSync, UserID: 10, TeamID: 1,
		Resource: projectevent.ResourceTeamIssue, ResourceID: 5})
	want := []addon.Count{{Action: "issue_create", UserID: 10, WorkspaceID: 4, Actor: "agent"}}
	if !reflect.DeepEqual(h.counts, want) {
		t.Errorf("counted %+v, want %+v", h.counts, want)
	}
}

func TestNobodyListeningReadsNothing(t *testing.T) {
	h := &host{nobody: true}
	r := &repo{}
	p := New(r, h.Host())
	ctx := context.Background()
	p.Publish(ctx, projectevent.Event{Action: projectevent.ActionProjectUpdate, TeamID: 1, Resource: projectevent.ResourceTeamProject, ResourceID: 3})
	p.IssuesChanged(ctx, []int64{5})
	p.PartsDropped(ctx, 1)
	p.follow(ctx, addon.Event{Type: "task.updated", Resource: "task", ResourceID: 7})
	if r.memberReads != 0 || len(h.took()) != 0 {
		t.Errorf("read the members %d times, sent %v", r.memberReads, h.took())
	}
	if len(h.counts) != 1 {
		t.Errorf("counted %v: a change is counted whoever listens", h.counts)
	}
}

func TestIssuesChanged(t *testing.T) {
	h := &host{}
	r := &repo{}
	New(r, h.Host()).IssuesChanged(context.Background(), []int64{5, 6, 8, 9})
	upd := func(teamID, issueID int64) addon.LiveEvent {
		return addon.LiveEvent{Type: "team.issue.updated", Scope: teamID, Payload: map[string]string{"id": id(issueID), "action": "issue_update"}}
	}
	want := []sent{{10, upd(1, 5)}, {10, upd(2, 6)}, {10, upd(1, 8)}, {12, upd(1, 5)}, {12, upd(1, 8)}}
	if got := h.took(); !reflect.DeepEqual(got, want) {
		t.Errorf("sent %+v, want %+v", got, want)
	}
	if r.memberReads != 2 {
		t.Errorf("read the members %d times, want once a team", r.memberReads)
	}
	New(r, h.Host()).IssuesChanged(context.Background(), nil)
	if r.memberReads != 2 {
		t.Error("no issues read the members")
	}
}

// untilRead is h's Host whose waits are instant, the third calling recover.
func untilRead(h *host, recover func()) Host {
	out, waits := h.Host(), 0
	out.Retries = again.NewGroup(func(context.Context, time.Duration) bool {
		if waits++; waits == 3 {
			recover()
		}
		return true
	})
	return out
}

// A read that fails is made again, and then each page is told once.
func TestAFailedReadIsMadeAgain(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the request that made the change is over
	issue := addon.LiveEvent{Type: "team.issue.updated", Scope: 1, Payload: map[string]string{"id": id(5), "action": "issue_update"}}
	parts := addon.LiveEvent{Type: "team.project.updated", Scope: 1, Payload: map[string]string{"action": "project_parts_drop"}}
	owner := func(teamID int64) addon.LiveEvent {
		return addon.LiveEvent{Type: "team.project.updated", Scope: teamID, Payload: map[string]string{"action": "workspace.updated"}}
	}
	issues := func(p *Publisher) { p.IssuesChanged(ctx, []int64{5}) }
	task := func(p *Publisher) {
		p.follow(ctx, addon.Event{Type: "task.updated", Resource: "task", ResourceID: 7})
	}
	workspace := func(p *Publisher) { p.follow(ctx, addon.Event{Type: "workspace.updated", UserID: 10}) }
	owners := []sent{{10, owner(1)}, {10, owner(2)}, {12, owner(1)}}
	for name, c := range map[string]struct {
		repo repo
		do   func(p *Publisher)
		want []sent
	}{
		"the issues":           {repo{issuesErr: errBoom}, issues, []sent{{10, issue}, {12, issue}}},
		"their members":        {repo{membersErr: errBoom}, issues, []sent{{10, issue}, {12, issue}}},
		"a team's members":     {repo{membersErr: errBoom}, func(p *Publisher) { p.PartsDropped(ctx, 1) }, []sent{{10, parts}, {12, parts}}},
		"an owner's teams":     {repo{teamsErr: errBoom}, workspace, owners},
		"those teams' members": {repo{membersErr: errBoom}, workspace, owners},
		"a task's issue":       {repo{taskErr: errBoom}, task, []sent{{10, issue}, {12, issue}}},
	} {
		h, r := &host{}, c.repo
		c.do(New(&r, untilRead(h, func() { r = repo{} })))
		var got []sent
		for deadline := time.Now().Add(5 * time.Second); len(got) < len(c.want) && time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			got = append(got, h.took()...)
		}
		sort.SliceStable(got, func(i, j int) bool { return got[i].UserID < got[j].UserID })
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: sent %+v, want %+v", name, got, c.want)
		}
	}
}

// logged passes on each line logged.
type logged chan string

func (l logged) Write(b []byte) (int, error) {
	l <- string(b)
	return len(b), nil
}

// A read that never works is given up, with nobody told.
func TestAReadThatNeverWorksIsGivenUp(t *testing.T) {
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	lines := make(logged, 9)
	zlog.Logger = zerolog.New(lines)
	h := &host{}
	New(&repo{membersErr: errBoom}, untilRead(h, func() {})).PartsDropped(context.Background(), 1)
	for _, want := range []string{"it is read again", "were not told"} {
		select {
		case got := <-lines:
			if !strings.Contains(got, want) {
				t.Errorf("logged %s, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q is not logged", want)
		}
	}
	if got := h.took(); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestFollow(t *testing.T) {
	h := &host{events: make(chan addon.Event, 8)}
	p := New(&repo{}, h.Host())
	if err := p.Follow(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, e := range []addon.Event{
		{Type: "task.updated", Resource: "task", ResourceID: 7},
		{Type: "task.updated", Resource: "task", ResourceID: 99},
		{Type: "task.deleted", Resource: "task", ResourceID: 7},
		{Type: "message.created", Resource: "message", ResourceID: 7},
		{Type: "pano.deleted", UserID: 10},
	} {
		h.events <- e
	}
	close(h.events)
	issue := addon.LiveEvent{Type: "team.issue.updated", Scope: 1, Payload: map[string]string{"id": id(5), "action": "issue_update"}}
	owner := func(teamID int64) addon.LiveEvent {
		return addon.LiveEvent{Type: "team.project.updated", Scope: teamID, Payload: map[string]string{"action": "pano.deleted"}}
	}
	want := []sent{{10, issue}, {10, owner(1)}, {10, owner(2)}, {12, issue}, {12, owner(1)}}
	deadline := time.Now().Add(5 * time.Second)
	var got []sent
	for len(got) < len(want) && time.Now().Before(deadline) {
		got = append(got, h.took()...)
		time.Sleep(5 * time.Millisecond)
	}
	sort.SliceStable(got, func(i, j int) bool { return got[i].UserID < got[j].UserID })
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sent %+v, want %+v", got, want)
	}
}

func TestFollowRefusedEvents(t *testing.T) {
	h := &host{openErr: errBoom}
	if err := New(&repo{}, h.Host()).Follow(context.Background()); !errors.Is(err, errBoom) {
		t.Errorf("err = %v", err)
	}
}
