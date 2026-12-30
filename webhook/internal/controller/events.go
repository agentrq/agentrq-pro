// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"strings"

	"github.com/agentrq/agentrq/backend/addon"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
)

// TestEventType is the event Test sends, which no operation does.
const TestEventType = "webhook.tested"

// AllEvents subscribes a webhook to every event; "<namespace>.*" to every
// event of a namespace.
const AllEvents = "*"

// codes are what a delivery stores for each event: given once, never
// changed or reused. An event the server lists that is not here is never
// sent, and a test fails until it is given one.
var codes = map[string]int16{
	"task.created": 1, "task.updated": 2, "task.completed": 3, "task.approved": 4, "task.rejected": 5,
	"task.titleUpdated": 6, "task.allowAllCommandsToggled": 7, "task.forked": 8, "task.scheduledRunCreated": 9,
	"task.deleted": 10, "message.created": 11, "message.updated": 12, "workspace.updated": 13,
	"workspace.idReset": 14, "workspace.forked": 15, "workspace.merged": 16, "workspace.shared": 17,
	"workspace.deleted": 18, "workspace.siteShared": 19, "workspace.siteUnshared": 20,
	"workspace.gitSyncUpdated": 21, "pano.created": 22, "pano.updated": 23, "pano.commented": 24,
	"pano.fileAttached": 25, "pano.linked": 26, "pano.deleted": 27, "skill.enabled": 28, "skill.disabled": 29,
	"preset.created": 30, "preset.updated": 31, "preset.deleted": 32, "session.created": 33,
	"session.started": 34, "session.resumed": 35, "session.refused": 36, "session.inputRequested": 37,
	"session.killed": 38, "session.ended": 39, "workspace.gitSyncPushed": 40,
	TestEventType: 41, VerificationEventType: 42, "task.blockersUpdated": 43,
}

// eventNames is each event's type by its code, for reading a delivery.
var eventNames = func() map[int16]string {
	m := make(map[int16]string, len(codes))
	for typ, code := range codes {
		m[code] = typ
	}
	return m
}()

// catalog lists every event a webhook may be sent, in the server's order,
// then the two the webhook page sends.
var catalog = func() []entity.WebhookEventType {
	out := []entity.WebhookEventType{}
	for _, e := range addon.EventTypes() {
		if _, ok := codes[e.Type]; ok {
			out = append(out, entity.WebhookEventType{Type: e.Type, Description: e.Description})
		}
	}
	return append(out,
		entity.WebhookEventType{Type: TestEventType, Description: "A test event, sent from the webhook's page."},
		entity.WebhookEventType{Type: VerificationEventType, Description: "Checks the endpoint before the webhook is turned on: answer 2xx with data.challenge."})
}()

// sent is the code an event is delivered under, and whether a webhook may
// be sent it at all: the webhook page's own two never come from the server.
func sent(typ string) (int16, bool) {
	if typ == TestEventType || typ == VerificationEventType {
		return 0, false
	}
	code, ok := codes[typ]
	return code, ok
}

// knownEvents is every event type, for checking a subscription.
var knownEvents = func() map[string]bool {
	m := make(map[string]bool, len(catalog))
	for _, e := range catalog {
		m[e.Type] = true
		ns, _, _ := strings.Cut(e.Type, ".")
		m[ns+".*"] = true
	}
	m[AllEvents] = true
	return m
}()

// subscription is the events a webhook is sent, for matching without
// allocating: every one, whole namespaces, and single events.
type subscription struct {
	all        bool
	namespaces map[string]struct{}
	types      map[string]struct{}
}

func newSubscription(list []string) subscription {
	s := subscription{namespaces: map[string]struct{}{}, types: map[string]struct{}{}}
	for _, t := range list {
		switch {
		case t == AllEvents:
			s.all = true
		case strings.HasSuffix(t, ".*"):
			s.namespaces[strings.TrimSuffix(t, ".*")] = struct{}{}
		default:
			s.types[t] = struct{}{}
		}
	}
	return s
}

// wants reports whether an event of type typ is sent. The webhook events,
// a test and a check, are sent only when asked for, never through it.
func (s subscription) wants(typ string) bool {
	if s.all {
		return true
	}
	if _, ok := s.types[typ]; ok {
		return true
	}
	ns, _, _ := strings.Cut(typ, ".")
	_, ok := s.namespaces[ns]
	return ok
}
