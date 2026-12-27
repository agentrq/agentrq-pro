// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package issuelink copies the links a task working on a team's issue holds
// onto the issue: from each message as it is saved (a reply, a card updated
// in place) and from the task's body when it starts on the issue. The rules
// (NOTES.md):
//
//   - It runs after the message's commit: a task on no issue costs one read
//     of the add-on's own issue_tasks, by its key.
//   - It is best effort: a failure is logged, never returned, so it never
//     fails the message.
//   - Links are read as the task's Links panel reads them (msglinks, then
//     linkclass), at most msglinks.MaxURLs a message.
package issuelink

import (
	"context"
	"encoding/json"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/msglinks"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

// maxTitle is the longest title a link is stored with, in characters.
const maxTitle = 255

// Repository reads a task's issue and writes the links.
type Repository interface {
	TaskIssue(ctx context.Context, taskID int64) (int64, error)
	CopyIssueLinks(ctx context.Context, c projectrepo.IssueLinkCopy) (int64, int, error)
}

// Task is a task working on an issue, IssueID.
type Task struct {
	ID          int64
	UserID      int64
	WorkspaceID int64
	IssueID     int64
}

// Params are a copier's dependencies.
type Params struct {
	Repository Repository
	// Events tells the issue's team.
	Events projectevent.Publisher
	// Caller is who makes the change a context carries.
	Caller func(ctx context.Context) addon.Caller
	// NextID is a new id.
	NextID func() int64
	// Origin is this server's, against which its own task, Pano and issue
	// links are told apart.
	Origin string
	// Origins are the server's other origins (Host.Origins): a link at any of
	// them is its own too.
	Origins []string
	// MaxLinksPerIssue is the admin's cap; 0 is none.
	MaxLinksPerIssue int
	// Now is the clock; nil is time.Now in UTC.
	Now func() time.Time
}

// Copier copies a task's links onto its issue. A nil Copier copies nothing.
type Copier struct {
	repo   Repository
	events projectevent.Publisher
	caller func(ctx context.Context) addon.Caller
	nextID func() int64
	// origins are the server's own (linkclass.Origins), Origin's first.
	origins []string
	// base is Origin parsed, against which a relative link is resolved;
	// nil when there is none.
	base *url.URL
	max  int64
	now  func() time.Time
}

// New returns a copier.
func New(p Params) *Copier {
	c := &Copier{repo: p.Repository, events: p.Events, caller: p.Caller, nextID: p.NextID, origins: linkclass.Origins(p.Origin, p.Origins), max: int64(p.MaxLinksPerIssue), now: p.Now}
	if c.now == nil {
		c.now = func() time.Time { return time.Now().UTC() }
	}
	if u, err := url.Parse(p.Origin); err == nil && u.Host != "" {
		c.base = u
	}
	return c
}

// FromMessage copies the links in message m, just saved on its task, onto
// the task's issue: in its text and in its card's Text components. Its
// writer is m's, or the workspace and agent the context names, as the
// message was put down to them. It runs after the message is saved, so
// nothing here, a panic neither, fails it.
func (c *Copier) FromMessage(ctx context.Context, m addon.Message) {
	if c == nil {
		return
	}
	defer recovered.Log("projects: copying a message's links onto its issue")
	issueID, err := c.repo.TaskIssue(ctx, m.TaskID)
	if err != nil {
		zlog.Warn().Err(err).Int64("task", m.TaskID).Msg("[issues] failed to read a task's issue")
		return
	}
	if issueID == 0 {
		return
	}
	who := c.caller(ctx)
	ws, agent := m.ByWorkspaceID, m.AgentID
	if ws == 0 {
		ws = who.WorkspaceID
	}
	if m.Sender == "agent" && agent == 0 {
		agent = who.AgentID
	}
	t := Task{ID: m.TaskID, UserID: m.UserID, WorkspaceID: m.WorkspaceID, IssueID: issueID}
	c.copy(ctx, t, ws, agent, append([]string{m.Text}, CardTexts(m.Card)...))
}

// FromBody copies the links in body, of task t just created by workspace
// ws's agent (0 for a person) to work on its issue.
func (c *Copier) FromBody(ctx context.Context, t Task, ws int64, body string) {
	if c == nil || t.IssueID == 0 {
		return
	}
	c.copy(ctx, t, ws, 0, []string{body})
}

func (c *Copier) copy(ctx context.Context, t Task, ws, agent int64, texts []string) {
	links := c.links(t, ws, agent, texts)
	if len(links) == 0 {
		return
	}
	teamID, added, err := c.repo.CopyIssueLinks(ctx, projectrepo.IssueLinkCopy{IssueID: t.IssueID, Links: links, Max: c.max, At: c.now()})
	if err != nil {
		zlog.Warn().Err(err).Int64("task", t.ID).Int64("issue", t.IssueID).Msg("[issues] failed to copy a task's links onto its issue")
		return
	}
	if added == 0 {
		return
	}
	actor := projectevent.ActorOf(c.caller(ctx))
	if agent != 0 {
		actor = projectevent.ActorAgent
	}
	c.events.Publish(ctx, projectevent.Event{
		Action: projectevent.ActionIssueLinkCopy, UserID: t.UserID, WorkspaceID: t.WorkspaceID, TeamID: teamID,
		Resource: projectevent.ResourceTeamIssue, ResourceID: t.IssueID, Actor: actor,
	})
}

// links are the links in texts as the issue stores them, each once, in the
// order they first appear, at most msglinks.MaxURLs; a link to the task
// itself is left out, as its Links panel leaves it out.
func (c *Copier) links(t Task, ws, agent int64, texts []string) []projectmodel.IssueLink {
	var out []projectmodel.IssueLink
	seen := map[int64]bool{}
	for _, text := range texts {
		for _, u := range msglinks.Resolved(text, c.base) {
			if len(out) == msglinks.MaxURLs {
				return out
			}
			l, ok := c.link(t, u)
			if !ok || seen[l.KeyHash] {
				continue
			}
			seen[l.KeyHash] = true
			l.ID, l.FromTaskID, l.AddedByUserID, l.ByWorkspaceID, l.AgentID = c.nextID(), t.ID, t.UserID, ws, agent
			out = append(out, l)
		}
	}
	return out
}

// link is URL u as an issue stores it: a Pano doc by its id, anything else
// by its URL and the key the Links panel gives it.
func (c *Copier) link(t Task, u string) (projectmodel.IssueLink, bool) {
	found, ok := linkclass.Classify(u, "", c.origins...)
	if !ok || !linkclass.Valid(u) {
		return projectmodel.IssueLink{}, false
	}
	l := projectmodel.IssueLink{Kind: projectmapper.FromLinkClassKindToLinkKindModel(found.Kind), Provider: projectmapper.FromLinkClassProviderToLinkProviderModel(found.Provider),
		URL: u, KeyHash: linkclass.KeyHash(found.Key), Title: cut(found.Label)}
	switch found.Kind {
	case linkclass.KindPano:
		id := monoflake.IDFromBase62(found.ID).Int64()
		if id <= 0 {
			return projectmodel.IssueLink{}, false
		}
		l.URL, l.TargetID, l.KeyHash = "", id, linkclass.KeyHash(monoflake.ID(id).String())
	case linkclass.KindTask:
		id := monoflake.IDFromBase62(found.ID).Int64()
		if id == t.ID {
			return projectmodel.IssueLink{}, false
		}
		if id > 0 {
			l.TargetID = id
		}
	}
	return l, true
}

// cut is s at most maxTitle characters.
func cut(s string) string {
	if utf8.RuneCountInString(s) <= maxTitle {
		return s
	}
	return string([]rune(s)[:maxTitle])
}

// card is the part of a message's metadata that holds its card: A2UI
// messages, each creating a surface or updating its components.
type card struct {
	Messages []struct {
		CreateSurface    *components `json:"createSurface"`
		UpdateComponents *components `json:"updateComponents"`
	} `json:"messages"`
}

type components struct {
	Components []struct {
		Component string          `json:"component"`
		Text      json.RawMessage `json:"text"`
	} `json:"components"`
}

// CardTexts is the literal markdown of the Text components of a message's
// card, as the Links panel reads them; a bound value is left out.
func CardTexts(cardJSON []byte) []string {
	if len(cardJSON) == 0 {
		return nil
	}
	var c card
	if json.Unmarshal(cardJSON, &c) != nil {
		return nil
	}
	var out []string
	for _, m := range c.Messages {
		part := m.CreateSurface
		if part == nil || part.Components == nil {
			part = m.UpdateComponents
		}
		if part == nil {
			continue
		}
		for _, comp := range part.Components {
			var text string
			if comp.Component == "Text" && json.Unmarshal(comp.Text, &text) == nil {
				out = append(out, text)
			}
		}
	}
	return out
}
