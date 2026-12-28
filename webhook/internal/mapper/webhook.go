// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	view "github.com/agentrq/agentrq-pro/webhook/internal/view"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
)

// FromStringToID reads an id as the routes and tools write one, 0 for text
// that is not one.
func FromStringToID(s string) int64 { return monoflake.IDFromBase62(s).Int64() }

// FromHTTPRequestToWorkspaceID reads the workspace a request names, 0 for
// one that is not an id.
func FromHTTPRequestToWorkspaceID(c fiber.Ctx) int64 {
	return FromStringToID(c.Params("id"))
}

// FromHTTPRequestToWebhookIDs reads the workspace and webhook a request
// names, 0 for one that is not an id.
func FromHTTPRequestToWebhookIDs(c fiber.Ctx) (workspaceID, id int64) {
	return FromHTTPRequestToWorkspaceID(c), FromStringToID(c.Params("webhookId"))
}

// FromHTTPRequestToDeliveryPage reads which page of a webhook's log a request
// asks for: as many deliveries as asked, nil when it names no limit (an
// unreadable one reads as the default), older than before, 0 for the newest.
// ok is false for a before that is no id.
func FromHTTPRequestToDeliveryPage(c fiber.Ctx) (before int64, asked *int, ok bool) {
	if c.Query("limit") != "" {
		n := fiber.Query[int](c, "limit", entity.DefaultDeliveryPage)
		asked = &n
	}
	if s := c.Query("before"); s != "" {
		if before = FromStringToID(s); before == 0 {
			return 0, nil, false
		}
	}
	return before, asked, true
}

// FromToolToWebhookRequestEntity is a create from the tool's fields: the
// URL and events always, a description only when one is given.
func FromToolToWebhookRequestEntity(url, description string, events []string, enabled *bool) entity.WebhookRequest {
	rq := entity.WebhookRequest{URL: &url, Events: &events, Enabled: enabled}
	if description != "" {
		rq.Description = &description
	}
	return rq
}

// FromHTTPRequestToWebhookRequestEntity reads a webhook's create or change,
// or nil when the body is not one.
func FromHTTPRequestToWebhookRequestEntity(c fiber.Ctx) *entity.WebhookRequest {
	var v view.WebhookRequest
	if err := json.Unmarshal(c.Body(), &v); err != nil {
		return nil
	}
	return &entity.WebhookRequest{URL: v.URL, Description: v.Description, Events: v.Events, Enabled: v.Enabled}
}

// ASCIIHost is name as a request looks it up: "bücher。test" is
// "xn--bcher-kva.test". One that cannot be looked up is answered as it is.
func ASCIIHost(name string) string {
	if !isASCII(name) {
		if a, err := idna.Lookup.ToASCII(name); err == nil {
			return a
		}
	}
	return name
}

func isASCII(s string) bool { return len(s) == utf8.RuneCountInString(s) }

// ShortHost is the last two parts of a host's name: a receiver may have put a
// token before them. An IP address is whole.
func ShortHost(name string) string {
	// The parts are those of the name looked up: "。" splits them too.
	ascii := ASCIIHost(name)
	if !isASCII(ascii) {
		return "…"
	}
	parts := strings.Split(ascii, ".")
	if len(parts) < 3 || net.ParseIP(ascii) != nil {
		return name
	}
	end := strings.Join(parts[len(parts)-2:], ".")
	if ascii != name {
		// A name that was converted is shown in its own letters.
		if u, err := idna.ToUnicode(end); err == nil && !isASCII(name) {
			end = u
		}
	}
	return "…." + end
}

// shortURL is raw with no more than the end of its host: what is before and
// after it can be a credential.
func shortURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "…"
	}
	return u.Scheme + "://" + strings.Replace(u.Host, u.Hostname(), ShortHost(u.Hostname()), 1) + "/…"
}

func fromWebhookEntityToView(e entity.Webhook, short bool) view.Webhook {
	events := e.Events
	if events == nil {
		events = []string{}
	}
	if short {
		e.URL = shortURL(e.URL)
	}
	return view.Webhook{
		ID: monoflake.ID(e.ID).String(), WorkspaceID: monoflake.ID(e.WorkspaceID).String(),
		URL: e.URL, Description: e.Description, Events: events, Enabled: e.Enabled,
		DisabledReason: e.DisabledReason, FailingSince: e.FailingSince, LastDeliveryAt: e.LastDeliveryAt,
		LastStatus: e.LastStatus, CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, Secret: e.Secret,
		PreviousSecretExpiresAt: e.PrevSecretUntil,
	}
}

// FromWebhookEntityToHTTPResponse answers with one webhook, its URL shortened
// for a caller who may not see it whole.
func FromWebhookEntityToHTTPResponse(e entity.Webhook, short bool) []byte {
	b, _ := json.Marshal(view.WebhookResponse{Webhook: fromWebhookEntityToView(e, short)})
	return b
}

// FromWebhookEntitiesToHTTPResponse answers with a workspace's webhooks, and
// whether the caller may only read them: their URLs are shortened then.
func FromWebhookEntitiesToHTTPResponse(es []entity.Webhook, readOnly bool) []byte {
	b, _ := json.Marshal(view.ListWebhooksResponse{Webhooks: fromWebhookEntitiesToView(es, readOnly), ReadOnly: readOnly})
	return b
}

// FromWebhookEntitiesToToolResponse answers an agent with a workspace's
// webhooks, their URLs shortened.
func FromWebhookEntitiesToToolResponse(es []entity.Webhook) []byte {
	b, _ := json.Marshal(view.ListWebhooksResponse{Webhooks: fromWebhookEntitiesToView(es, true)})
	return b
}

func fromWebhookEntitiesToView(es []entity.Webhook, short bool) []view.Webhook {
	out := make([]view.Webhook, len(es))
	for i, e := range es {
		out[i] = fromWebhookEntityToView(e, short)
	}
	return out
}

// FromWebhookEventTypeEntitiesToHTTPResponse answers with the events a
// webhook may be sent.
func FromWebhookEventTypeEntitiesToHTTPResponse(es []entity.WebhookEventType) []byte {
	out := make([]view.WebhookEventType, len(es))
	for i, e := range es {
		out[i] = view.WebhookEventType{Type: e.Type, Description: e.Description}
	}
	b, _ := json.Marshal(view.WebhookEventTypesResponse{EventTypes: out})
	return b
}

func fromWebhookDeliveryEntityToView(e entity.WebhookDelivery) view.WebhookDelivery {
	return view.WebhookDelivery{
		ID: monoflake.ID(e.ID).String(), MessageID: e.MessageID, EventType: e.EventType, Status: e.Status, CreatedAt: e.CreatedAt,
	}
}

// FromWebhookDeliveryEntityToHTTPResponse answers with one delivery.
func FromWebhookDeliveryEntityToHTTPResponse(e entity.WebhookDelivery) []byte {
	b, _ := json.Marshal(view.WebhookDeliveryResponse{Delivery: fromWebhookDeliveryEntityToView(e)})
	return b
}

// FromWebhookDeliveryEntitiesToHTTPResponse answers with a page of a
// webhook's log.
func FromWebhookDeliveryEntitiesToHTTPResponse(es []entity.WebhookDelivery) []byte {
	out := make([]view.WebhookDelivery, len(es))
	for i, e := range es {
		out[i] = fromWebhookDeliveryEntityToView(e)
	}
	b, _ := json.Marshal(view.ListWebhookDeliveriesResponse{Deliveries: out})
	return b
}

// FromErrorToHTTPResponse is an error's body and status, as the server's
// own routes answer one.
func FromErrorToHTTPResponse(err error) ([]byte, int) {
	code, msg := http.StatusInternalServerError, "internal server error"
	var webhookErr *entity.WebhookError
	switch {
	case errors.Is(err, entity.ErrNotFound):
		code, msg = http.StatusNotFound, "not found"
	case errors.Is(err, entity.ErrOwnAccountOnly):
		code, msg = http.StatusForbidden, entity.ErrOwnAccountOnly.Error()
	case errors.Is(err, entity.ErrConflict):
		code, msg = http.StatusConflict, entity.ErrConflict.Error()
	case errors.As(err, &webhookErr):
		code, msg = http.StatusUnprocessableEntity, webhookErr.Message
		if webhookErr.Throttled {
			code = http.StatusTooManyRequests
		}
	}
	b, _ := json.Marshal(view.ErrorResponse{Error: view.Error{Message: msg, Code: code}})
	return b, code
}
