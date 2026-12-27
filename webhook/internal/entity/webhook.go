// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"time"

	"github.com/agentrq/agentrq/backend/addon"
)

// ErrNotFound is what is not there, or is not the caller's: the server's own.
var ErrNotFound = addon.ErrNotFound

type err string

func (e err) Error() string { return string(e) }

// ErrConflict is a change to a webhook that was changed since it was read:
// turned off by the server for failing, or its secret rotated.
const ErrConflict err = "the webhook was changed meanwhile; reload it and try again"

// A page of a webhook's log: how many deliveries one has unless asked for
// another number, and at most.
const (
	DefaultDeliveryPage = 25
	MaxDeliveryPage     = 100
)

// Webhook is an endpoint a workspace sends its events to.
type Webhook struct {
	ID             int64
	WorkspaceID    int64
	URL            string
	Description    string
	Events         []string
	Enabled        bool
	DisabledReason string
	FailingSince   *time.Time
	LastDeliveryAt *time.Time
	// LastStatus is the last delivery's: "pending", "succeeded", "failed",
	// or empty before the first.
	LastStatus string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// Secret is set only when it is asked for: on create, on rotation and
	// when revealed.
	Secret string
	// PrevSecretUntil is when the secret a rotation replaced stops being
	// signed with.
	PrevSecretUntil *time.Time
}

// WebhookRequest creates a webhook, or changes the fields it sets.
type WebhookRequest struct {
	URL         *string
	Description *string
	Events      *[]string
	Enabled     *bool
}

// WebhookDelivery is one event sent to a webhook, and how it went. Its
// message is never kept.
type WebhookDelivery struct {
	ID        int64
	MessageID string
	EventType string
	// Status is the last attempt's HTTP status: 0 before one, -1 when there
	// was no answer.
	Status    int
	CreatedAt time.Time
}

// WebhookEventType is an event a webhook may be sent.
type WebhookEventType struct {
	Type        string
	Description string
}

// WebhookError is a request a webhook cannot take: Message says why.
type WebhookError struct {
	Message string
	// Throttled is a request over a rate limit.
	Throttled bool
}

func (e *WebhookError) Error() string { return e.Message }
