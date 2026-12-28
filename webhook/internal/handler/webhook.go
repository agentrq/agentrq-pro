// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	mapper "github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/gofiber/fiber/v3"
	zlog "github.com/rs/zerolog/log"
)

// registerWebhookRoutes adds a workspace's webhooks, and the events one may
// be sent.
func (h *handler) registerWebhookRoutes(workspaces fiber.Router) {
	h.router.Get("/webhooks/eventTypes", h.listWebhookEventTypes()).Name("webhook_event_type:list")
	workspaces.Get("/:id/webhooks", h.listWebhooks()).Name("webhook:list")
	workspaces.Post("/:id/webhooks", h.own(h.createWebhook())).Name("webhook:create")
	workspaces.Get("/:id/webhooks/:webhookId", h.webhookAction(h.webhookGet)).Name("webhook:read")
	workspaces.Patch("/:id/webhooks/:webhookId", h.own(h.updateWebhook())).Name("webhook:update")
	workspaces.Delete("/:id/webhooks/:webhookId", h.own(h.deleteWebhook())).Name("webhook:delete")
	workspaces.Post("/:id/webhooks/:webhookId/secret/reveal", h.own(h.webhookAction(h.webhookReveal))).Name("webhook_secret:reveal")
	workspaces.Post("/:id/webhooks/:webhookId/secret/rotate", h.own(h.webhookAction(h.webhookRotate))).Name("webhook_secret:rotate")
	workspaces.Post("/:id/webhooks/:webhookId/test", h.own(h.testWebhook())).Name("webhook:test")
	workspaces.Get("/:id/webhooks/:webhookId/deliveries", h.listWebhookDeliveries()).Name("webhook_delivery:list")
}

func webhookError(c fiber.Ctx, err error) error {
	b, status := mapper.FromErrorToHTTPResponse(err)
	if status >= fiber.StatusInternalServerError {
		zlog.Error().Err(err).Msg("webhooks")
	}
	if status == fiber.StatusTooManyRequests {
		c.Set(fiber.HeaderRetryAfter, "60")
	}
	c.Set(_headerContentType, _mimeJSON)
	return c.Status(status).Send(b)
}

func (h *handler) listWebhookEventTypes() fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set(_headerContentType, _mimeJSON)
		return c.Send(mapper.FromWebhookEventTypeEntitiesToHTTPResponse(h.webhooks.EventTypes()))
	}
}

func (h *handler) listWebhooks() fiber.Handler {
	return func(c fiber.Ctx) error {
		wsID := mapper.FromHTTPRequestToWorkspaceID(c)
		if wsID == 0 {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		ws, err := h.webhooks.List(ctx, h.sessionAccount(c), wsID)
		if err != nil {
			return webhookError(c, err)
		}
		c.Set(_headerContentType, _mimeJSON)
		return c.Send(mapper.FromWebhookEntitiesToHTTPResponse(ws, h.elsewhere(c)))
	}
}

func (h *handler) createWebhook() fiber.Handler {
	return func(c fiber.Ctx) error {
		wsID := mapper.FromHTTPRequestToWorkspaceID(c)
		rq := mapper.FromHTTPRequestToWebhookRequestEntity(c)
		if wsID == 0 || rq == nil {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		w, err := h.webhooks.Create(ctx, h.sessionAccount(c), wsID, *rq)
		if err != nil {
			return webhookError(c, err)
		}
		c.Set(_headerContentType, _mimeJSON)
		return c.Status(fiber.StatusCreated).Send(mapper.FromWebhookEntityToHTTPResponse(w, false))
	}
}

// webhookAction answers a request naming a webhook and nothing else with
// the webhook run returns.
func (h *handler) webhookAction(run func(c fiber.Ctx, wsID, id int64) (entity.Webhook, error)) fiber.Handler {
	return func(c fiber.Ctx) error {
		wsID, id := mapper.FromHTTPRequestToWebhookIDs(c)
		if wsID == 0 || id == 0 {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		w, err := run(c, wsID, id)
		if err != nil {
			return webhookError(c, err)
		}
		c.Set(_headerContentType, _mimeJSON)
		return c.Send(mapper.FromWebhookEntityToHTTPResponse(w, h.elsewhere(c)))
	}
}

func (h *handler) webhookGet(c fiber.Ctx, wsID, id int64) (entity.Webhook, error) {
	ctx, cancel := newContext(c)
	defer cancel()
	return h.webhooks.Get(ctx, h.sessionAccount(c), wsID, id)
}

func (h *handler) webhookReveal(c fiber.Ctx, wsID, id int64) (entity.Webhook, error) {
	ctx, cancel := newContext(c)
	defer cancel()
	return h.webhooks.RevealSecret(ctx, h.sessionAccount(c), wsID, id)
}

func (h *handler) webhookRotate(c fiber.Ctx, wsID, id int64) (entity.Webhook, error) {
	ctx, cancel := newContext(c)
	defer cancel()
	return h.webhooks.RotateSecret(ctx, h.sessionAccount(c), wsID, id)
}

func (h *handler) updateWebhook() fiber.Handler {
	return h.webhookAction(func(c fiber.Ctx, wsID, id int64) (entity.Webhook, error) {
		rq := mapper.FromHTTPRequestToWebhookRequestEntity(c)
		if rq == nil {
			return entity.Webhook{}, &entity.WebhookError{Message: "the body is not a webhook"}
		}
		ctx, cancel := newContext(c)
		defer cancel()
		return h.webhooks.Update(ctx, h.sessionAccount(c), wsID, id, *rq)
	})
}

func (h *handler) deleteWebhook() fiber.Handler {
	return func(c fiber.Ctx) error {
		wsID, id := mapper.FromHTTPRequestToWebhookIDs(c)
		if wsID == 0 || id == 0 {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		if err := h.webhooks.Delete(ctx, h.sessionAccount(c), wsID, id); err != nil {
			return webhookError(c, err)
		}
		return c.SendStatus(fiber.StatusNoContent)
	}
}

func (h *handler) testWebhook() fiber.Handler {
	return func(c fiber.Ctx) error {
		wsID, id := mapper.FromHTTPRequestToWebhookIDs(c)
		if wsID == 0 || id == 0 {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		d, err := h.webhooks.Test(ctx, h.sessionAccount(c), wsID, id)
		if err != nil {
			return webhookError(c, err)
		}
		c.Set(_headerContentType, _mimeJSON)
		return c.Status(fiber.StatusAccepted).Send(mapper.FromWebhookDeliveryEntityToHTTPResponse(d))
	}
}

func (h *handler) listWebhookDeliveries() fiber.Handler {
	return func(c fiber.Ctx) error {
		wsID, id := mapper.FromHTTPRequestToWebhookIDs(c)
		before, asked, ok := mapper.FromHTTPRequestToDeliveryPage(c)
		limit, fits := h.webhooks.DeliveryPageLimit(asked)
		if wsID == 0 || id == 0 || !ok || !fits {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := newContext(c)
		defer cancel()
		ds, err := h.webhooks.ListDeliveries(ctx, h.sessionAccount(c), wsID, id, before, limit)
		if err != nil {
			return webhookError(c, err)
		}
		c.Set(_headerContentType, _mimeJSON)
		return c.Send(mapper.FromWebhookDeliveryEntitiesToHTTPResponse(ds))
	}
}
