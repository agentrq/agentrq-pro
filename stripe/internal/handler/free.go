// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
)

// freePlan answers who has the Free plan, and when it ends.
func (p Params) freePlan(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	plan, err := p.Controller.FreePlan(ctx)
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.FreePlanToView(plan))
}

// endFree has the Free plan end, or go on after all, and answers as freePlan
// does.
func (p Params) endFree(c fiber.Ctx) error {
	end, ok := mapper.EndFreeRequestToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	n, err := p.Controller.EndFree(ctx, end)
	if err != nil {
		return failed(c, err)
	}
	plan, err := p.Controller.FreePlan(ctx)
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.EndedFreeToView(plan, n))
}

// findFree answers the organizations on the Free plan of a person. The address
// is in the body, as a path is logged.
func (p Params) findFree(c fiber.Ctx) error {
	email, ok := mapper.FindRequestToEntity(c.Body())
	if !ok {
		return refused(c, http.StatusBadRequest, "Type an email address.", "email")
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	found, err := p.Controller.FindFree(ctx, email)
	if errors.Is(err, entity.ErrNobody) {
		return refused(c, http.StatusNotFound, "Nobody here has this email address.", "email")
	}
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.FreeOrganizationsToView(found))
}

// canceled answers whose subscription ended, and when their data is deleted.
func (p Params) canceled(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	plan, err := p.Controller.Canceled(ctx)
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.CanceledToView(plan))
}

// canceledContents answers how much of one of them would be deleted now.
func (p Params) canceledContents(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	contents, err := p.Controller.CanceledContents(ctx, mapper.OrganizationIDToEntity(c.Params("id")))
	if errors.Is(err, entity.ErrNotFound) {
		return refused(c, http.StatusNotFound, "Its subscription is not over any more, or nothing of it is ever deleted.", "")
	}
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.ContentsToView(contents))
}
