// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
)

// OrganizationParams are what OrganizationRoutes serves with.
type OrganizationParams struct {
	Organizations controller.Organizations
	// UserID is the signed-in person's id.
	UserID func(c fiber.Ctx) string
	// Request is the context a request runs in.
	Request func(c fiber.Ctx) (context.Context, context.CancelFunc)
}

// OrganizationRead is the name of the route that reads it.
const OrganizationRead = "organization:read"

// OrganizationRoutes registers the routes of a signed-in person's
// organization. None takes an organization's id: each answers the person's
// own.
func OrganizationRoutes(p OrganizationParams) func(r fiber.Router) {
	return func(r fiber.Router) { r.Get("/organization", p.get).Name(OrganizationRead) }
}

func (p OrganizationParams) get(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	org, err := p.Organizations.Of(ctx, monoflake.IDFromBase62(p.UserID(c)).Int64())
	if errors.Is(err, controller.ErrNoAccount) {
		return refused(c, fiber.StatusNotFound, "not found")
	}
	if err != nil {
		zlog.Error().Err(err).Msg("[authn] a person's organization could not be read")
		return refused(c, fiber.StatusInternalServerError, "internal server error")
	}
	return c.JSON(mapper.OrganizationToView(org))
}

func refused(c fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(view.ErrorResponse{Error: view.Error{Message: message, Code: status}})
}
