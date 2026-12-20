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

// Only which workspaces' agents work a project is audited: it is access.
// Every other counted change is work and writes no audit line, so a test
// fails when one comes back.
func TestOnlyAProjectsWorkspacesAreAudited(t *testing.T) {
	want := map[projectevent.Action]audit.Action{
		projectevent.ActionProjectWorkspaceAdd:    "team.project.workspace.add",
		projectevent.ActionProjectWorkspaceRemove: "team.project.workspace.remove",
	}
	if len(auditActions) != len(want) {
		t.Errorf("audited %v, want only %v", auditActions, want)
	}
	lines := auditLines(t)
	p := New(&repo{}, (&host{}).Host())
	for _, c := range projectevent.Telemetry() {
		action := projectevent.Action(c.Name)
		p.Publish(context.Background(), projectevent.Event{Action: action, UserID: 10, TeamID: 1, Resource: projectevent.ResourceTeamProject, ResourceID: 7})
		got := lines()
		switch name, audited := want[action]; {
		case audited && (len(got) != 1 || got[0]["action"] != string(name)):
			t.Errorf("%s wrote %v, want one %s line", action, got, name)
		case !audited && len(got) != 0:
			t.Errorf("%s is work, and wrote an audit line: %v", action, got)
		}
	}
}

func TestAProjectsWorkspacesAreAuditedAsTheirClients(t *testing.T) {
	lines := auditLines(t)
	p := New(&repo{}, (&host{}).Host())
	id := func(n int64) string { return monoflake.ID(n).String() }

	// A person adds a workspace to a project.
	ctx := audit.ContextWithClient(context.Background(), audit.Client{Actor: audit.ActorUser, RequestSource: audit.RequestSourceAPI, UserID: id(10), IP: "203.0.113.7"})
	p.Publish(ctx, projectevent.Event{Action: projectevent.ActionProjectWorkspaceAdd, UserID: 10, WorkspaceID: 4, TeamID: 1,
		Resource: projectevent.ResourceTeamProject, ResourceID: 7})
	// One removed with no client: the server's own, for the account.
	p.Publish(context.Background(), projectevent.Event{Action: projectevent.ActionProjectWorkspaceRemove, UserID: 10, WorkspaceID: 4, TeamID: 1,
		Resource: projectevent.ResourceTeamProject, ResourceID: 7})
	// Only the open pages are told of a sync: not a write.
	p.Publish(ctx, projectevent.Event{Action: projectevent.ActionIssueSync, UserID: 10, TeamID: 1, Resource: projectevent.ResourceTeamIssue, ResourceID: 5})

	got := lines()
	want := []map[string]any{
		{"action": "team.project.workspace.add", "actor": "user", "request_source": "api", "user_id": id(10), "team_id": id(1), "project_id": id(7), "workspace_id": id(4), "ip": "203.0.113.7"},
		{"action": "team.project.workspace.remove", "actor": "system", "request_source": "internal", "user_id": id(10), "team_id": id(1), "project_id": id(7), "workspace_id": id(4)},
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
}

// An issue an event's trigger made is work, not an audit line; its ordinary
// line names the project, the event and the trigger, so a delivery can
// still be followed to the issue it made.
func TestATriggeredIssueIsLoggedNotAudited(t *testing.T) {
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	var buf bytes.Buffer
	zlog.Logger = zerolog.New(&buf)
	p := New(&repo{}, (&host{}).Host())
	id := func(n int64) string { return monoflake.ID(n).String() }
	ectx := audit.ContextWithClient(context.Background(), audit.Client{Actor: audit.ActorSystem, RequestSource: audit.RequestSourceEvent, UserID: id(10)})
	p.Publish(ectx, projectevent.Event{Action: projectevent.ActionIssueTriggered, UserID: 10, TeamID: 1, Resource: projectevent.ResourceTeamIssue,
		ResourceID: 6, Actor: projectevent.ActorAgent, ProjectID: 7, EventID: 42, EventTriggerID: 3})

	var l map[string]any
	if err := json.Unmarshal(buf.Bytes(), &l); err != nil {
		t.Fatalf("one line, not %q: %v", buf.String(), err)
	}
	want := map[string]any{"level": "debug", "action": "issue.trigger_create", "audit": nil, "user_id": id(10), "team_id": id(1), "issue_id": id(6),
		"project_id": id(7), "event_id": id(42), "event_trigger_id": id(3), "message": "issue created by a trigger"}
	for k, v := range want {
		if l[k] != v {
			t.Errorf("%s = %v, want %v (%v)", k, l[k], v, l)
		}
	}
}
