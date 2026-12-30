// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"reflect"
	"testing"
	"time"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

func TestFromWebhookModelToEntityReportsTheLastOutcome(t *testing.T) {
	until := time.Now()
	w := FromWebhookModelToEntity(model.Webhook{Events: `["*"]`, LastStatus: model.WebhookDeliverySucceeded, PrevSecret: "x", PrevSecretUntil: &until})
	if w.LastStatus != "succeeded" || w.PrevSecretUntil != &until {
		t.Errorf("entity = %+v", w)
	}
	if w := FromWebhookModelToEntity(model.Webhook{Events: `[]`, PrevSecretUntil: &until}); w.PrevSecretUntil != nil || w.LastStatus != "" {
		t.Errorf("no previous secret: %+v", w)
	}
	if statusName(9) != "" {
		t.Error("an unknown status has a name")
	}
}

func TestFromModelsAndToolFields(t *testing.T) {
	at := time.Unix(100, 0)
	d := FromWebhookDeliveryModelToEntity(model.WebhookDelivery{ID: 7, Status: -1, CreatedAt: at}, "msg_x", "ping")
	if d.ID != 7 || d.MessageID != "msg_x" || d.EventType != "ping" || d.Status != -1 || !d.CreatedAt.Equal(at) {
		t.Errorf("delivery = %+v", d)
	}
	if statusName(model.WebhookDeliveryFailed) != "failed" {
		t.Error("a failed delivery's status has no name")
	}
	rq := FromToolToWebhookRequestEntity("u", "", []string{"*"}, nil)
	if *rq.URL != "u" || rq.Description != nil || len(*rq.Events) != 1 || rq.Enabled != nil {
		t.Errorf("request = %+v", rq)
	}
	if rq := FromToolToWebhookRequestEntity("u", "d", nil, new(bool)); *rq.Description != "d" || *rq.Enabled {
		t.Errorf("request with a description = %+v", rq)
	}
}

func TestAStoredWebhookAndItsChange(t *testing.T) {
	at := time.Unix(100, 0)
	row := model.Webhook{
		ID: 1, WorkspaceID: 2, UserID: 3, URL: "u", Description: "d", Events: `["*"]`,
		Secret: "s", Enabled: true, DisabledReason: "r", CreatedAt: at, UpdatedAt: at,
	}
	stored := FromWebhookModelToStoredEntity(row)
	if stored.UserID != 3 || stored.SealedSecret != "s" || stored.SealedPrevSecret != "" || stored.Secret != "" {
		t.Errorf("stored = %+v", stored)
	}
	if got := FromStoredWebhookEntityToModel(stored); !reflect.DeepEqual(got, row) {
		t.Errorf("row = %+v", got)
	}
	url, events, on := "u2", []string{"task.created"}, true
	ch := FromWebhookChangeEntityToModel(entity.WebhookChange{
		URL: &url, Events: &events, Enabled: &on, DisabledReason: new(string), ClearFailingSince: true, UpdatedAt: at,
	})
	if ch.URL != &url || ch.Description != nil || *ch.Events != `["task.created"]` || ch.Enabled != &on ||
		*ch.DisabledReason != "" || !ch.ClearFailingSince || !ch.UpdatedAt.Equal(at) {
		t.Errorf("change = %+v", ch)
	}
	if got := FromWebhookChangeEntityToModel(entity.WebhookChange{}); got.Events != nil {
		t.Errorf("no events = %+v", got)
	}
}
