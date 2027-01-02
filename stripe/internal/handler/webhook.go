// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package handler answers the requests to the Stripe add-on.
package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v3"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/controller"
	"github.com/agentrq/agentrq-pro/stripe/internal/controller/followup"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// webhookPath is where Stripe sends its webhooks, under the add-on's own
	// public address.
	webhookPath = "/webhook"
	// largest is the longest body of a webhook that is read, far above any
	// of Stripe's.
	largest = 1 << 20
)

// Params are what Public makes the routes from.
type Params struct {
	Controller controller.Controller
	// Request is the context a request runs in, as addon.Host has it.
	Request func(c fiber.Ctx) (context.Context, context.CancelFunc)
	// Identity is who is signed in, as addon.Host has it.
	Identity func(c fiber.Ctx) addon.Identity
	// AccountID is that of the account they work on, as addon.Host has it.
	AccountID func(c fiber.Ctx) string
	// PersonID is the admin's id on an admin route, as addon.Host has it.
	PersonID func(c fiber.Ctx) string
	// FollowUp has the admins follow up on those without a subscription, and On
	// is whether they do.
	FollowUp   followup.Controller
	FollowUpOn bool
}

// Public registers the routes that nobody signs in for. A webhook proves by
// its signature that it is Stripe's, and who unsubscribes by the link they have,
// which works also once the admins do not follow up any more.
func Public(p Params) func(fiber.Router) {
	return func(r fiber.Router) {
		r.Post(webhookPath, p.webhook)
		r.Get(unsubscribePath, p.askUnsubscribe)
		r.Post(unsubscribePath, p.unsubscribe)
		r.Get(offeredPath, p.offered)
	}
}

func (p Params) webhook(c fiber.Ctx) error {
	// As it was sent, which is what Stripe signed: never unpacked.
	body := c.BodyRaw()
	if len(body) > largest {
		return c.SendStatus(http.StatusRequestEntityTooLarge)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	err := p.Controller.Webhook(ctx, mapper.WebhookToEntity(body, c.Get("Stripe-Signature")))
	switch {
	case err == nil:
		return c.SendStatus(http.StatusNoContent)
	case errors.Is(err, entity.ErrForged):
		return c.SendStatus(http.StatusBadRequest)
	}
	// Stripe sends it again for as long as it is answered so.
	zlog.Warn().Err(err).Msg("[stripe] a webhook could not be worked on; Stripe sends it again")
	return c.SendStatus(http.StatusServiceUnavailable)
}
