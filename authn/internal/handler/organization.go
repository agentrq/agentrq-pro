// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
	"github.com/agentrq/agentrq/backend/addon"
)

// OrganizationParams are what OrganizationRoutes serves with.
type OrganizationParams struct {
	Organizations controller.Organizations
	Deletions     controller.Deletions
	Members       controller.Members
	Workspaces    controller.Workspaces
	AccountMoves  controller.AccountMoves
	// PersonID is the signed-in person's id, and AccountID that of the
	// account they work on, which the server has asked WorksOn about.
	PersonID  func(c fiber.Ctx) string
	AccountID func(c fiber.Ctx) string
	// Origins are the web app's, as addon.Host has them.
	Origins []string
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
	// OrganizationCreate is that of the one that makes a person's own.
	OrganizationCreate = "organization:create"

	invitationList   = "organization_invitation:list"
	invitationDelete = "organization_invitation:delete"
	memberDelete     = "organization_member:delete"
	membershipDelete = "organization_membership:delete"

	// Those of moving everything to another organization.
	moveRead    = "organization_move:read"
	movePreview = "organization_move:preview"
	moveCreate  = "organization_move:create"

	// Those of the invitations to the person.
	invitedList    = "invited:list"
	invitedOpen    = "invited:open"
	invitedAccept  = "invited:accept"
	invitedDecline = "invited:decline"
	invitedLater   = "invited:later"
)

// AnswerRoutes are the names of the routes by which a person answers their
// invitations, whichever account they work on.
func AnswerRoutes() []string {
	return []string{invitedList, invitedOpen, invitedAccept, invitedDecline, invitedLater}
}

// RemovalRoutes are the names of the routes by which people go: to leave, to
// be removed, to see and take back who is invited, and to take all they have to
// another organization.
func RemovalRoutes() []string {
	return []string{memberDelete, membershipDelete, invitationList, invitationDelete, moveRead, movePreview, moveCreate}
}

// noOrganizationPage is the web app's page for somebody in no organization.
const noOrganizationPage = "/no-organization"

// NoAccount is what somebody without an organization of their own still
// reaches: the answers to their invitations, and making one.
func NoAccount(orgs controller.Organizations) *addon.NoAccount {
	return &addon.NoAccount{
		Is:    orgs.HasNone,
		Pages: []string{noOrganizationPage, controller.InvitationPage},
		Open:  append(AnswerRoutes(), OrganizationCreate, OrganizationList),
	}
}

// OrganizationRoutes registers the routes of a signed-in person's
// organizations. None takes an organization's id: each answers those of the
// session. Moving a workspace, or everything, takes the person's account in
// another, which it checks.
func OrganizationRoutes(p OrganizationParams) func(r fiber.Router) {
	return func(r fiber.Router) {
		r.Get("/organization", p.get).Name(OrganizationRead)
		r.Post("/organization", p.ownPage, p.create).Name(OrganizationCreate)
		r.Put("/organization", p.rename).Name("organization:update")
		r.Get("/organizations", p.list).Name(OrganizationList)
		r.Delete("/organization", p.delete).Name(OrganizationDelete)
		r.Get("/organization/invitations", p.invitations).Name(invitationList)
		r.Post("/organization/invitations", p.invite).Name("organization_invitation:create")
		r.Delete("/organization/invitations/:id", p.takeBack).Name(invitationDelete)
		r.Post("/organization/invitations/:id/send", p.sendAgain).Name("organization_invitation:send")
		r.Put("/organization/members/:userId", p.setRole).Name("organization_member:update")
		r.Delete("/organization/members/:userId", p.remove).Name(memberDelete)
		// Leaving has a route of its own: it is every member's, and removing
		// somebody is an admin's.
		r.Delete("/organization/membership", p.leave).Name(membershipDelete)

		r.Post("/organization/workspaces/:id/move", p.ownPage, p.moveWorkspace).Name("organization_workspace:move")
		r.Get("/organization/move", p.moveStatus).Name(moveRead)
		r.Get("/organization/move/:accountId", p.movePreview).Name(movePreview)
		r.Post("/organization/move", p.ownPage, p.moveAccount).Name(moveCreate)

		r.Get("/organization-invitations", p.invitedTo).Name(invitedList)
		r.Post("/organization-invitations/open", p.openInvitation).Name(invitedOpen)
		r.Post("/organization-invitations/later", p.ownPage, p.later).Name(invitedLater)
		r.Post("/organization-invitations/:id/accept", p.ownPage, p.accept).Name(invitedAccept)
		r.Post("/organization-invitations/:id/decline", p.ownPage, p.decline).Name(invitedDecline)
	}
}

func (p OrganizationParams) list(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	places, err := p.Organizations.Workplaces(ctx, p.person(c))
	if err != nil {
		return failed(c, err, "a person's organizations could not be read")
	}
	res := mapper.WorkplacesToView(places)
	can, without, err := p.Organizations.CanCreate(ctx, p.person(c))
	if err != nil {
		return failed(c, err, "whether a person can make an organization could not be read")
	}
	res.CanCreate, res.Unsubscribed = can, mapper.UnsubscribedToView(without, plansPage)
	return c.JSON(res)
}

// create makes the person an organization, whichever account they work on.
func (p OrganizationParams) create(c fiber.Ctx) error {
	var rq view.CreateRequest
	if len(c.Body()) > 0 && json.Unmarshal(c.Body(), &rq) != nil {
		return invalid(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	// What is left of one they deleted goes first.
	if err := p.Deletions.Forget(ctx, p.person(c)); err != nil {
		return failed(c, err, "a deleted organization could not be let go of")
	}
	accountID, org, err := p.Organizations.Create(ctx, p.person(c), rq.Name)
	if err != nil {
		return failed(c, err, "a person's organization could not be made")
	}
	res := mapper.OrganizationToView(org)
	res.AccountID = monoflake.ID(accountID).String()
	return c.JSON(res)
}

func (p OrganizationParams) get(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	org, err := p.Members.Organization(ctx, p.acting(c))
	if err != nil {
		return failed(c, err, "a person's organization could not be read")
	}
	if org.Deletable, err = p.Deletions.Deletable(ctx, p.acting(c)); err != nil {
		return failed(c, err, "whether an organization can be deleted could not be read")
	}
	res := mapper.OrganizationToView(org)
	if org.Seats > 0 || org.SeatsUnknown || org.Ordered > 0 {
		res.Organization.PlansURL = plansPage
	}
	return c.JSON(res)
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

func (p OrganizationParams) rename(c fiber.Ctx) error {
	var rq view.RenameRequest
	if json.Unmarshal(c.Body(), &rq) != nil {
		return invalid(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := p.Members.Rename(ctx, p.acting(c), rq.Name); err != nil {
		return failed(c, err, "an organization could not be renamed")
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
	sent, err := p.Members.Invite(ctx, p.acting(c), rq.Email, entity.RoleOf(rq.Role))
	if err != nil {
		return failed(c, err, "an address could not be invited")
	}
	return c.Status(fiber.StatusCreated).JSON(mapper.SentToView(sent))
}

func (p OrganizationParams) sendAgain(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	sent, err := p.Members.SendAgain(ctx, p.acting(c), monoflake.IDFromBase62(c.Params("id")).Int64())
	if err != nil {
		return failed(c, err, "an invitation could not be sent again")
	}
	return c.JSON(mapper.SentToView(sent))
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

func (p OrganizationParams) leave(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	by := p.acting(c)
	if err := p.Members.Remove(ctx, by, by.PersonID); err != nil {
		return failed(c, err, "a member could not leave")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (p OrganizationParams) moveWorkspace(c fiber.Ctx) error {
	var rq view.MoveWorkspaceRequest
	if json.Unmarshal(c.Body(), &rq) != nil {
		return invalid(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	id, to := monoflake.IDFromBase62(c.Params("id")).Int64(), monoflake.IDFromBase62(rq.AccountID).Int64()
	if err := p.Workspaces.Move(ctx, p.acting(c), id, to); err != nil {
		return failed(c, err, "a workspace could not be moved to another organization")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (p OrganizationParams) movePreview(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	preview, err := p.AccountMoves.Preview(ctx, p.acting(c), monoflake.IDFromBase62(c.Params("accountId")).Int64())
	if err != nil {
		return failed(c, err, "what a move to another organization would leave could not be read")
	}
	return c.JSON(mapper.MovePreviewToView(preview))
}

// moveAccount answers that the move began: the server goes on with it.
func (p OrganizationParams) moveAccount(c fiber.Ctx) error {
	var rq view.MoveAccountRequest
	if json.Unmarshal(c.Body(), &rq) != nil {
		return invalid(c)
	}
	ctx, cancel := p.Request(c)
	defer cancel()
	to := monoflake.IDFromBase62(rq.AccountID).Int64()
	if err := p.AccountMoves.Start(ctx, p.acting(c), to, rq.Name, mapper.MergesFromView(rq.Merges)); err != nil {
		return failed(c, err, "an account could not be moved to another organization")
	}
	return c.Status(fiber.StatusAccepted).JSON(mapper.MoveStatusToView(entity.MoveStatus{State: addon.AccountMoveStopping, To: to}))
}

func (p OrganizationParams) moveStatus(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	status, err := p.AccountMoves.Status(ctx, p.acting(c))
	if err != nil {
		return failed(c, err, "how far a move to another organization is could not be read")
	}
	return c.JSON(mapper.MoveStatusToView(status))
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
	{controller.ErrNoOrganization, fiber.StatusNotFound, "noOrganization", ""},
	{controller.ErrInvitingOff, fiber.StatusForbidden, "invitingOff", ""},
	{controller.ErrNoSeat, fiber.StatusForbidden, "noSeat", plansPage},
	{controller.ErrNotNow, fiber.StatusConflict, "notNow", ""},
	{controller.ErrBusy, fiber.StatusConflict, "busy", ""},
	{controller.ErrTooManyOpen, fiber.StatusTooManyRequests, "tooManyInvitations", ""},
	{controller.ErrTooManySends, fiber.StatusTooManyRequests, "tooManyInvitations", ""},
	{controller.ErrSentRecently, fiber.StatusTooManyRequests, "sentRecently", ""},
	{controller.ErrGone, fiber.StatusGone, "invitationGone", ""},
	{controller.ErrEmail, fiber.StatusUnprocessableEntity, "email", ""},
	{controller.ErrRole, fiber.StatusUnprocessableEntity, "role", ""},
	{controller.ErrName, fiber.StatusUnprocessableEntity, "name", ""},
	{controller.ErrUnnamed, fiber.StatusConflict, "unnamed", ""},
	{controller.ErrAlreadyIn, fiber.StatusConflict, "alreadyIn", ""},
	{controller.ErrAlreadyInvited, fiber.StatusConflict, "alreadyInvited", ""},
	{controller.ErrFounder, fiber.StatusConflict, "founder", ""},
	{controller.ErrNoMember, fiber.StatusNotFound, "", ""},
	{controller.ErrNoInvitation, fiber.StatusNotFound, "", ""},
	{controller.ErrRoot, fiber.StatusConflict, "root", ""},
	{controller.ErrRootOne, fiber.StatusConflict, "root", ""},
	{controller.ErrTooManyOwn, fiber.StatusConflict, "tooManyOrganizations", ""},
	{controller.ErrNotFounder, fiber.StatusForbidden, "notFounder", ""},
	{controller.ErrOnlyOne, fiber.StatusConflict, "onlyOrganization", ""},
	{controller.ErrNotAlone, fiber.StatusConflict, "notAlone", ""},
	{controller.ErrNameNotTyped, fiber.StatusUnprocessableEntity, "nameNotTyped", ""},
	{controller.ErrDeleting, fiber.StatusConflict, "stillDeleting", ""},
	{controller.ErrSameOrganization, fiber.StatusConflict, "sameOrganization", ""},
	{controller.ErrSameAccount, fiber.StatusConflict, "sameOrganization", ""},
	{controller.ErrClosedOrganization, fiber.StatusConflict, "closedOrganization", ""},
}

// failed answers a request that ended with err, which the log has as what
// when it is no answer to the person.
func failed(c fiber.Ctx, err error, what string) error {
	if errors.Is(err, controller.ErrNoAccount) || errors.Is(err, addon.ErrNotFound) {
		return refused(c, view.Error{Message: "not found", Code: fiber.StatusNotFound})
	}
	var without controller.Unsubscribed
	if errors.As(err, &without) {
		return refused(c, view.Error{Message: without.Error(), Code: fiber.StatusConflict, Reason: "unsubscribed", URL: plansPage})
	}
	var refusal *addon.Refusal
	if errors.As(err, &refusal) {
		return refused(c, view.Error{Message: refusal.Message, Code: refusal.Status})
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
