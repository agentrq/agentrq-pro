// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projectlive counts the changes to a team's projects and issues,
// and tells the team's open pages of them, through AgentRQ's live stream.
// It reads whom to tell only when someone listens.
package projectlive

import (
	"context"
	"time"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/again"
	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// teamEventPrefix is the prefix of every event sent to a team's members.
const teamEventPrefix = "team."

// Repo is what the publisher reads.
type Repo interface {
	ListTeamMemberIDs(ctx context.Context, teamID int64) ([]int64, error)
	ListUserTeams(ctx context.Context, userID int64) ([]projectmodel.TeamRow, error)
	ListIssueTeams(ctx context.Context, issueIDs []int64) ([]projectmodel.Issue, error)
	TaskIssue(ctx context.Context, taskID int64) (int64, error)
}

// Host is the part of AgentRQ's host the publisher uses.
type Host struct {
	Count        func(ctx context.Context, c addon.Count)
	Live         func(userID int64, e addon.LiveEvent)
	Listening    func(userID int64) bool
	AnyListening func() bool
	Events       func(ctx context.Context) (<-chan addon.Event, error)
	// Sleep waits between two reads that fail; nil is again.Sleep.
	Sleep func(ctx context.Context, d time.Duration) bool
}

// Publisher counts each change and tells the team's open pages of it.
type Publisher struct {
	repo Repo
	h    Host
}

// New is the publisher reading repo and telling through h.
func New(repo Repo, h Host) *Publisher {
	return &Publisher{repo: repo, h: h}
}

// teamProjectEvents name the event a project change is sent as, after the
// team prefix; any other change to a project, its milestones, links or
// workspaces, is "project.updated".
var teamProjectEvents = map[projectevent.Action]string{
	projectevent.ActionProjectCreate: "project.created",
	projectevent.ActionProjectDelete: "project.deleted",
}

// teamIssueEvents name the event an issue change is sent as, after the team
// prefix; any other change to an issue is "issue.updated".
var teamIssueEvents = map[projectevent.Action]string{
	projectevent.ActionIssueCreate:    "issue.created",
	projectevent.ActionIssueTriggered: "issue.created",
	projectevent.ActionIssueDelete:    "issue.deleted",
}

// Publish counts a change, when it is counted, and tells the team's
// members with a page open: of the project or issue it names, or, naming
// none, of a change any of the team's projects may show.
func (p *Publisher) Publish(ctx context.Context, ev projectevent.Event) {
	if ev.Action.Counted() {
		p.h.Count(ctx, addon.Count{Action: ev.Action.String(), UserID: ev.UserID, WorkspaceID: ev.WorkspaceID, Actor: ev.Actor})
		auditChange(ctx, ev)
	}
	payload := map[string]string{"action": ev.Action.String()}
	var name string
	switch ev.Resource {
	case projectevent.ResourceTeamIssue:
		if ev.ResourceID == 0 {
			return
		}
		if name = teamIssueEvents[ev.Action]; name == "" {
			name = "issue.updated"
		}
		payload["id"] = monoflake.ID(ev.ResourceID).String()
	case projectevent.ResourceTeamProject:
		if name = teamProjectEvents[ev.Action]; name == "" {
			name = "project.updated"
		}
		if ev.ResourceID != 0 {
			payload["id"] = monoflake.ID(ev.ResourceID).String()
		}
	default:
		// The team's own, as its issue key: its projects show it.
		name = "project.updated"
	}
	p.sendToTeam(ctx, ev.TeamID, addon.LiveEvent{Type: teamEventPrefix + name, Scope: ev.TeamID, Payload: payload})
}

// IssuesChanged tells each issue's team that it changed: one that moved
// with its task, or that a clean-up worked out again. An issue gone since
// is left out.
func (p *Publisher) IssuesChanged(ctx context.Context, issueIDs []int64) {
	if len(issueIDs) == 0 {
		return
	}
	p.tell(ctx, "changed issues", func(ctx context.Context) ([]telling, error) { return p.issues(ctx, issueIDs) })
}

// issues is what the teams of issueIDs are told.
func (p *Publisher) issues(ctx context.Context, issueIDs []int64) ([]telling, error) {
	rows, err := p.repo.ListIssueTeams(ctx, issueIDs)
	if err != nil {
		return nil, err
	}
	members := map[int64][]int64{}
	var out []telling
	for _, iss := range rows {
		ms, ok := members[iss.TeamID]
		if !ok {
			if ms, err = p.repo.ListTeamMemberIDs(ctx, iss.TeamID); err != nil {
				return nil, err
			}
			members[iss.TeamID] = ms
		}
		out = append(out, telling{ms, addon.LiveEvent{Type: teamEventPrefix + "issue.updated", Scope: iss.TeamID,
			Payload: map[string]string{"id": monoflake.ID(iss.ID).String(), "action": projectevent.ActionIssueUpdate.String()}}})
	}
	return out, nil
}

// PartsDropped tells the team that its projects may have lost parts: a
// change naming no project, which every open project page of the team
// reads again for.
func (p *Publisher) PartsDropped(ctx context.Context, teamID int64) {
	p.sendToTeam(ctx, teamID, addon.LiveEvent{Type: teamEventPrefix + "project.updated", Scope: teamID,
		Payload: map[string]string{"action": projectevent.ActionProjectPartsDrop.String()}})
}

// Follow follows AgentRQ's events until ctx ends: a task's change shows
// on the issue it works on, and a workspace's or a Pano doc's on the
// projects of its owner's teams.
func (p *Publisher) Follow(ctx context.Context) error {
	events, err := p.h.Events(ctx)
	if err != nil {
		return err
	}
	go func() {
		for e := range events {
			p.follow(ctx, e)
		}
	}()
	return nil
}

// follow tells the open pages of the add-on's that event e shows on.
func (p *Publisher) follow(ctx context.Context, e addon.Event) {
	if !p.h.AnyListening() {
		return
	}
	switch e.Type {
	case "workspace.updated", "workspace.deleted", "pano.deleted":
		// An archive or delete takes the workspace or the doc off every
		// project, a rename shows on them, and the shares that named the
		// teams may already be gone with it.
		p.ownerTeamsChanged(ctx, e)
	case "task.deleted":
		// Its issue was told as the task went.
	default:
		if e.Resource == "task" && e.ResourceID != 0 {
			p.taskChanged(ctx, e.ResourceID)
		}
	}
}

// taskChanged tells the team of the issue the task works on, if any.
func (p *Publisher) taskChanged(ctx context.Context, taskID int64) {
	p.tell(ctx, "a task's issue", func(ctx context.Context) ([]telling, error) {
		issueID, err := p.repo.TaskIssue(ctx, taskID)
		if err != nil || issueID == 0 {
			return nil, err
		}
		return p.issues(ctx, []int64{issueID})
	})
}

// ownerTeamsChanged tells each team of the owner's that its projects may
// have changed.
func (p *Publisher) ownerTeamsChanged(ctx context.Context, e addon.Event) {
	p.tell(ctx, "an owner's teams", func(ctx context.Context) ([]telling, error) {
		teams, err := p.repo.ListUserTeams(ctx, e.UserID)
		if err != nil {
			return nil, err
		}
		var out []telling
		for _, t := range teams {
			ms, err := p.repo.ListTeamMemberIDs(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			out = append(out, telling{ms, addon.LiveEvent{Type: teamEventPrefix + "project.updated", Scope: t.ID,
				Payload: map[string]string{"action": e.Type}}})
		}
		return out, nil
	})
}

// sendToTeam tells every member of the team with a page open.
func (p *Publisher) sendToTeam(ctx context.Context, teamID int64, e addon.LiveEvent) {
	p.tell(ctx, "a team", func(ctx context.Context) ([]telling, error) {
		ms, err := p.repo.ListTeamMemberIDs(ctx, teamID)
		return []telling{{ms, e}}, err
	})
}

// telling is an event and the members it is for.
type telling struct {
	members []int64
	e       addon.LiveEvent
}

// tell reads whom to tell what, only while someone has a page open, and
// tells each of them who has. A read that fails is tried again in the
// background, holding up neither the change nor the events after it: a page
// that is not told shows what was until it is loaded again. Nobody is told
// before all is read, so nobody is told twice. The change may be a request's,
// which ends before the reads made again do.
func (p *Publisher) tell(ctx context.Context, what string, read func(ctx context.Context) ([]telling, error)) {
	try := func(ctx context.Context) error {
		if !p.h.AnyListening() {
			return nil
		}
		all, err := read(ctx)
		if err != nil {
			return err
		}
		for _, t := range all {
			for _, id := range t.members {
				if p.h.Listening(id) {
					p.h.Live(id, t.e)
				}
			}
		}
		return nil
	}
	err := try(ctx)
	if err == nil {
		return
	}
	zlog.Warn().Err(err).Msg("[projects] failed to read whom to tell of " + what + ": it is read again")
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer recovered.Log("projects: telling the open pages of " + what)
		if err := again.Do(ctx, p.h.Sleep, again.Longest, func() error { return try(ctx) }); err != nil {
			zlog.Error().Err(err).Msg("[projects] the open pages were not told of " + what)
		}
	}()
}
