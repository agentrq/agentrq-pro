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
	// Preview is how much a value would delete.
	Preview func(ctx context.Context, plan int16, kind string, v entity.Value) (entity.Preview, error)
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
		r.Get("/defaults/:kind/preview", p.preview)
		r.Get("/plans/:plan", p.plan)
		r.Put("/plans/:plan", p.savePlan)
		r.Get("/plans/:plan/impact", p.impact)
		r.Get("/plans/:plan/:kind/preview", p.preview)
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

// preview answers what the value in the query would delete, and changes
// nothing.
func (p Params) preview(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	// Without a plan in the path it is the system default's.
	plan, ok := mapper.PlanToEntity(c.Params("plan"))
	if !ok && c.Params("plan") != "" {
		return failed(c, controller.ErrNoPlan)
	}
	out, err := p.Preview(ctx, plan, c.Params("kind"), mapper.ValueToEntity(c.Query("value")))
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.PreviewToView(out))
}

// plan answers with one plan's own limits.
func (p Params) plan(c fiber.Ctx) error {
	return p.answerPlan(c, func(context.Context, int16) error { return nil })
}

func (p Params) savePlan(c fiber.Ctx) error {
	changes, ok := mapper.SaveAllRequestToEntity(c.Body())
	if !ok {
		return refused(c, fiber.StatusBadRequest, "The request is not valid JSON.")
	}
	return p.answerPlan(c, func(ctx context.Context, plan int16) error { return p.Controller.SavePlan(ctx, plan, changes...) })
}

func (p Params) answerPlan(c fiber.Ctx, do func(ctx context.Context, plan int16) error) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	plan, ok := mapper.PlanToEntity(c.Params("plan"))
	if !ok {
		return failed(c, controller.ErrNoPlan)
	}
	if err := do(ctx, plan); err != nil {
		return failed(c, err)
	}
	limits, err := p.Controller.PlanLimits(ctx, plan)
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.PlanLimitsToView(limits))
}

// impact answers what the numbers in the query, by their kinds, would mean.
func (p Params) impact(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	plan, ok := mapper.PlanToEntity(c.Params("plan"))
	if !ok {
		return failed(c, controller.ErrNoPlan)
	}
	out, err := p.Controller.Impact(ctx, plan, mapper.ValuesToEntity(c.Queries()))
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.ImpactToView(out))
}

// answer does what is asked, and answers the defaults.
func (p Params) answer(c fiber.Ctx, do func(ctx context.Context) error) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := do(ctx); err != nil {
		return failed(c, err)
	}
	limits, err := p.Controller.Limits(ctx)
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.LimitsToView(limits))
}

// failed answers why it could not be done: the admin's doing, or an error.
func failed(c fiber.Ctx, err error) error {
	var changed controller.ChangedError
	switch {
	case errors.As(err, &changed):
		return c.Status(fiber.StatusConflict).JSON(view.ErrorResponse{Error: view.Error{Message: err.Error(), Code: fiber.StatusConflict}, Conflict: true, Kinds: changed.Kinds})
	case errors.Is(err, controller.ErrNoKind), errors.Is(err, controller.ErrNoPlan):
		return refused(c, fiber.StatusNotFound, err.Error())
	case errors.Is(err, controller.ErrValue), errors.Is(err, controller.ErrLeast), errors.Is(err, controller.ErrDefault), errors.Is(err, controller.ErrTwice), errors.Is(err, controller.ErrPlansAgents):
		return refused(c, fiber.StatusBadRequest, err.Error())
	}
	zlog.Error().Err(err).Msg("[limits] an admin's request failed")
	return refused(c, fiber.StatusInternalServerError, "internal server error")
}

func refused(c fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(view.ErrorResponse{Error: view.Error{Message: message, Code: status}})
}
