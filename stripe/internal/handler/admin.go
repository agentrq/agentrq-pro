// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gofiber/fiber/v3"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

// Admin registers the admins' routes, which the server lets nobody else reach.
// Each of those for a plan answers the plans as they are after it.
func Admin(p Params) func(fiber.Router) {
	return func(r fiber.Router) {
		r.Get("/plans", p.plans)
		r.Post("/plans", p.createPlan)
		r.Put("/plans/:id", p.savePlan)
		r.Delete("/plans/:id", p.deletePlan)
		r.Post("/undecided", p.decide)
		r.Get("/free", p.freePlan)
		r.Put("/free", p.endFree)
		r.Post("/free/find", p.findFree)
		r.Get("/free/organizations", p.freeOrganizations)
		r.Put("/free/deletion", p.deleteFree)
		r.Put("/free/keep", p.keepFree)
		r.Get("/canceled", p.canceled)
		r.Get("/canceled/:id/contents", p.canceledContents)
		if p.FollowUpOn {
			p.followUp(r)
		}
	}
}

func (p Params) plans(c fiber.Ctx) error {
	return p.answer(c, func(context.Context) error { return nil })
}

func (p Params) createPlan(c fiber.Ctx) error {
	plan, ok := mapper.PlanRequestToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	return p.answer(c, func(ctx context.Context) error { return p.Controller.CreatePlan(ctx, plan) })
}

func (p Params) savePlan(c fiber.Ctx) error {
	plan, ok := mapper.PlanRequestToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	plan.ID = planID(c)
	return p.answer(c, func(ctx context.Context) error { return p.Controller.SavePlan(ctx, plan) })
}

func (p Params) deletePlan(c fiber.Ctx) error {
	revision, ok := mapper.RevisionToEntity(c.Query("revision"))
	if !ok {
		return refused(c, http.StatusBadRequest, "Say which revision of the plan is to be deleted.", "")
	}
	return p.answer(c, func(ctx context.Context) error { return p.Controller.DeletePlan(ctx, planID(c), revision) })
}

// decide gives those that no admin has decided on Free, or no plan.
func (p Params) decide(c fiber.Ctx) error {
	d, missing := mapper.DecideRequestToEntity(c.Body())
	switch missing {
	case "free":
		return refused(c, http.StatusBadRequest, "Say whether they get Free: true or false.", missing)
	case "selling":
		return refused(c, http.StatusBadRequest, "Say whether a plan is on sale: true or false. With one they stop working.", missing)
	}
	decided := 0
	return p.answerAs(c, func(ctx context.Context) (err error) {
		decided, err = p.Controller.Decide(ctx, d)
		return err
	}, func(plans entity.Plans) any { return mapper.DecidedToView(plans, decided) })
}

// planID is the plan in the path; one that is no number is PlanNone, which is
// never there.
func planID(c fiber.Ctx) int16 {
	id, err := strconv.ParseInt(c.Params("id"), 10, 16)
	if err != nil {
		return entity.PlanNone
	}
	return int16(id)
}

// answer does what is asked, and answers the plans.
func (p Params) answer(c fiber.Ctx, do func(ctx context.Context) error) error {
	return p.answerAs(c, do, func(plans entity.Plans) any { return mapper.PlansToView(plans) })
}

// answerAs is answer with the plans as toView has them.
func (p Params) answerAs(c fiber.Ctx, do func(ctx context.Context) error, toView func(entity.Plans) any) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := do(ctx); err != nil {
		return failed(c, err)
	}
	plans, err := p.Controller.Plans(ctx)
	if err != nil {
		return failed(c, err)
	}
	plans.FollowUp = p.FollowUpOn
	return c.JSON(toView(plans))
}

// failed answers why it could not be done: the admin's doing, Stripe's, or an
// error of ours.
func failed(c fiber.Ctx, err error) error {
	var wrong entity.WrongError
	var stays entity.StaysError
	switch {
	case errors.As(err, &wrong):
		return refused(c, http.StatusBadRequest, wrong.Text, wrong.Field)
	case errors.Is(err, entity.ErrNoPlan):
		return refused(c, http.StatusNotFound, err.Error(), "")
	case errors.Is(err, entity.ErrChanged), errors.Is(err, entity.ErrOtherwise), errors.Is(err, entity.ErrStops), errors.Is(err, entity.ErrInUse), errors.As(err, &stays), errors.Is(err, entity.ErrEmptying):
		return refused(c, http.StatusConflict, err.Error(), "")
	case errors.Is(err, entity.ErrRefused), errors.Is(err, entity.ErrNotSaved):
		// Not a 502, whose page a proxy may put in the place of this answer.
		return refused(c, http.StatusFailedDependency, err.Error(), "")
	}
	zlog.Error().Err(err).Msg("[stripe] an admin's request failed")
	return refused(c, http.StatusInternalServerError, "internal server error", "")
}

func notJSON(c fiber.Ctx) error {
	return refused(c, http.StatusBadRequest, "The request is not valid JSON.", "")
}

func refused(c fiber.Ctx, status int, message, field string) error {
	return c.Status(status).JSON(view.ErrorResponse{Error: view.Error{Message: message, Code: status}, Field: field})
}
