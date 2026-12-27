// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"encoding/json"
	"time"

	"github.com/mustafaturan/monoflake"

	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

func idString(id int64) string { return monoflake.ID(id).String() }

func toDeliveryEntity(d model.WebhookDelivery) entity.WebhookDelivery {
	return mapper.FromWebhookDeliveryModelToEntity(d, message{id: d.ID}.messageID(), eventNames[d.EventType])
}

// envelope is a message's body as Standard Webhooks writes one.
func envelope(typ string, at time.Time, data any) ([]byte, error) {
	return json.Marshal(struct {
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		Data      any       `json:"data"`
	}{typ, at.UTC(), data})
}
