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
	"testing"
	"time"

	importsctrl "github.com/agentrq/agentrq-pro/imports/internal/controller"
	"github.com/agentrq/agentrq-pro/imports/internal/entity"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
)

// fakeImports records what reaches the controller and answers with err.
type fakeImports struct {
	importsctrl.Controller
	err     error
	user    int64
	body    []byte
	confirm bool
	calls   int
}

func (f *fakeImports) Import(_ context.Context, user int64, gz []byte, confirm bool) (entity.Import, error) {
	f.calls++
	f.user, f.body, f.confirm = user, gz, confirm
	if f.err != nil {
		return entity.Import{}, f.err
	}
	if !confirm {
		return entity.Import{Status: entity.JobChecked, Counts: entity.Counts{Tasks: 1, Unchanged: 3, Skipped: []string{"a task is left out"}}}, nil
	}
	return entity.Import{ID: 9, Status: entity.JobQueued, Counts: entity.Counts{Workspaces: 1, Tasks: 2}}, nil
}

var userText = monoflake.ID(42).String()

// importApp mounts the add-on's routes on /api/v1, behind a stand-in for
// the auth middleware, which the host's UserID reads.
func importApp(f *fakeImports, user string) *fiber.App {
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		c.Locals("user_id", user)
		return c.Next()
	})
	Routes(f, func(c fiber.Ctx) string {
		id, _ := c.Locals("user_id").(string)
		return id
	})(app.Group("/api/v1"))
	return app
}

func post(t *testing.T, app *fiber.App, body []byte) (*http.Response, string) {
	t.Helper()
	return postTo(t, app, "/api/v1/account/import?confirm=true", body)
}

func postTo(t *testing.T, app *fiber.App, path string, body []byte) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/gzip")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestAnUploadIsAccepted(t *testing.T) {
	f := &fakeImports{}
	resp, body := post(t, importApp(f, userText), []byte{0x1f, 0x8b, 1})
	if resp.StatusCode != http.StatusAccepted || resp.Header.Get("Content-Type") != "application/json" {
		t.Errorf("status %d, %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	want := `{"id":"` + monoflake.ID(9).String() + `","status":"queued","counts":{"workspaces":1,"tasks":2,"messages":0,"memories":0,"presets":0,"panoDocs":0,"settings":0,"unchanged":0,"skipped":[]}}`
	if body != want {
		t.Errorf("body = %s", body)
	}
	if f.user != 42 || !bytes.Equal(f.body, []byte{0x1f, 0x8b, 1}) || !f.confirm {
		t.Errorf("controller got %d, %v, confirm %v", f.user, f.body, f.confirm)
	}
}

// Without ?confirm=true an upload is only checked, for the person to approve.
func TestAnUploadIsCheckedFirst(t *testing.T) {
	f := &fakeImports{}
	app := importApp(f, userText)
	for _, path := range []string{"/api/v1/account/import", "/api/v1/account/import?confirm=yes"} {
		resp, body := postTo(t, app, path, []byte{0x1f, 0x8b, 1})
		want := `{"status":"checked","counts":{"workspaces":0,"tasks":1,"messages":0,"memories":0,"presets":0,"panoDocs":0,"settings":0,"unchanged":3,"skipped":["a task is left out"]}}`
		if resp.StatusCode != http.StatusOK || body != want || f.confirm {
			t.Errorf("%s: %d %s, confirm %v", path, resp.StatusCode, body, f.confirm)
		}
	}
}

func TestNoSignedInPersonOwnsNothing(t *testing.T) {
	f := &fakeImports{}
	post(t, importApp(f, ""), nil)
	if f.calls != 1 || f.user != 0 {
		t.Errorf("calls %d as %d", f.calls, f.user)
	}
}

func TestRefusals(t *testing.T) {
	f := &fakeImports{err: &entity.ImportError{Status: 422, Message: "This file cannot be imported: a", Reasons: []string{"a"}}}
	app := importApp(f, userText)
	resp, body := post(t, app, nil)
	if resp.StatusCode != 422 || body != `{"error":{"message":"This file cannot be imported: a","code":422},"reasons":["a"]}` || resp.Header.Get("Retry-After") != "" {
		t.Errorf("refused: %d %s", resp.StatusCode, body)
	}

	f.err = errors.New("database down")
	if resp, body := post(t, app, nil); resp.StatusCode != 500 || body != `{"error":{"message":"Something went wrong on our side; try again later","code":500},"reasons":[]}` {
		t.Errorf("failing: %d %s", resp.StatusCode, body)
	}
	f.err = entity.ErrNotFound
	if resp, _ := post(t, app, nil); resp.StatusCode != 404 {
		t.Errorf("no account: %d", resp.StatusCode)
	}
}

// Past the daily cap, Retry-After says when the next is taken.
func TestTheDailyCapSaysWhenToRetry(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	f := &fakeImports{err: &entity.ImportError{Status: 429, Message: "You can import 2 times a day", RetryAt: now.Add(90 * time.Minute)}}
	app := fiber.New()
	h := &handler{imports: f, userID: func(fiber.Ctx) string { return userText }, now: func() time.Time { return now }}
	app.Post("/api/v1/account/import", h.importAccount())
	resp, body := post(t, app, nil)
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "5400" || body != `{"error":{"message":"You can import 2 times a day","code":429},"reasons":[]}` {
		t.Errorf("capped: %d %q %s", resp.StatusCode, resp.Header.Get("Retry-After"), body)
	}
}
