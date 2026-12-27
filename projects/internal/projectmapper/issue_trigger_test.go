// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"testing"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq/backend/addon"
)

// The issue page says an event trigger created the issue: the view names
// the event, and leaves it out for an issue a person or an agent created.
func TestIssueNamesTheTriggerThatCreatedIt(t *testing.T) {
	if got := FromIssueEntityToView(projectentity.Issue{ID: 1, TriggerID: 70}).TriggerID; got != monoflake.ID(70).String() {
		t.Fatalf("triggerId = %q, want the event's id", got)
	}
	if got := FromIssueEntityToView(projectentity.Issue{ID: 1}).TriggerID; got != "" {
		t.Fatalf("triggerId = %q, want none", got)
	}
}

func TestFromTriggerToTriggeredIssueRequestEntity(t *testing.T) {
	got := FromTriggerToTriggeredIssueRequestEntity(addon.Trigger{ID: 1, UserID: 2, EventID: 3, TargetID: 4}, "title", "body")
	want := projectentity.TriggeredIssueRequest{UserID: 2, ProjectID: 4, TriggerID: 3, EventTriggerID: 1, Title: "title", Description: "body"}
	if got != want {
		t.Errorf("got %+v", got)
	}
}
