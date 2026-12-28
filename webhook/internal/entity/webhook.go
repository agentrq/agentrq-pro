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

// ErrOwnAccountOnly refuses a change by somebody who works in another account
// than their own.
const ErrOwnAccountOnly err = "only somebody working in their own account can change its webhooks"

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

// StoredWebhook is a webhook as the controller works with it: with its owner
// and its secrets as stored, sealed. A caller is only given the Webhook in it.
type StoredWebhook struct {
	Webhook
	UserID int64
	// SealedPrevSecret is the secret a rotation replaced, or empty.
	SealedSecret, SealedPrevSecret string
}

// WebhookChange is what a change writes of a webhook; a nil field stays.
type WebhookChange struct {
	URL, Description *string
	Events           *[]string
	// Enabled applies only while the webhook is still the other way, and the
	// next two only with it.
	Enabled           *bool
	DisabledReason    *string
	ClearFailingSince bool
	UpdatedAt         time.Time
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
