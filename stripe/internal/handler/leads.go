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
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

// followUp registers the routes of the list of those without a subscription.
func (p Params) followUp(r fiber.Router) {
	r.Get("/follow-up", p.leads)
	r.Put("/follow-up/:id", p.saveLead)
	r.Get("/follow-up/:id/letter", p.letter)
	r.Post("/follow-up/:id/letter/preview", p.previewLetter)
	r.Post("/follow-up/:id/letter", p.sendLetter)
}

func (p Params) leads(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	list, err := p.FollowUp.List(ctx, mapper.LeadQueryToEntity(c.Query("reason"), c.Query("page")))
	if err != nil {
		return failedLead(c, err)
	}
	return c.JSON(mapper.LeadsToView(list))
}

func (p Params) saveLead(c fiber.Ctx) error {
	change, ok := mapper.LeadChangeToEntity(c.Params("id"), p.PersonID(c), c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	lead, err := p.FollowUp.Save(ctx, change)
	return answerLead(c, lead, err)
}

func (p Params) letter(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	l, err := p.FollowUp.Letter(ctx, mapper.IDToEntity(c.Params("id")))
	if err != nil {
		return failedLead(c, err)
	}
	return c.JSON(mapper.LetterToView(l))
}

func (p Params) previewLetter(c fiber.Ctx) error {
	l, ok := mapper.LetterToEntity(c.Params("id"), p.PersonID(c), c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	html, err := p.FollowUp.Preview(ctx, l)
	if err != nil {
		return failedLead(c, err)
	}
	return c.JSON(view.LetterPreview{HTML: html})
}

func (p Params) sendLetter(c fiber.Ctx) error {
	l, ok := mapper.LetterToEntity(c.Params("id"), p.PersonID(c), c.Body())
	if !ok {
		return notJSON(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	lead, err := p.FollowUp.Send(ctx, l)
	return answerLead(c, lead, err)
}

func answerLead(c fiber.Ctx, lead entity.Lead, err error) error {
	if err != nil {
		return failedLead(c, err)
	}
	return c.JSON(mapper.LeadToView(lead))
}

// failedLead is failed, for what can go wrong with the list.
func failedLead(c fiber.Ctx, err error) error {
	var off entity.ErrWriteOff
	switch {
	case errors.Is(err, entity.ErrNoLead):
		return refused(c, http.StatusNotFound, err.Error(), "")
	case errors.Is(err, entity.ErrLeadChanged), errors.Is(err, entity.ErrContacted), errors.Is(err, entity.ErrUnsubscribed), errors.Is(err, entity.ErrMaybeSent), errors.As(err, &off):
		return refused(c, http.StatusConflict, err.Error(), "")
	case errors.Is(err, entity.ErrNotSent):
		return refused(c, http.StatusFailedDependency, err.Error(), "")
	}
	return failed(c, err)
}
