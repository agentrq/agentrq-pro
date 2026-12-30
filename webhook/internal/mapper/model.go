// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

func statusName(s int16) string {
	switch s {
	case model.WebhookDeliverySucceeded:
		return "succeeded"
	case model.WebhookDeliveryFailed:
		return "failed"
	}
	return ""
}

// FromWebhookModelToEntity is a stored webhook, without its secrets.
func FromWebhookModelToEntity(w model.Webhook) entity.Webhook {
	var events []string
	_ = json.Unmarshal([]byte(w.Events), &events) // written by the controller, a JSON list
	out := entity.Webhook{
		ID: w.ID, WorkspaceID: w.WorkspaceID, URL: w.URL, Description: w.Description, Events: events,
		Enabled: w.Enabled, DisabledReason: w.DisabledReason, FailingSince: w.FailingSince,
		LastDeliveryAt: w.LastDeliveryAt, LastStatus: statusName(w.LastStatus),
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
	if w.PrevSecret != "" {
		out.PrevSecretUntil = w.PrevSecretUntil
	}
	return out
}

// FromWebhookModelToStoredEntity is a stored webhook as the controller works
// with it.
func FromWebhookModelToStoredEntity(w model.Webhook) entity.StoredWebhook {
	return entity.StoredWebhook{
		Webhook: FromWebhookModelToEntity(w), UserID: w.UserID,
		SealedSecret: w.Secret, SealedPrevSecret: w.PrevSecret,
	}
}

// FromStoredWebhookEntityToModel is the row of a webhook being created, which
// has no outcome yet.
func FromStoredWebhookEntityToModel(w entity.StoredWebhook) model.Webhook {
	return model.Webhook{
		ID: w.ID, WorkspaceID: w.WorkspaceID, UserID: w.UserID, URL: w.URL, Description: w.Description,
		Events: eventsJSON(w.Events), Secret: w.SealedSecret, Enabled: w.Enabled,
		DisabledReason: w.DisabledReason,
		CreatedAt:      w.CreatedAt, UpdatedAt: w.UpdatedAt,
	}
}

// FromWebhookChangeEntityToModel is a change as the repository writes it.
func FromWebhookChangeEntityToModel(ch entity.WebhookChange) model.WebhookChange {
	out := model.WebhookChange{
		URL: ch.URL, Description: ch.Description, Enabled: ch.Enabled,
		DisabledReason: ch.DisabledReason, ClearFailingSince: ch.ClearFailingSince, UpdatedAt: ch.UpdatedAt,
	}
	if ch.Events != nil {
		events := eventsJSON(*ch.Events)
		out.Events = &events
	}
	return out
}

func eventsJSON(events []string) string {
	b, _ := json.Marshal(events) // strings only: it cannot fail
	return string(b)
}

// FromWebhookDeliveryModelToEntity is a delivery of the log, with the id its
// message was sent under and the name of its event.
func FromWebhookDeliveryModelToEntity(d model.WebhookDelivery, messageID, eventType string) entity.WebhookDelivery {
	return entity.WebhookDelivery{
		ID: d.ID, MessageID: messageID, EventType: eventType,
		Status: int(d.Status), CreatedAt: d.CreatedAt,
	}
}
