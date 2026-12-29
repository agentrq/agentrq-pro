// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package handler serves the webhooks' REST routes.
package handler

import (
	"context"
	"time"

	webhookctrl "github.com/agentrq/agentrq-pro/webhook/internal/controller"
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
	userID   func(c fiber.Ctx) string
}

// Routes adds the webhooks' routes to the server's API, whose routes have
// signed the person in; userID names who.
func Routes(webhooks webhookctrl.Controller, userID func(c fiber.Ctx) string) func(r fiber.Router) {
	return func(r fiber.Router) {
		h := &handler{router: r, webhooks: webhooks, userID: userID}
		h.registerWebhookRoutes(r.Group("/workspaces"))
	}
}

// sessionUser is the signed in person's id; 0, which owns nothing, when
// there is none.
func (h *handler) sessionUser(c fiber.Ctx) int64 {
	return mapper.FromStringToID(h.userID(c))
}

func newContext(c fiber.Ctx) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Context(), requestTimeout)
}
