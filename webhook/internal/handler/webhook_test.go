// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	webhookctrl "github.com/agentrq/agentrq-pro/webhook/internal/controller"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
)

// fakeWebhooks records what reaches the controller and answers with err.
type fakeWebhooks struct {
	webhookctrl.Controller
	err                  error
	called               string
	user, ws, id, before int64
	limit                int
	req                  entity.WebhookRequest
}

func (f *fakeWebhooks) note(called string, user, ws, id int64) {
	f.called, f.user, f.ws, f.id = called, user, ws, id
}

func (f *fakeWebhooks) hook() entity.Webhook {
	return entity.Webhook{ID: 9, WorkspaceID: 5, URL: "https://x.test/h", Events: []string{"*"}}
}

func (f *fakeWebhooks) delivery() entity.WebhookDelivery {
	return entity.WebhookDelivery{ID: 11, MessageID: "msg_1", EventType: "webhook.tested"}
}

func (f *fakeWebhooks) EventTypes() []entity.WebhookEventType {
	f.called = "EventTypes"
	return []entity.WebhookEventType{{Type: "task.created", Description: "d"}}
}

func (f *fakeWebhooks) List(_ context.Context, user, ws int64) ([]entity.Webhook, error) {
	f.note("List", user, ws, 0)
	return []entity.Webhook{f.hook()}, f.err
}

func (f *fakeWebhooks) Get(_ context.Context, user, ws, id int64) (entity.Webhook, error) {
	f.note("Get", user, ws, id)
	return f.hook(), f.err
}

func (f *fakeWebhooks) Create(_ context.Context, user, ws int64, req entity.WebhookRequest) (entity.Webhook, error) {
	f.note("Create", user, ws, 0)
	f.req = req
	w := f.hook()
	w.Secret = "whsec_new"
	return w, f.err
}

func (f *fakeWebhooks) Update(_ context.Context, user, ws, id int64, req entity.WebhookRequest) (entity.Webhook, error) {
	f.note("Update", user, ws, id)
	f.req = req
	return f.hook(), f.err
}

func (f *fakeWebhooks) Delete(_ context.Context, user, ws, id int64) error {
	f.note("Delete", user, ws, id)
	return f.err
}

func (f *fakeWebhooks) RevealSecret(_ context.Context, user, ws, id int64) (entity.Webhook, error) {
	f.note("RevealSecret", user, ws, id)
	w := f.hook()
	w.Secret = "whsec_shown"
	return w, f.err
}

func (f *fakeWebhooks) RotateSecret(_ context.Context, user, ws, id int64) (entity.Webhook, error) {
	f.note("RotateSecret", user, ws, id)
	w := f.hook()
	w.Secret = "whsec_rotated"
	return w, f.err
}

func (f *fakeWebhooks) Test(_ context.Context, user, ws, id int64) (entity.WebhookDelivery, error) {
	f.note("Test", user, ws, id)
	return f.delivery(), f.err
}

// DeliveryPageLimit answers as the controller does.
func (f *fakeWebhooks) DeliveryPageLimit(asked *int) (int, bool) {
	if asked == nil {
		return entity.DefaultDeliveryPage, true
	}
	return *asked, *asked >= 1 && *asked <= entity.MaxDeliveryPage
}

func (f *fakeWebhooks) ListDeliveries(_ context.Context, user, ws, id, before int64, limit int) ([]entity.WebhookDelivery, error) {
	f.note("ListDeliveries", user, ws, id)
	f.before, f.limit = before, limit
	return []entity.WebhookDelivery{f.delivery()}, f.err
}

var (
	whWS       = monoflake.ID(5).String()
	whID       = monoflake.ID(9).String()
	whDelivery = monoflake.ID(11).String()
	whBefore   = monoflake.ID(30).String()
)

var userText = monoflake.ID(42).String()

// webhookApp mounts the add-on's routes on /api/v1, behind a stand-in for
// the auth middleware, which the host's PersonID and AccountID read.
func webhookApp(t *testing.T, webhooks *fakeWebhooks) *fiber.App {
	t.Helper()
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		c.Locals("user_id", userText)
		return c.Next()
	})
	signedIn := func(c fiber.Ctx) string {
		id, _ := c.Locals("user_id").(string)
		return id
	}
	Routes(webhooks, signedIn, signedIn)(app.Group("/api/v1"))
	return app
}

var jsonHeader = map[string]string{"Content-Type": "application/json"}

func hookRequest(t *testing.T, app *fiber.App, method, url string, body []byte, header map[string]string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, url, bytes.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestNoSignedInPersonOwnsNothing(t *testing.T) {
	webhooks := &fakeWebhooks{}
	app := fiber.New()
	nobody := func(fiber.Ctx) string { return "" }
	Routes(webhooks, nobody, nobody)(app.Group("/api/v1"))
	hookRequest(t, app, http.MethodGet, "/api/v1/workspaces/"+whWS+"/webhooks", nil, nil)
	if webhooks.called != "List" || webhooks.user != 0 {
		t.Errorf("called %q as user %d", webhooks.called, webhooks.user)
	}
}

func TestWebhookRoutes(t *testing.T) {
	webhooks := &fakeWebhooks{}
	app := webhookApp(t, webhooks)
	base := "/api/v1/workspaces/" + whWS + "/webhooks"
	one := base + "/" + whID

	for _, tc := range []struct {
		method, url, body string
		status            int
		called, want      string
	}{
		{http.MethodGet, "/api/v1/webhooks/eventTypes", "", http.StatusOK, "EventTypes", `{"eventTypes":[{"type":"task.created","description":"d"}]}`},
		{http.MethodGet, base, "", http.StatusOK, "List", `{"webhooks":[{"id":"` + whID + `"`},
		{http.MethodPost, base, `{"url":"https://x.test/h","events":["*"]}`, http.StatusCreated, "Create", `"secret":"whsec_new"`},
		{http.MethodGet, one, "", http.StatusOK, "Get", `{"webhook":{"id":"` + whID + `"`},
		{http.MethodPatch, one, `{"enabled":false}`, http.StatusOK, "Update", `{"webhook":{"id":"` + whID + `"`},
		{http.MethodPost, one + "/secret/reveal", "", http.StatusOK, "RevealSecret", `"secret":"whsec_shown"`},
		{http.MethodPost, one + "/secret/rotate", "", http.StatusOK, "RotateSecret", `"secret":"whsec_rotated"`},
		{http.MethodPost, one + "/test", "", http.StatusAccepted, "Test", `{"delivery":{"id":"` + whDelivery + `"`},
		{http.MethodGet, one + "/deliveries", "", http.StatusOK, "ListDeliveries", `{"deliveries":[{"id":"` + whDelivery + `"`},
		{http.MethodDelete, one, "", http.StatusNoContent, "Delete", ``},
	} {
		webhooks.called, webhooks.user, webhooks.ws, webhooks.id = "", 0, 0, 0
		status, body := hookRequest(t, app, tc.method, tc.url, []byte(tc.body), jsonHeader)
		if status != tc.status || webhooks.called != tc.called || !strings.Contains(body, tc.want) {
			t.Errorf("%s %s = %d %s, called %q", tc.method, tc.url, status, body, webhooks.called)
		}
		if tc.called != "EventTypes" && (webhooks.user != 42 || webhooks.ws != 5) {
			t.Errorf("%s %s reached user %d, workspace %d", tc.method, tc.url, webhooks.user, webhooks.ws)
		}
		if strings.Contains(tc.url, whID) && webhooks.id != 9 {
			t.Errorf("%s %s reached webhook %d", tc.method, tc.url, webhooks.id)
		}
		if tc.status != http.StatusNoContent && !strings.HasPrefix(body, "{") {
			t.Errorf("%s %s answered %q", tc.method, tc.url, body)
		}
	}
	if webhooks.limit != defaultWebhookDeliveryPage || webhooks.before != 0 {
		t.Errorf("default page = before %d, limit %d", webhooks.before, webhooks.limit)
	}

	status, _ := hookRequest(t, app, http.MethodGet, one+"/deliveries?limit=100&before="+whBefore, nil, nil)
	if status != http.StatusOK || webhooks.limit != 100 || webhooks.before != 30 {
		t.Errorf("paged = %d, before %d, limit %d", status, webhooks.before, webhooks.limit)
	}
}

func TestWebhookRoutesReadTheBody(t *testing.T) {
	webhooks := &fakeWebhooks{}
	app := webhookApp(t, webhooks)
	one := "/api/v1/workspaces/" + whWS + "/webhooks/" + whID
	if status, _ := hookRequest(t, app, http.MethodPatch, one, []byte(`{"url":"https://y.test","description":"d","events":["task.created"],"enabled":true}`), jsonHeader); status != http.StatusOK {
		t.Fatalf("update = %d", status)
	}
	r := webhooks.req
	if r.URL == nil || *r.URL != "https://y.test" || r.Description == nil || *r.Description != "d" ||
		r.Events == nil || len(*r.Events) != 1 || r.Enabled == nil || !*r.Enabled {
		t.Errorf("update request = %+v", r)
	}
}

func TestWebhookRoutesRefuseABadRequest(t *testing.T) {
	webhooks := &fakeWebhooks{}
	app := webhookApp(t, webhooks)
	base := "/api/v1/workspaces/" + whWS + "/webhooks"
	one := base + "/" + whID
	bad := "/api/v1/workspaces/!/webhooks"
	for name, r := range map[string]struct {
		method, url, body string
		status            int
	}{
		"a list of no workspace":     {http.MethodGet, bad, "", http.StatusBadRequest},
		"a create of no workspace":   {http.MethodPost, bad, `{}`, http.StatusBadRequest},
		"a create not JSON":          {http.MethodPost, base, `{`, http.StatusBadRequest},
		"a get of no workspace":      {http.MethodGet, bad + "/" + whID, "", http.StatusBadRequest},
		"a get of no webhook":        {http.MethodGet, base + "/!", "", http.StatusBadRequest},
		"an update of no webhook":    {http.MethodPatch, base + "/!", `{}`, http.StatusBadRequest},
		"an update not JSON":         {http.MethodPatch, one, `{`, http.StatusUnprocessableEntity},
		"a delete of no webhook":     {http.MethodDelete, base + "/!", "", http.StatusBadRequest},
		"a delete of no workspace":   {http.MethodDelete, bad + "/" + whID, "", http.StatusBadRequest},
		"a reveal of no webhook":     {http.MethodPost, base + "/!/secret/reveal", "", http.StatusBadRequest},
		"a rotate of no webhook":     {http.MethodPost, base + "/!/secret/rotate", "", http.StatusBadRequest},
		"a test of no webhook":       {http.MethodPost, base + "/!/test", "", http.StatusBadRequest},
		"a test of no workspace":     {http.MethodPost, bad + "/" + whID + "/test", "", http.StatusBadRequest},
		"deliveries of no webhook":   {http.MethodGet, base + "/!/deliveries", "", http.StatusBadRequest},
		"deliveries of no workspace": {http.MethodGet, bad + "/" + whID + "/deliveries", "", http.StatusBadRequest},
		"a page of none":             {http.MethodGet, one + "/deliveries?limit=0", "", http.StatusBadRequest},
		"a page too long":            {http.MethodGet, one + "/deliveries?limit=101", "", http.StatusBadRequest},
		"a page before no id":        {http.MethodGet, one + "/deliveries?before=!", "", http.StatusBadRequest},
	} {
		webhooks.called = ""
		status, body := hookRequest(t, app, r.method, r.url, []byte(r.body), jsonHeader)
		if status != r.status || webhooks.called != "" {
			t.Errorf("%s: %d %s, called %q", name, status, body, webhooks.called)
		}
		if r.status == http.StatusUnprocessableEntity && !strings.Contains(body, "the body is not a webhook") {
			t.Errorf("%s: %s", name, body)
		}
	}
}

func TestWebhookRoutesAnswerTheControllersError(t *testing.T) {
	base := "/api/v1/workspaces/" + whWS + "/webhooks"
	one := base + "/" + whID
	routes := []struct{ method, url, body string }{
		{http.MethodGet, base, ""},
		{http.MethodPost, base, `{"url":"https://x.test/h"}`},
		{http.MethodGet, one, ""},
		{http.MethodPatch, one, `{}`},
		{http.MethodDelete, one, ""},
		{http.MethodPost, one + "/secret/reveal", ""},
		{http.MethodPost, one + "/secret/rotate", ""},
		{http.MethodPost, one + "/test", ""},
		{http.MethodGet, one + "/deliveries", ""},
	}
	for _, e := range []struct {
		err    error
		status int
		msg    string
	}{
		{entity.ErrNotFound, http.StatusNotFound, "not found"},
		{&entity.WebhookError{Message: "a webhook's URL must be https"}, http.StatusUnprocessableEntity, "a webhook's URL must be https"},
		{errors.New("db down"), http.StatusInternalServerError, ""},
		{&entity.WebhookError{Message: "too many", Throttled: true}, http.StatusTooManyRequests, "too many"},
	} {
		webhooks := &fakeWebhooks{err: e.err}
		app := webhookApp(t, webhooks)
		for _, r := range routes {
			status, body := hookRequest(t, app, r.method, r.url, []byte(r.body), jsonHeader)
			if status != e.status || !strings.Contains(body, e.msg) || !strings.HasPrefix(body, `{"error":`) {
				t.Errorf("%s %s with %v = %d %s", r.method, r.url, e.err, status, body)
			}
		}
	}
}

func TestAThrottledCheckSaysWhenToRetry(t *testing.T) {
	app := webhookApp(t, &fakeWebhooks{err: &entity.WebhookError{Message: "too many", Throttled: true}})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces/"+whWS+"/webhooks", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "60" {
		t.Errorf("got %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
}

// Somebody working in another account reads its webhooks and is refused every
// change, before the controller is asked for it.
func TestAnotherAccountsWebhooksAreOnlyRead(t *testing.T) {
	webhooks := &fakeWebhooks{}
	app := fiber.New()
	Routes(webhooks, func(fiber.Ctx) string { return monoflake.ID(41).String() },
		func(fiber.Ctx) string { return userText })(app.Group("/api/v1"))
	base := "/api/v1/workspaces/" + whWS + "/webhooks"
	one := base + "/" + whID
	const refused = `{"error":{"message":"only somebody working in their own account can change its webhooks","code":403}}`
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, base},
		{http.MethodPatch, one},
		{http.MethodDelete, one},
		{http.MethodPost, one + "/secret/reveal"},
		{http.MethodPost, one + "/secret/rotate"},
		{http.MethodPost, one + "/test"},
	} {
		webhooks.called = ""
		code, body := hookRequest(t, app, c.method, c.path, []byte(`{}`), jsonHeader)
		if code != http.StatusForbidden || body != refused || webhooks.called != "" {
			t.Errorf("%s %s answered %d %s and called %q", c.method, c.path, code, body, webhooks.called)
		}
	}
	code, body := hookRequest(t, app, http.MethodGet, base, nil, nil)
	if code != http.StatusOK || !strings.Contains(body, `"readOnly":true`) || !strings.Contains(body, `"url":"https://x.test/…"`) || webhooks.user != 42 {
		t.Errorf("list answered %d %s for account %d", code, body, webhooks.user)
	}
	for _, path := range []string{one, one + "/deliveries"} {
		if code, body := hookRequest(t, app, http.MethodGet, path, nil, nil); code != http.StatusOK || strings.Contains(body, "x.test/h") || webhooks.user != 42 {
			t.Errorf("GET %s answered %d %s for account %d", path, code, body, webhooks.user)
		}
	}
}
