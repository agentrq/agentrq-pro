// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package webhook

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// A workspace keeps its webhooks when its id is reset, whatever Webhooks was
// then: on, off or not linked. They are sent its events, and none is left
// under the former id, whose sweep would delete it. Another's stay.
func TestServer_AWorkspaceKeepsItsWebhooksAtItsNewID(t *testing.T) {
	const alice, workspace, other = int64(482467435371298817), int64(100), int64(200)
	fakeCover(t)
	sent := make(receiver, 10)
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		h.HTTPClient = func(addon.HTTPOptions) *http.Client { return &http.Client{Transport: sent} }
		h.Open = func(sealed string) (string, error) { return sealed, nil }
		return AddOn.Build(h)
	}
	accountidtest.WorkspaceReset{
		AddOns: []addon.AddOn{licensed}, User: alice, Workspace: workspace,
		Before: func(t *testing.T, s *servertest.Server) {
			s.AddUser(alice, "Alice")
			s.AddWorkspace(workspace, alice, "alpha")
			s.AddWorkspace(other, alice, "beta")
			for id, ws := range map[int64]int64{1: workspace, 2: other} {
				w := model.Webhook{ID: id, WorkspaceID: ws, UserID: alice, URL: "https://receiver.test/hook", Events: `["task.created"]`, Secret: "whsec_c2VjcmV0", Enabled: true}
				if err := s.DB().Create(&w).Error; err != nil {
					t.Fatal(err)
				}
			}
		},
		After: func(t *testing.T, s *servertest.Server, now int64) {
			for ws, want := range map[int64]string{now: b62(1), other: b62(2)} {
				if code, body := s.Call(alice, "GET", "/workspaces/"+b62(ws)+"/webhooks", ""); code != http.StatusOK || strings.Count(body, `"url"`) != 1 || !strings.Contains(body, `"id":"`+want+`"`) {
					t.Errorf("workspace %d lists %d %s, want %s", ws, code, body, want)
				}
			}
			if code, body := s.Call(alice, "POST", "/workspaces/"+b62(now)+"/tasks", `{"task":{"title":"Ship it","createdBy":"human","assignee":"human"}}`); code >= 300 {
				t.Fatalf("creating a task answered %d %s", code, body)
			}
			select {
			case got := <-sent:
				if !strings.Contains(got, "Ship it") || !strings.Contains(got, `"workspaceId":"`+b62(now)+`"`) {
					t.Errorf("sent %s", got)
				}
			case <-time.After(20 * time.Second):
				t.Error("the task's event was not sent")
			}
		},
	}.OnEveryServer(t)
}

// A build that cannot read the workspace id resets does not go on: its sweep
// would delete the webhooks not moved.
func TestBuildSaysItsWorkspacesCatchUpFailed(t *testing.T) {
	down := errors.New("database unavailable")
	h := host(t, yamlConfig{yaml: "enabled: true"})
	h.WorkspaceIDResets = func(context.Context, time.Time) ([]addon.WorkspaceIDReset, error) { return nil, down }
	if _, err := build(h); !errors.Is(err, down) {
		t.Errorf("build = %v", err)
	}
}
