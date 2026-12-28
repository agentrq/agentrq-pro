// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/rs/zerolog"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq/backend/audit"
)

// Somebody working in another account is refused what would outlive their
// work there, before any controller is asked: it has none here.
func TestWhatOutlivesWorkInAnotherAccountIsRefused(t *testing.T) {
	app := fiber.New()
	app.Use(func(c fiber.Ctx) error {
		c.Locals("user_id", bobID)
		return c.Next()
	})
	p := withHost(Params{})
	var recorded []audit.Action
	refused := p.AuditRefused
	p.AuditRefused = func(c fiber.Ctx, a audit.Action, reason string) *zerolog.Event {
		recorded = append(recorded, a)
		return refused(c, a, reason)
	}
	Routes(p)(app.Group("/api/v1"))
	for _, c := range []struct{ method, path, body, message string }{
		{http.MethodPost, "/teams/" + wsID + "/invitations", `{"email":"x@example.com","version":1}`, "only somebody working in their own account can invite people"},
		{http.MethodPost, "/invitations/accept", `{"token":"t"}`, "switch to your own account to accept this invitation"},
		{http.MethodPost, "/invitations/" + wsID + "/accept", ``, "switch to your own account to accept this invitation"},
		{http.MethodPut, "/teams/" + wsID + "/team-workspaces/" + wsID + "/git-sync", `{"provider":"github","repo":"a/b","version":1}`, "only somebody working in their own account can set up Git sync"},
	} {
		req := httptest.NewRequest(c.method, "/api/v1"+c.path, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Account", aliceID)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		want := `{"error":{"message":"` + c.message + `","code":403,"reason":"ownAccountOnly"}}`
		if resp.StatusCode != http.StatusForbidden || string(b) != want {
			t.Errorf("%s %s answered %d %s", c.method, c.path, resp.StatusCode, b)
		}
	}
	want := []audit.Action{teamentity.AuditTeamInvitationCreate, teamentity.AuditTeamInvitationAccept, teamentity.AuditTeamInvitationAccept, teamentity.AuditTeamWorkspaceGitSyncSave}
	if !slices.Equal(recorded, want) {
		t.Errorf("the refusals are audited as %v, want %v", recorded, want)
	}
}
