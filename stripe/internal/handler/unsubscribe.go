// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v3"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

// unsubscribePath is where the link in an admin's email leads. AgentRQ leaves
// this one open while the server's license is locked.
const unsubscribePath = "/unsubscribe"

// offeredPath is whether whoever signs up may get the admins' emails, which the
// page to sign up says.
const offeredPath = "/emails"

// askUnsubscribe only asks, as mail scanners open every link.
func (p Params) askUnsubscribe(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	return unsubscribePage(c, entity.UnsubscribeAsk, p.FollowUp.KnowsLink(ctx, c.Query("token")))
}

// unsubscribe is the page's button, and a mail program's own (RFC 8058).
func (p Params) unsubscribe(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	return unsubscribePage(c, entity.UnsubscribeDone, p.FollowUp.Unsubscribe(ctx, c.Query("token")))
}

// unsubscribePage answers the page for state, or the one for err.
func unsubscribePage(c fiber.Ctx, state entity.UnsubscribeState, err error) error {
	status := http.StatusOK
	switch {
	case errors.Is(err, entity.ErrBadLink):
		status, state = http.StatusNotFound, entity.UnsubscribeBadLink
	case err != nil:
		zlog.Error().Err(err).Msg("[stripe] somebody could not unsubscribe")
		status, state = http.StatusInternalServerError, entity.UnsubscribeFailed
	}
	for name, value := range map[string]string{
		fiber.HeaderContentType: "text/html; charset=utf-8", fiber.HeaderCacheControl: "no-store", fiber.HeaderReferrerPolicy: "no-referrer",
		fiber.HeaderXFrameOptions: "DENY", fiber.HeaderXContentTypeOptions: "nosniff",
		fiber.HeaderContentSecurityPolicy: "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'",
	} {
		c.Set(name, value)
	}
	return c.Status(status).Send(mapper.UnsubscribeStateToPage(state))
}

// offered says it to anybody: it is not about them.
func (p Params) offered(c fiber.Ctx) error {
	return c.JSON(view.Offered{Offered: p.FollowUp.Offered()})
}
