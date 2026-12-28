// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package webhookmcp is the webhook tool on the account's supervisor server:
// a workspace's webhooks, run by the controller the Webhooks tab uses, so
// every rule and limit holds here as there, and answered as the REST API
// answers. A workspace's own server has no such tool: its agent never
// manages where its events go.
package webhookmcp

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
)

// Webhooks is what the tool runs: the add-on's controller.
type Webhooks interface {
	EventTypes() []entity.WebhookEventType
	List(ctx context.Context, userID, workspaceID int64) ([]entity.Webhook, error)
	Get(ctx context.Context, userID, workspaceID, id int64) (entity.Webhook, error)
	Create(ctx context.Context, userID, workspaceID int64, req entity.WebhookRequest) (entity.Webhook, error)
	Update(ctx context.Context, userID, workspaceID, id int64, req entity.WebhookRequest) (entity.Webhook, error)
	Delete(ctx context.Context, userID, workspaceID, id int64) error
	Test(ctx context.Context, userID, workspaceID, id int64) (entity.WebhookDelivery, error)
	DeliveryPageLimit(asked *int) (limit int, ok bool)
	ListDeliveries(ctx context.Context, userID, workspaceID, id, beforeID int64, limit int) ([]entity.WebhookDelivery, error)
}

type (
	EventTypesParams struct{}
	ListParams       struct {
		WorkspaceID string `json:"workspaceId" jsonschema:"The workspace whose webhooks these are"`
	}
	OneParams struct {
		WorkspaceID string `json:"workspaceId" jsonschema:"The workspace the webhook is on"`
		WebhookID   string `json:"webhookId" jsonschema:"The webhook's id, from list"`
	}
	CreateParams struct {
		WorkspaceID string   `json:"workspaceId" jsonschema:"The workspace whose events it is sent"`
		URL         string   `json:"url" jsonschema:"The endpoint: https, and not a private or loopback address unless the server allows them"`
		Description string   `json:"description,omitempty" jsonschema:"What it is for, shown on the Webhooks tab"`
		Events      []string `json:"events" jsonschema:"The events it is sent, at least one: types from eventTypes, \"task.*\" for every event of a kind, or \"*\" for all"`
		Enabled     *bool    `json:"enabled,omitempty" jsonschema:"false creates it turned off; on by default"`
	}
	UpdateParams struct {
		WorkspaceID string    `json:"workspaceId" jsonschema:"The workspace the webhook is on"`
		WebhookID   string    `json:"webhookId" jsonschema:"The webhook's id, from list"`
		URL         *string   `json:"url,omitempty" jsonschema:"A new endpoint, whole; leave it out to keep the one there is"`
		Description *string   `json:"description,omitempty" jsonschema:"A new description"`
		Events      *[]string `json:"events,omitempty" jsonschema:"The events it is sent instead, at least one: types from eventTypes, \"task.*\" or \"*\""`
		Enabled     *bool     `json:"enabled,omitempty" jsonschema:"true turns it on again, also after the server turned it off for failing; false turns it off"`
	}
	DeliveriesParams struct {
		WorkspaceID string `json:"workspaceId" jsonschema:"The workspace the webhook is on"`
		WebhookID   string `json:"webhookId" jsonschema:"The webhook's id, from list"`
		Limit       int    `json:"limit,omitempty" jsonschema:"At most this many, newest first: 25 by default and 100 at most"`
		Before      string `json:"before,omitempty" jsonschema:"Only deliveries older than this delivery's id, for the next page"`
	}
)

// Description is what the tool tells a client of itself.
const Description = "Where a workspace's events are sent: its webhooks, each an endpoint that is sent the events it picks, signed as Standard Webhooks signs them, as on the workspace's Webhooks tab. " +
	"Two inputs: action, one of the enum, and payload, an object with that action's fields; leave payload out when the action takes none. " +
	"Run action help for every action, or help with payload {\"topic\": \"<action>\"} for one action's fields and an example. " +
	"eventTypes: the events a webhook may be sent. list (workspaceId): its webhooks. get (workspaceId, webhookId). A url shows only the end of its host, as https://….example.com/…; never send that back. " +
	"create (workspaceId, url, events, and optional description, enabled): events are types from eventTypes, \"task.*\" for a kind or \"*\" for all. " +
	"The endpoint is checked first: it must answer a webhook.verification event 2xx with its data.challenge, as the body or as {\"challenge\": \"...\"}, or nothing is saved. " +
	"create answers the signing secret this once, never shown again here. " +
	"update (workspaceId, webhookId): changes only the fields sent; enabled true turns one the server turned off for failing on again, and turning one on or moving its url checks the endpoint again. " +
	"delete (workspaceId, webhookId). test (workspaceId, webhookId): sends it a test event now. " +
	"deliveries (workspaceId, webhookId, limit, before): the events sent and the status each answered."

// Instructions is the supervisor's line on the tool.
const Instructions = "- `webhook`: where a workspace's events are sent, its webhooks; `create` answers the signing secret once.\n"

//go:embed references/webhook.md
var reference string

// Tool is the webhook tool on w.
func Tool(w Webhooks) addon.Tool {
	t := tools{webhooks: w}
	return addon.Tool{
		Name: "webhook", Summary: "A workspace's webhooks: where its events are sent.", Description: Description,
		Title: "Manage a workspace's webhooks", Overwrites: true, Reference: reference,
		Setup: "Send a workspace's events to the endpoints it registers.",
		Actions: []addon.ToolAction{
			reads(action(addon.NewToolAction("eventTypes", "The events a webhook may be sent.", t.eventTypes), "", "")),
			reads(action(addon.NewToolAction("list", "A workspace's webhooks, with how their last delivery went.", t.list),
				"Secrets are never listed, and a url shows only the end of its host: the rest can be a credential. A person sees it on the Webhooks tab.", `{"workspaceId": "0mHaPeQ8ToS"}`)),
			reads(action(addon.NewToolAction("get", "One webhook.", t.get),
				"", `{"workspaceId": "0mHaPeQ8ToS", "webhookId": "0nDf2x8KqLw"}`)),
			own(action(addon.NewToolAction("create", "Register a webhook: the workspace's events are sent to its url.", t.create),
				"The endpoint is checked first: sent a webhook.verification event, it must answer 2xx with the event's data.challenge, as the body or as {\"challenge\": \"...\"}, within 10 seconds, or nothing is saved. "+
					"The answer carries the signing secret, this once: give it to whoever runs the endpoint, which verifies each delivery with it. A person can reveal or rotate it on the Webhooks tab.",
				`{"workspaceId": "0mHaPeQ8ToS", "url": "https://hooks.example.com/agentrq", "events": ["task.created", "task.completed"]}`)),
			own(action(addon.NewToolAction("update", "Change a webhook: only the fields sent change.", t.update),
				"enabled true turns one on again that the server turned off for failing. Turning one on, or a new url while on, checks the endpoint as create does.",
				`{"workspaceId": "0mHaPeQ8ToS", "webhookId": "0nDf2x8KqLw", "enabled": true}`)),
			own(action(addon.NewToolAction("delete", "Delete a webhook. Its deliveries go with it.", t.delete),
				"", `{"workspaceId": "0mHaPeQ8ToS", "webhookId": "0nDf2x8KqLw"}`)),
			own(action(addon.NewToolAction("test", "Send a webhook a test event now, and answer its delivery.", t.test),
				"Read deliveries after a moment for the status the endpoint answered.",
				`{"workspaceId": "0mHaPeQ8ToS", "webhookId": "0nDf2x8KqLw"}`)),
			reads(action(addon.NewToolAction("deliveries", "The events sent to a webhook, newest first, and the status each answered.", t.deliveries),
				"A status of 0 is not sent yet, and -1 had no answer. Send the last id as before for the next page.",
				`{"workspaceId": "0mHaPeQ8ToS", "webhookId": "0nDf2x8KqLw", "limit": 10}`)),
		},
	}
}

type tools struct{ webhooks Webhooks }

func action(a addon.ToolAction, details, example string) addon.ToolAction {
	a.Details, a.Example = details, example
	return a
}

func reads(a addon.ToolAction) addon.ToolAction {
	a.Reads = true
	return a
}

// own marks an action that says where a workspace's events go: an endpoint
// goes on being sent them once whoever set it has gone.
func own(a addon.ToolAction) addon.ToolAction {
	a.OwnAccountOnly = true
	a.Details = strings.TrimSpace(a.Details + " Refused while several people work in the account: its own person does it on the Webhooks tab.")
	return a
}

// id reads an id a payload names.
func id(field, s string) (int64, error) {
	if v := mapper.FromStringToID(s); v > 0 {
		return v, nil
	}
	return 0, fmt.Errorf("%s %q is not an id", field, s)
}

// ids reads the workspace and webhook a payload names.
func ids(workspaceID, webhookID string) (int64, int64, error) {
	ws, err := id("workspaceId", workspaceID)
	if err != nil {
		return 0, 0, err
	}
	w, err := id("webhookId", webhookID)
	return ws, w, err
}

func (t tools) eventTypes(_ context.Context, _ addon.ToolCall, _ EventTypesParams) (string, error) {
	return string(mapper.FromWebhookEventTypeEntitiesToHTTPResponse(t.webhooks.EventTypes())), nil
}

func (t tools) list(ctx context.Context, call addon.ToolCall, p ListParams) (string, error) {
	ws, err := id("workspaceId", p.WorkspaceID)
	if err != nil {
		return "", err
	}
	hooks, err := t.webhooks.List(ctx, call.UserID, ws)
	if err != nil {
		return "", err
	}
	return string(mapper.FromWebhookEntitiesToToolResponse(hooks)), nil
}

func (t tools) get(ctx context.Context, call addon.ToolCall, p OneParams) (string, error) {
	ws, hook, err := ids(p.WorkspaceID, p.WebhookID)
	if err != nil {
		return "", err
	}
	w, err := t.webhooks.Get(ctx, call.UserID, ws, hook)
	if err != nil {
		return "", err
	}
	return string(mapper.FromWebhookEntityToHTTPResponse(w, true)), nil
}

func (t tools) create(ctx context.Context, call addon.ToolCall, p CreateParams) (string, error) {
	if call.MemberID != 0 {
		// A webhook goes on being sent events once a member has left.
		return "", entity.ErrOwnAccountOnly
	}
	ws, err := id("workspaceId", p.WorkspaceID)
	if err != nil {
		return "", err
	}
	w, err := t.webhooks.Create(ctx, call.UserID, ws, mapper.FromToolToWebhookRequestEntity(p.URL, p.Description, p.Events, p.Enabled))
	if err != nil {
		return "", err
	}
	return string(mapper.FromWebhookEntityToHTTPResponse(w, true)), nil
}

func (t tools) update(ctx context.Context, call addon.ToolCall, p UpdateParams) (string, error) {
	if call.MemberID != 0 {
		// A webhook goes on being sent events once a member has left.
		return "", entity.ErrOwnAccountOnly
	}
	ws, hook, err := ids(p.WorkspaceID, p.WebhookID)
	if err != nil {
		return "", err
	}
	w, err := t.webhooks.Update(ctx, call.UserID, ws, hook,
		entity.WebhookRequest{URL: p.URL, Description: p.Description, Events: p.Events, Enabled: p.Enabled})
	if err != nil {
		return "", err
	}
	return string(mapper.FromWebhookEntityToHTTPResponse(w, true)), nil
}

func (t tools) delete(ctx context.Context, call addon.ToolCall, p OneParams) (string, error) {
	if call.MemberID != 0 {
		// A webhook goes on being sent events once a member has left.
		return "", entity.ErrOwnAccountOnly
	}
	ws, hook, err := ids(p.WorkspaceID, p.WebhookID)
	if err != nil {
		return "", err
	}
	if err := t.webhooks.Delete(ctx, call.UserID, ws, hook); err != nil {
		return "", err
	}
	return fmt.Sprintf("Deleted webhook %s.", p.WebhookID), nil
}

func (t tools) test(ctx context.Context, call addon.ToolCall, p OneParams) (string, error) {
	if call.MemberID != 0 {
		// A webhook goes on being sent events once a member has left.
		return "", entity.ErrOwnAccountOnly
	}
	ws, hook, err := ids(p.WorkspaceID, p.WebhookID)
	if err != nil {
		return "", err
	}
	d, err := t.webhooks.Test(ctx, call.UserID, ws, hook)
	if err != nil {
		return "", err
	}
	return string(mapper.FromWebhookDeliveryEntityToHTTPResponse(d)), nil
}

func (t tools) deliveries(ctx context.Context, call addon.ToolCall, p DeliveriesParams) (string, error) {
	ws, hook, err := ids(p.WorkspaceID, p.WebhookID)
	if err != nil {
		return "", err
	}
	var asked *int
	if p.Limit != 0 {
		asked = &p.Limit
	}
	limit, ok := t.webhooks.DeliveryPageLimit(asked)
	if !ok {
		return "", fmt.Errorf("limit is 1 to %d", entity.MaxDeliveryPage)
	}
	var before int64
	if p.Before != "" {
		if before, err = id("before", p.Before); err != nil {
			return "", err
		}
	}
	ds, err := t.webhooks.ListDeliveries(ctx, call.UserID, ws, hook, before, limit)
	if err != nil {
		return "", err
	}
	return string(mapper.FromWebhookDeliveryEntitiesToHTTPResponse(ds)), nil
}
