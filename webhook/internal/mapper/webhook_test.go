// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
)

func TestFromHTTPRequestToWebhookRequestEntity(t *testing.T) {
	read := func(body string) *entity.WebhookRequest {
		return mapRequest(t, "/", jsonRequest("/", body), FromHTTPRequestToWebhookRequestEntity)
	}
	if got := read(`not json`); got != nil {
		t.Errorf("invalid body = %+v, want nil", got)
	}
	got := read(`{"url":"https://x.test/h","description":"d","events":["task.created"],"enabled":false}`)
	if got == nil || got.URL == nil || *got.URL != "https://x.test/h" || got.Description == nil || *got.Description != "d" ||
		got.Events == nil || len(*got.Events) != 1 || (*got.Events)[0] != "task.created" || got.Enabled == nil || *got.Enabled {
		t.Errorf("full body = %+v", got)
	}
	got = read(`{}`)
	if got == nil || got.URL != nil || got.Description != nil || got.Events != nil || got.Enabled != nil {
		t.Errorf("empty body = %+v", got)
	}
}

func TestFromWebhookEntityToHTTPResponse(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	until := at.Add(time.Hour)
	w := entity.Webhook{
		ID: 1, WorkspaceID: 2, URL: "https://x.test/h", Description: "d", Events: []string{"*"}, Enabled: false,
		DisabledReason: "failing", FailingSince: &at, LastDeliveryAt: &at, LastStatus: "failed",
		CreatedAt: at, UpdatedAt: at, Secret: "whsec_x", PrevSecretUntil: &until,
	}
	want := `{"webhook":{"id":"00000000001","workspaceId":"00000000002","url":"https://x.test/h","description":"d","events":["*"],"enabled":false,` +
		`"disabledReason":"failing","failingSince":"2026-12-01T10:00:00Z","lastDeliveryAt":"2026-12-01T10:00:00Z","lastStatus":"failed",` +
		`"createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-01T10:00:00Z","secret":"whsec_x","previousSecretExpiresAt":"2026-12-01T11:00:00Z"}}`
	if got := string(FromWebhookEntityToHTTPResponse(w, false)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	// No events is an empty list, never null; the optional fields are left out.
	want = `{"webhooks":[{"id":"00000000003","workspaceId":"00000000002","url":"","description":"","events":[],"enabled":true,` +
		`"createdAt":"0001-01-01T00:00:00Z","updatedAt":"0001-01-01T00:00:00Z"}]}`
	if got := string(FromWebhookEntitiesToHTTPResponse([]entity.Webhook{{ID: 3, WorkspaceID: 2, Enabled: true}}, false)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := string(FromWebhookEntitiesToHTTPResponse(nil, false)); got != `{"webhooks":[]}` {
		t.Errorf("none = %s", got)
	}
}

func TestFromWebhookEventTypeEntitiesToHTTPResponse(t *testing.T) {
	got := string(FromWebhookEventTypeEntitiesToHTTPResponse([]entity.WebhookEventType{{Type: "task.created", Description: "A task was created"}}))
	if want := `{"eventTypes":[{"type":"task.created","description":"A task was created"}]}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := string(FromWebhookEventTypeEntitiesToHTTPResponse(nil)); got != `{"eventTypes":[]}` {
		t.Errorf("none = %s", got)
	}
}

func TestFromWebhookDeliveryEntityToHTTPResponse(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	d := entity.WebhookDelivery{ID: 5, MessageID: "msg_00000000005", EventType: "task.created", Status: 503, CreatedAt: at}
	want := `{"delivery":{"id":"00000000005","messageId":"msg_00000000005","eventType":"task.created","status":503,"createdAt":"2026-12-01T10:00:00Z"}}`
	if got := string(FromWebhookDeliveryEntityToHTTPResponse(d)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	want = `{"deliveries":[{"id":"00000000006","messageId":"","eventType":"","status":-1,"createdAt":"0001-01-01T00:00:00Z"}]}`
	if got := string(FromWebhookDeliveryEntitiesToHTTPResponse([]entity.WebhookDelivery{{ID: 6, Status: -1}})); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := string(FromWebhookDeliveryEntitiesToHTTPResponse(nil)); got != `{"deliveries":[]}` {
		t.Errorf("none = %s", got)
	}
}

func TestFromErrorToHTTPResponseAnswersWhatIsNotThere(t *testing.T) {
	if body, status := FromErrorToHTTPResponse(fmt.Errorf("wrapped: %w", entity.ErrConflict)); status != http.StatusConflict ||
		string(body) != `{"error":{"message":"the webhook was changed meanwhile; reload it and try again","code":409}}` {
		t.Errorf("conflict = %d %s", status, body)
	}
	body, status := FromErrorToHTTPResponse(fmt.Errorf("wrapped: %w", entity.ErrNotFound))
	if status != http.StatusNotFound || string(body) != `{"error":{"message":"not found","code":404}}` {
		t.Errorf("got %d %s", status, body)
	}
}

func TestFromErrorToHTTPResponseHidesAnyOtherError(t *testing.T) {
	body, status := FromErrorToHTTPResponse(errors.New("db down at 10.0.0.3"))
	if status != http.StatusInternalServerError || string(body) != `{"error":{"message":"internal server error","code":500}}` {
		t.Errorf("got %d %s", status, body)
	}
}

func TestFromErrorToHTTPResponseAnswersAWebhookError(t *testing.T) {
	body, status := FromErrorToHTTPResponse(&entity.WebhookError{Message: "x"})
	if status != http.StatusUnprocessableEntity || string(body) != `{"error":{"message":"x","code":422}}` {
		t.Errorf("got %d %s", status, body)
	}
}

func TestFromErrorToHTTPResponseAnswersAThrottledCheck(t *testing.T) {
	if _, status := FromErrorToHTTPResponse(&entity.WebhookError{Message: "x", Throttled: true}); status != http.StatusTooManyRequests {
		t.Errorf("got %d", status)
	}
}

func TestAListSomebodyMayOnlyReadSaysSo(t *testing.T) {
	if got := string(FromWebhookEntitiesToHTTPResponse(nil, true)); got != `{"webhooks":[],"readOnly":true}` {
		t.Errorf("list = %s", got)
	}
}

// A URL can hold a token anywhere but in the end of its host.
func TestAShortenedURLHoldsNoToken(t *testing.T) {
	for url, want := range map[string]string{
		"https://hooks.example.com/services/T0/s3cret?token=s3cret": "https://….example.com/…",
		"https://s3cret.m.example.net:8443/":                        "https://….example.net:8443/…",
		"https://example.com/s3cret":                                "https://example.com/…",
		"http://10.0.0.5:8443?s3cret":                               "http://10.0.0.5:8443/…",
		"http://[fd00::5]:8443/s3cret":                              "http://[fd00::5]:8443/…",
		"https://u:s3cret@hooks.example.com/s3cret#s3cret":          "https://….example.com/…",
		"https://hooks.example.com:s3cret/":                         "…",
		"https://s3cret。hooks。example．com/s3cret":                   "https://….example.com/…",
		"https://s3cret.hooks.ｅxample.com/s3cret":                   "https://….example.com/…",
		"https://s3cret.bücher.example/s3cret":                      "https://….bücher.example/…",
		"https://s3cret.ex\u2488mple.com/s3cret":                    "https://…/…",
	} {
		w := entity.Webhook{ID: 3, WorkspaceID: 2, URL: url}
		for _, got := range []string{string(FromWebhookEntityToHTTPResponse(w, true)), string(FromWebhookEntitiesToHTTPResponse([]entity.Webhook{w}, true)),
			string(FromWebhookEntitiesToToolResponse([]entity.Webhook{w}))} {
			if !strings.Contains(got, `"url":"`+want+`"`) || strings.Contains(got, "s3cret") {
				t.Errorf("%s is answered as %s", url, got)
			}
		}
		if got := string(FromWebhookEntityToHTTPResponse(w, false)); !strings.Contains(got, `"url":"`+url+`"`) {
			t.Errorf("who may change it is answered %s", got)
		}
	}
	// An agent may change what it is listed.
	if got := string(FromWebhookEntitiesToToolResponse(nil)); got != `{"webhooks":[]}` {
		t.Errorf("an agent is listed %s", got)
	}
}

func TestSomebodyElsesAccountIsForbidden(t *testing.T) {
	b, status := FromErrorToHTTPResponse(entity.ErrOwnAccountOnly)
	want := `{"error":{"message":"only somebody working in their own account can change its webhooks","code":403}}`
	if status != 403 || string(b) != want {
		t.Errorf("answered %d %s", status, b)
	}
}
