// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"github.com/gofiber/fiber/v3"

	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

// PreferenceRoutes are the names of the routes by which a person chooses whether
// they get the admins' emails. They stay open to an account without a plan: those
// are who gets them.
var PreferenceRoutes = []string{"team_email:read", "team_email:update"}

// offeredPath is whether whoever signs up may get such emails, which the page to
// sign up says.
const offeredPath = "/emails"

// preference registers them.
func (p Params) preference(r fiber.Router) {
	r.Get("/team-emails", p.readPreference).Name("team_email:read")
	r.Put("/team-emails", p.savePreference).Name("team_email:update")
}

func (p Params) readPreference(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	got, err := p.FollowUp.Preference(ctx, mapper.IDToEntity(p.PersonID(c)))
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.PreferenceToView(got))
}

func (p Params) savePreference(c fiber.Ctx) error {
	on, ok := mapper.PreferenceToEntity(c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	got, err := p.FollowUp.SavePreference(ctx, mapper.IDToEntity(p.PersonID(c)), on)
	if err != nil {
		return failed(c, err)
	}
	return c.JSON(mapper.PreferenceToView(got))
}

func (p Params) offered(c fiber.Ctx) error {
	return c.JSON(view.Offered{Offered: p.FollowUp.Offered()})
}
