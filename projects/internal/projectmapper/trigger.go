// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq/backend/addon"
)

// FromTriggerToTriggeredIssueRequestEntity is the issue a trigger into a
// project asks for, as its owner, with the event's id as its trigger id, as a
// triggered task has.
func FromTriggerToTriggeredIssueRequestEntity(t addon.Trigger, title, body string) projectentity.TriggeredIssueRequest {
	return projectentity.TriggeredIssueRequest{
		UserID: t.UserID, ProjectID: t.TargetID, TriggerID: t.EventID, EventTriggerID: t.ID, Title: title, Description: body,
	}
}
