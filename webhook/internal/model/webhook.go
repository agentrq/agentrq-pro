// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "time"

// Webhook is an endpoint of a workspace's that is sent the workspace's
// events, signed as Standard Webhooks signs them.
type Webhook struct {
	ID          int64 `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
	WorkspaceID int64  `gorm:"not null;index:idx_addon_webhook_webhooks_workspace_id"`
	UserID      int64  `gorm:"not null"`
	URL         string `gorm:"type:varchar(2048);not null"`
	Description string `gorm:"type:varchar(255);not null"`
	// Events lists the event types sent, as JSON; "*" is every one.
	Events string `gorm:"type:text;not null"`
	// Secret is the signing secret, sealed; PrevSecret the one it replaced,
	// also signed with until PrevSecretUntil, so a receiver has time to
	// change it.
	Secret          string `gorm:"type:text;not null"`
	PrevSecret      string `gorm:"type:text;not null"`
	PrevSecretUntil *time.Time
	// Enabled has no default tag: GORM leaves a false out of the INSERT when
	// the column has one, and the default would win.
	Enabled bool `gorm:"not null"`
	// DisabledReason says why a webhook is off: empty when turned off by
	// hand, "failing" when its deliveries failed for a day, "imported" when it
	// came with an account's data and was never on here, "replaced" when a newer
	// one for its address was made while a reset id hid it.
	DisabledReason string `gorm:"type:varchar(32);not null"`
	// FailingSince is the first failed attempt since the last success.
	FailingSince   *time.Time
	LastDeliveryAt *time.Time
	// LastStatus is the last attempt's outcome.
	LastStatus int16 `gorm:"not null"`
}

// A webhook's LastStatus; 0 before its first attempt. Appended, never
// renumbered: the value is stored. 1 is retired.
const (
	WebhookDeliverySucceeded int16 = 2
	WebhookDeliveryFailed    int16 = 3
)

// WebhookDelivery is one event sent to one webhook, kept for its log.
type WebhookDelivery struct {
	// The webhook-id header is msg_ and this id in base62. A webhook's log is
	// read newest first, by id.
	ID        int64 `gorm:"primaryKey;autoIncrement:false;index:idx_addon_webhook_webhook_deliveries_webhook_id_id,priority:2"`
	WebhookID int64 `gorm:"not null;index:idx_addon_webhook_webhook_deliveries_webhook_id_id,priority:1"`
	// EventType is the event's code in the webhook package's catalog.
	EventType int16 `gorm:"not null"`
	// Status is the last attempt's HTTP status, WebhookDeliveryNotSent before
	// one, WebhookDeliveryNoAnswer when there was no answer, or
	// WebhookDeliverySkipped when its webhook was off by its turn.
	Status int16 `gorm:"not null"`
	// Payload is the message, until its last attempt: here, and not in the
	// queue's files, so it goes with the webhook wherever it was queued.
	Payload   []byte
	CreatedAt time.Time `gorm:"not null;index:idx_addon_webhook_webhook_deliveries_created_at"`
}

// A delivery's Status when it holds no HTTP status.
const (
	WebhookDeliveryNotSent  int16 = 0
	WebhookDeliveryNoAnswer int16 = -1
	WebhookDeliverySkipped  int16 = -2
)

// WebhookChange is what a person changes of a webhook; a nil field stays.
// Its outcome and its secret are never in it: RecordWebhookAttempt and
// RotateWebhookSecret write those, so a change cannot undo either.
type WebhookChange struct {
	URL, Description, Events *string
	// Enabled turns the webhook on or off. It applies only while the webhook
	// is still the other way.
	Enabled *bool
	// The next two go with Enabled, and are ignored without it: the reason
	// is written when set, and the failure clock cleared when asked.
	DisabledReason    *string
	ClearFailingSince bool
	UpdatedAt         time.Time
}

// Models are the add-on's tables.
func Models() []any { return []any{&Webhook{}, &WebhookDelivery{}} }

// Webhooks are an add-on: an add-on's tables are addon_<add-on>_<table>.

// TableName is the webhooks' table.
func (Webhook) TableName() string { return "addon_webhook_webhooks" }

// TableName is the delivery log's table.
func (WebhookDelivery) TableName() string { return "addon_webhook_webhook_deliveries" }
