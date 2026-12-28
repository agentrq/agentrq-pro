// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
)

// OrganizationParams are what OrganizationRoutes serves with.
type OrganizationParams struct {
	Organizations controller.Organizations
	Deletions     controller.Deletions
	Members       controller.Members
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
	// OrganizationDelete is that of the one that deletes it.
	OrganizationDelete = "organization:delete"

	invitationList   = "organization_invitation:list"
	invitationDelete = "organization_invitation:delete"
	memberDelete     = "organization_member:delete"
)

// RemovalRoutes are the names of the routes by which people go: to leave, to
// be removed, and to see and take back who is invited.
func RemovalRoutes() []string { return []string{memberDelete, invitationList, invitationDelete} }

// OrganizationRoutes registers the routes of a signed-in person's
// organizations. None takes an organization's id: each answers those of the
// session.
func OrganizationRoutes(p OrganizationParams) func(r fiber.Router) {
	return func(r fiber.Router) {
		r.Get("/organization", p.get).Name(OrganizationRead)
		r.Get("/organizations", p.list).Name(OrganizationList)
		r.Delete("/organization", p.delete).Name(OrganizationDelete)
		r.Get("/organization/invitations", p.invitations).Name(invitationList)
		r.Post("/organization/invitations", p.invite).Name("organization_invitation:create")
		r.Delete("/organization/invitations/:id", p.takeBack).Name(invitationDelete)
		r.Put("/organization/members/:userId", p.setRole).Name("organization_member:update")
		r.Delete("/organization/members/:userId", p.remove).Name(memberDelete)
	}
}

func (p OrganizationParams) list(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	person := monoflake.IDFromBase62(p.PersonID(c)).Int64()
	places, err := p.Members.Workplaces(ctx, person)
	if err != nil {
		return failed(c, err, "a person's organizations could not be read")
	}
	out := mapper.WorkplacesToView(places)
	// Everyone's own account is among them until they delete its organization.
	out.OwnDeleted = !slices.ContainsFunc(places, func(w entity.Workplace) bool { return w.AccountID == person })
	return c.JSON(out)
}

func (p OrganizationParams) get(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	org, err := p.Organizations.Of(ctx, monoflake.IDFromBase62(p.AccountID(c)).Int64())
	if err != nil {
		return failed(c, err, "a person's organization could not be read")
	}
	if org.Deletable, err = p.Deletions.Deletable(ctx, p.acting(c)); err != nil {
		return failed(c, err, "whether an organization can be deleted could not be read")
	}
	return c.JSON(mapper.OrganizationToView(org))
}

func (p OrganizationParams) delete(c fiber.Ctx) error {
	var rq view.DeleteRequest
	if json.Unmarshal(c.Body(), &rq) != nil {
		return invalid(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := p.Deletions.Delete(ctx, p.acting(c), rq.Name); err != nil {
		return failed(c, err, "an organization could not be deleted")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// acting is who asks, on whose account.
func (p OrganizationParams) acting(c fiber.Ctx) entity.Acting {
	return entity.Acting{PersonID: monoflake.IDFromBase62(p.PersonID(c)).Int64(), AccountID: monoflake.IDFromBase62(p.AccountID(c)).Int64()}
}

func (p OrganizationParams) invitations(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	open, err := p.Members.Invitations(ctx, p.acting(c))
	if err != nil {
		return failed(c, err, "an organization's invitations could not be read")
	}
	return c.JSON(mapper.InvitationsToView(open))
}

func (p OrganizationParams) invite(c fiber.Ctx) error {
	var rq view.InviteRequest
	if json.Unmarshal(c.Body(), &rq) != nil {
		return invalid(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	inv, err := p.Members.Invite(ctx, p.acting(c), rq.Email, entity.RoleOf(rq.Role))
	if err != nil {
		return failed(c, err, "an address could not be invited")
	}
	return c.Status(fiber.StatusCreated).JSON(view.InvitationResponse{Invitation: mapper.InvitationToView(inv)})
}

func (p OrganizationParams) takeBack(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := p.Members.TakeBack(ctx, p.acting(c), monoflake.IDFromBase62(c.Params("id")).Int64()); err != nil {
		return failed(c, err, "an invitation could not be taken back")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (p OrganizationParams) setRole(c fiber.Ctx) error {
	var rq view.RoleRequest
	if json.Unmarshal(c.Body(), &rq) != nil {
		return invalid(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := p.Members.SetRole(ctx, p.acting(c), monoflake.IDFromBase62(c.Params("userId")).Int64(), entity.RoleOf(rq.Role)); err != nil {
		return failed(c, err, "a member's role could not be changed")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (p OrganizationParams) remove(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := p.Members.Remove(ctx, p.acting(c), monoflake.IDFromBase62(c.Params("userId")).Int64()); err != nil {
		return failed(c, err, "a member could not be removed")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func invalid(c fiber.Ctx) error {
	return refused(c, view.Error{Message: "invalid payload", Code: fiber.StatusUnprocessableEntity})
}

// plansPage is where an organization gets more seats, the tab of the add-on
// that has the plans.
const plansPage = "/settings?tab=addon-stripe-billing"

// answers are the failures that are an answer to the person, whose text is
// the error's own.
var answers = []struct {
	is     error
	status int
	reason string
	url    string
}{
	{controller.ErrNotAdmin, fiber.StatusForbidden, "notAdmin", ""},
	{controller.ErrInvitingOff, fiber.StatusForbidden, "invitingOff", ""},
	{controller.ErrNoSeat, fiber.StatusForbidden, "noSeat", plansPage},
	{controller.ErrTooManyOpen, fiber.StatusTooManyRequests, "tooManyInvitations", ""},
	{controller.ErrLicenseFull, fiber.StatusForbidden, "licenseUserLimit", ""},
	{controller.ErrEmail, fiber.StatusUnprocessableEntity, "email", ""},
	{controller.ErrRole, fiber.StatusUnprocessableEntity, "role", ""},
	{controller.ErrAlreadyIn, fiber.StatusConflict, "alreadyIn", ""},
	{controller.ErrAlreadyInvited, fiber.StatusConflict, "alreadyInvited", ""},
	{controller.ErrFounder, fiber.StatusConflict, "founder", ""},
	{controller.ErrNoMember, fiber.StatusNotFound, "", ""},
	{controller.ErrNoInvitation, fiber.StatusNotFound, "", ""},
	{controller.ErrRoot, fiber.StatusConflict, "root", ""},
	{controller.ErrNotFounder, fiber.StatusForbidden, "notFounder", ""},
	{controller.ErrOnlyOne, fiber.StatusConflict, "onlyOrganization", ""},
	{controller.ErrNotAlone, fiber.StatusConflict, "notAlone", ""},
	{controller.ErrName, fiber.StatusUnprocessableEntity, "name", ""},
}

// failed answers a request that ended with err, which the log has as what
// when it is no answer to the person.
func failed(c fiber.Ctx, err error, what string) error {
	if errors.Is(err, controller.ErrNoAccount) {
		return refused(c, view.Error{Message: "not found", Code: fiber.StatusNotFound})
	}
	for _, a := range answers {
		if errors.Is(err, a.is) {
			return refused(c, view.Error{Message: a.is.Error(), Code: a.status, Reason: a.reason, URL: a.url})
		}
	}
	zlog.Error().Err(err).Msg("[authn] " + what)
	return refused(c, view.Error{Message: "internal server error", Code: fiber.StatusInternalServerError})
}

func refused(c fiber.Ctx, e view.Error) error {
	return c.Status(e.Code).JSON(view.ErrorResponse{Error: e})
}
