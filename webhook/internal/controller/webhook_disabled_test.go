// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"strings"
	"testing"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// disabled stores a webhook turned off, with its log, for notifyDisabled.
func (f fixture) disabled(t *testing.T, ds ...model.WebhookDelivery) entity.StoredWebhook {
	t.Helper()
	w := model.Webhook{ID: 9, WorkspaceID: wsID, UserID: owner, URL: "https://hooks.example.com/in", Events: `["*"]`, Secret: "s", DisabledReason: DisabledFailing}
	if err := f.repo.Repository.CreateWebhook(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if len(ds) > 0 {
		if err := f.repo.Repository.CreateWebhookDeliveries(context.Background(), ds); err != nil {
			t.Fatal(err)
		}
	}
	return mapper.FromWebhookModelToStoredEntity(w)
}

// The email gives what the attempt that turned the webhook off was
// answered, not the log's newest delivery, which may not be sent yet.
func TestTheOwnerIsEmailedThatAWebhookWasTurnedOff(t *testing.T) {
	for name, tc := range map[string]struct {
		status int16
		want   string
	}{
		"with the last answer": {503, "Last answer: HTTP 503 Service Unavailable"},
		"with no answer":       {model.WebhookDeliveryNoAnswer, "Last answer: no answer"},
		"with none":            {model.WebhookDeliveryNotSent, "Last answer: none recorded"},
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			w := f.disabled(t, model.WebhookDelivery{ID: 31, WebhookID: 9, EventType: 1, Status: model.WebhookDeliveryNotSent})
			f.c.notifyDisabled(context.Background(), w, tc.status)
			sent := f.host.sent()
			if len(sent) != 1 {
				t.Fatalf("emailed %d", len(sent))
			}
			e := sent[0]
			link := origin + "/workspaces/" + idString(wsID) + "/settings?tab=addon-webhook-webhooks&webhook=" + idString(9)
			if e.userID != owner || e.subject != webhookDisabledSubject || !strings.HasPrefix(e.body, "Hi,\n") ||
				!strings.Contains(e.body, `your workspace "main" was turned off`) || !strings.Contains(e.body, w.URL) ||
				!strings.Contains(e.body, tc.want) || !strings.Contains(e.body, "Open its settings: "+link) {
				t.Errorf("email = %+v", e)
			}
		})
	}
}

func TestNoEmailWhenTheWorkspaceCannotBeRead(t *testing.T) {
	f := setup(t)
	w := f.disabled(t)
	f.host.set(func(h *host) { h.wsErr = errDown })
	f.c.notifyDisabled(context.Background(), w, 500)
	if sent := f.host.sent(); len(sent) != 0 {
		t.Errorf("emailed %+v", sent)
	}
	// An email the server cannot send is logged, nothing more.
	f.host.set(func(h *host) { h.wsErr, h.emailErr = nil, errDown })
	f.c.notifyDisabled(context.Background(), w, 500)
}

func TestAnswerOf(t *testing.T) {
	for status, want := range map[int16]string{
		model.WebhookDeliveryNotSent: "", model.WebhookDeliverySkipped: "", model.WebhookDeliveryNoAnswer: "no answer", 404: "HTTP 404 Not Found",
	} {
		if got := answerOf(status); got != want {
			t.Errorf("answerOf(%d) = %q", status, got)
		}
	}
}
