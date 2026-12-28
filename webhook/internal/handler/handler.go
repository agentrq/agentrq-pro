// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package handler serves the webhooks' REST routes.
package handler

import (
	"context"
	"time"

	webhookctrl "github.com/agentrq/agentrq-pro/webhook/internal/controller"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/gofiber/fiber/v3"
)

const (
	_headerContentType = fiber.HeaderContentType
	_mimeJSON          = fiber.MIMEApplicationJSON
	requestTimeout     = 30 * time.Second
)

var _invalidPayload = []byte(`{"error":{"message":"invalid request payload","code":400}}`)

type handler struct {
	router   fiber.Router
	webhooks webhookctrl.Controller
	// person is who is signed in, and account whose webhooks they work on.
	person, account func(c fiber.Ctx) string
}

// Routes adds the webhooks' routes to the server's API, whose routes have
// signed the person in: person and account are the host's PersonID and
// AccountID.
func Routes(webhooks webhookctrl.Controller, person, account func(c fiber.Ctx) string) func(r fiber.Router) {
	return func(r fiber.Router) {
		h := &handler{router: r, webhooks: webhooks, person: person, account: account}
		h.registerWebhookRoutes(r.Group("/workspaces"))
	}
}

// sessionAccount is the id of the account the person works on; 0, which owns
// nothing, when there is none.
func (h *handler) sessionAccount(c fiber.Ctx) int64 {
	return mapper.FromStringToID(h.account(c))
}

// elsewhere is whether the person works in another account than their own.
func (h *handler) elsewhere(c fiber.Ctx) bool { return h.person(c) != h.account(c) }

// own runs next for somebody working in their own account. Anyone else only
// reads: an endpoint or a signing secret they took would go on being theirs
// after they stopped working there.
func (h *handler) own(next fiber.Handler) fiber.Handler {
	return func(c fiber.Ctx) error {
		if h.elsewhere(c) {
			return webhookError(c, entity.ErrOwnAccountOnly)
		}
		return next(c)
	}
}

func newContext(c fiber.Ctx) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Context(), requestTimeout)
}
