// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectlive

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq/backend/audit"
)

func auditLines(t *testing.T) func() []map[string]any {
	t.Helper()
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	var buf bytes.Buffer
	zlog.Logger = zerolog.New(&buf)
	return func() []map[string]any {
		var out []map[string]any
		sc := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
		for sc.Scan() {
			var l map[string]any
			if json.Unmarshal(sc.Bytes(), &l) == nil && l["audit"] == float64(1) {
				out = append(out, l)
			}
		}
		buf.Reset()
		return out
	}
}

// Every write the add-on makes is counted; each must have its audit name,
// or it would leave the trail silently.
func TestEveryCountedChangeIsAudited(t *testing.T) {
	for _, a := range projectevent.Telemetry() {
		if auditActions[projectevent.Action(a.Name)] == "" {
			t.Errorf("%s has no audit action", a.Name)
		}
	}
}

func TestAChangeIsAuditedAsItsClients(t *testing.T) {
	lines := auditLines(t)
	p := New(&repo{}, (&host{}).Host())
	id := func(n int64) string { return monoflake.ID(n).String() }

	// An agent over CoreMCP creates an issue from its workspace.
	ctx := audit.ContextWithClient(context.Background(), audit.Client{Actor: audit.ActorAgent, RequestSource: audit.RequestSourceCoreMCP, UserID: id(10), IP: "203.0.113.7"})
	p.Publish(ctx, projectevent.Event{Action: projectevent.ActionIssueCreate, UserID: 10, WorkspaceID: 4, TeamID: 1,
		Resource: projectevent.ResourceTeamIssue, ResourceID: 5, Actor: projectevent.ActorAgent})
	// A person deletes a project.
	ctx = audit.ContextWithClient(context.Background(), audit.Client{Actor: audit.ActorUser, RequestSource: audit.RequestSourceAPI, UserID: id(10)})
	p.Publish(ctx, projectevent.Event{Action: projectevent.ActionProjectDelete, UserID: 10, TeamID: 1,
		Resource: projectevent.ResourceTeamProject, ResourceID: 7})
	// A team's issue key, with no client: the server's own, for the account.
	p.Publish(context.Background(), projectevent.Event{Action: projectevent.ActionTeamIssueKeySet, UserID: 10, TeamID: 1, Resource: projectevent.ResourceTeam})
	// An issue an event's trigger made, as the event's: it names the
	// project, the event and the trigger whose firing line it follows.
	ectx := audit.ContextWithClient(context.Background(), audit.Client{Actor: audit.ActorSystem, RequestSource: audit.RequestSourceEvent, UserID: id(10)})
	p.Publish(ectx, projectevent.Event{Action: projectevent.ActionIssueTriggered, UserID: 10, TeamID: 1, Resource: projectevent.ResourceTeamIssue,
		ResourceID: 6, Actor: projectevent.ActorAgent, ProjectID: 7, EventID: 42, EventTriggerID: 3})
	// Only the open pages are told of a sync: not a write.
	p.Publish(ctx, projectevent.Event{Action: projectevent.ActionIssueSync, UserID: 10, TeamID: 1, Resource: projectevent.ResourceTeamIssue, ResourceID: 5})

	got := lines()
	want := []map[string]any{
		{"action": "issue.create", "actor": "agent", "request_source": "coremcp", "user_id": id(10), "team_id": id(1), "issue_id": id(5), "workspace_id": id(4), "ip": "203.0.113.7"},
		{"action": "project.delete", "actor": "user", "request_source": "api", "user_id": id(10), "team_id": id(1), "project_id": id(7)},
		{"action": "team.issue_key_update", "actor": "system", "request_source": "internal", "user_id": id(10), "team_id": id(1), "event_trigger_id": nil},
		{"action": "issue.trigger_create", "actor": "system", "request_source": "event", "user_id": id(10), "team_id": id(1), "issue_id": id(6),
			"project_id": id(7), "event_id": id(42), "event_trigger_id": id(3)},
	}
	if len(got) != len(want) {
		t.Fatalf("%d audit lines, want %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		for k, v := range w {
			if got[i][k] != v {
				t.Errorf("line %d: %s = %v, want %v (%v)", i, k, got[i][k], v, got[i])
			}
		}
	}
	if _, ok := got[1]["workspace_id"]; ok {
		t.Errorf("a change from no workspace names one: %v", got[1])
	}
}
