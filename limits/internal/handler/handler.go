// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package handler serves the limits to the server's admins.
package handler

import (
	"context"
	"errors"

	"github.com/gofiber/fiber/v3"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/limits/internal/controller"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/mapper"
	"github.com/agentrq/agentrq-pro/limits/internal/view"
)

// Params are what Routes serves with.
type Params struct {
	Controller controller.Controller
	// Request is the context a request runs in.
	Request func(c fiber.Ctx) (context.Context, context.CancelFunc)
}

// Routes registers the admins' routes, which the server lets nobody else
// reach. Each answers the system defaults as they are after it.
func Routes(p Params) func(r fiber.Router) {
	return func(r fiber.Router) {
		r.Get("/defaults", p.list)
		r.Put("/defaults", p.saveAll)
		r.Put("/defaults/:kind", p.save)
		r.Delete("/defaults/:kind", p.remove)
	}
}

func (p Params) list(c fiber.Ctx) error {
	return p.answer(c, func(context.Context) error { return nil })
}

func (p Params) save(c fiber.Ctx) error {
	value, ok := mapper.SaveRequestToEntity(c.Body())
	if !ok {
		return refused(c, fiber.StatusBadRequest, "The request is not valid JSON.")
	}
	return p.answer(c, func(ctx context.Context) error {
		return p.Controller.Save(ctx, entity.Change{Kind: c.Params("kind"), Value: value})
	})
}

func (p Params) saveAll(c fiber.Ctx) error {
	changes, ok := mapper.SaveAllRequestToEntity(c.Body())
	if !ok {
		return refused(c, fiber.StatusBadRequest, "The request is not valid JSON.")
	}
	return p.answer(c, func(ctx context.Context) error { return p.Controller.Save(ctx, changes...) })
}

func (p Params) remove(c fiber.Ctx) error {
	return p.answer(c, func(ctx context.Context) error {
		return p.Controller.Save(ctx, entity.Change{Kind: c.Params("kind"), Value: entity.Unlimited})
	})
}

// answer does what is asked, and answers the defaults.
func (p Params) answer(c fiber.Ctx, do func(ctx context.Context) error) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	err := do(ctx)
	var changed controller.ChangedError
	switch {
	case errors.As(err, &changed):
		return c.Status(fiber.StatusConflict).JSON(view.ErrorResponse{Error: view.Error{Message: err.Error(), Code: fiber.StatusConflict}, Conflict: true, Kinds: changed.Kinds})
	case errors.Is(err, controller.ErrNoKind):
		return refused(c, fiber.StatusNotFound, err.Error())
	case errors.Is(err, controller.ErrValue), errors.Is(err, controller.ErrDefault), errors.Is(err, controller.ErrTwice):
		return refused(c, fiber.StatusBadRequest, err.Error())
	case err != nil:
		return failed(c, err)
	}
	limits, err := p.Controller.Limits(ctx)
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.LimitsToView(limits))
}

func failed(c fiber.Ctx, err error) error {
	zlog.Error().Err(err).Msg("[limits] an admin's request failed")
	return refused(c, fiber.StatusInternalServerError, "internal server error")
}

func refused(c fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(view.ErrorResponse{Error: view.Error{Message: message, Code: status}})
}
