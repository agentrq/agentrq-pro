// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamapi

import (
	"context"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"

	"github.com/agentrq/agentrq-pro/internal/byperson"
	"github.com/agentrq/agentrq-pro/teams/team"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teamgit"
	"github.com/agentrq/agentrq-pro/teams/teamskill"
	"github.com/agentrq/agentrq-pro/teams/teamview"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

// Params is what the team routes run on: the team controllers, and the
// functions of addon.Host of the same names.
type Params struct {
	Teams  team.Controller
	View   teamview.Controller
	Skills teamskill.Controller
	Git    teamgit.Controller

	// PersonID is who is signed in, and AccountID the account whose teams
	// they work with: addon.Host's.
	PersonID     func(c fiber.Ctx) string
	AccountID    func(c fiber.Ctx) string
	Request      func(c fiber.Ctx) (context.Context, context.CancelFunc)
	Audit        func(c fiber.Ctx, a audit.Action) *zerolog.Event
	AuditRefused func(c fiber.Ctx, a audit.Action, reason string) *zerolog.Event
	SendFile     func(c fiber.Ctx, f addon.File) error
}

const (
	_headerContentType = fiber.HeaderContentType
	_mimeJSON          = fiber.MIMEApplicationJSON
	_mimeEventStream   = "text/event-stream"
)

// _invalidPayload is the body of a request refused before any controller
// reads it.
var _invalidPayload = []byte(`{"error":{"message":"invalid request payload","code":400}}`)

// handler serves the team routes over p.
type handler struct{ p Params }

// Routes adds the team routes to the signed-in /api/v1 router: teams, their
// members, invitations and activity, the sharing of workspaces and Pano
// docs, team mode, team workspaces' skills and git sync.
func Routes(p Params) func(r fiber.Router) {
	h := &handler{p: p}
	return func(r fiber.Router) {
		h.registerTeamSkillRoutes(r)
		h.registerTeamGitSyncRoutes(r)
		h.registerTeamRoutes(r)
		h.registerTeamViewRoutes(r)
	}
}

// account is the id of the account the caller works on.
func (h *handler) account(c fiber.Ctx) int64 {
	return monoflake.IDFromBase62(h.p.AccountID(c)).Int64()
}

// person is the signed-in caller's own id: invitations are theirs, by their
// address.
func (h *handler) person(c fiber.Ctx) int64 {
	return monoflake.IDFromBase62(h.p.PersonID(c)).Int64()
}

// elsewhere is whether the caller works in another account than their own.
func (h *handler) elsewhere(c fiber.Ctx) bool { return h.person(c) != h.account(c) }

// request is the context a route works in, which names the caller where they
// are not the account, for the team's log.
func (h *handler) request(c fiber.Ctx) (context.Context, context.CancelFunc) {
	ctx, cancel := h.p.Request(c)
	return byperson.With(ctx, h.person(c), h.account(c)), cancel
}

// ownAccount refuses somebody working in another account than their own what
// would go on after they stopped working there.
func (h *handler) ownAccount(c fiber.Ctx, message string) error {
	if !h.elsewhere(c) {
		return nil
	}
	return &teamentity.TeamError{Kind: teamentity.TeamForbidden, Reason: teamentity.OwnAccountOnlyReason, Message: message}
}
