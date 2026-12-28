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
	// PersonID is the signed-in person's id, and AccountID that of the
	// account they work on, which the server has asked WorksOn about.
	PersonID  func(c fiber.Ctx) string
	AccountID func(c fiber.Ctx) string
	// Request is the context a request runs in.
	Request func(c fiber.Ctx) (context.Context, context.CancelFunc)
}

const (
	// OrganizationRead is the name of the route that reads the organization
	// the person works in.
	OrganizationRead = "organization:read"
	// OrganizationList is that of the one that lists where they can work.
	OrganizationList = "organization:list"
)

// OrganizationRoutes registers the routes of a signed-in person's
// organizations. None takes an organization's id: each answers those of the
// session.
func OrganizationRoutes(p OrganizationParams) func(r fiber.Router) {
	return func(r fiber.Router) {
		r.Get("/organization", p.get).Name(OrganizationRead)
		r.Get("/organizations", p.list).Name(OrganizationList)
	}
}

func (p OrganizationParams) list(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	places, err := p.Organizations.Workplaces(ctx, monoflake.IDFromBase62(p.PersonID(c)).Int64())
	if err != nil {
		return failed(c, err, "a person's organizations could not be read")
	}
	return c.JSON(mapper.WorkplacesToView(places))
}

func (p OrganizationParams) get(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	org, err := p.Organizations.Of(ctx, monoflake.IDFromBase62(p.AccountID(c)).Int64())
	if err != nil {
		return failed(c, err, "a person's organization could not be read")
	}
	return c.JSON(mapper.OrganizationToView(org))
}

// failed answers a request that ended with err, which the log has as what.
func failed(c fiber.Ctx, err error, what string) error {
	if errors.Is(err, controller.ErrNoAccount) {
		return refused(c, fiber.StatusNotFound, "not found")
	}
	zlog.Error().Err(err).Msg("[authn] " + what)
	return refused(c, fiber.StatusInternalServerError, "internal server error")
}

func refused(c fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(view.ErrorResponse{Error: view.Error{Message: message, Code: status}})
}
