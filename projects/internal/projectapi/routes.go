// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projectapi is the REST API of a team's projects and issues.
package projectapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/byperson"
	"github.com/agentrq/agentrq-pro/projects/internal/issue"
	"github.com/agentrq/agentrq-pro/projects/internal/project"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq/backend/addon"
)

type handler struct {
	router   fiber.Router
	projects project.Controller
	issues   issue.Controller
	person   func(c fiber.Ctx) string
	account  func(c fiber.Ctx) string
	request  func(c fiber.Ctx) (context.Context, context.CancelFunc)
}

// Routes registers the projects and issues routes on the signed-in router;
// person is who is signed in, in a request, account the account they work on,
// and request the server's Host.Request.
func Routes(projects project.Controller, issues issue.Controller, person, account func(c fiber.Ctx) string, request func(c fiber.Ctx) (context.Context, context.CancelFunc)) func(r fiber.Router) {
	return func(r fiber.Router) {
		h := &handler{router: r, projects: projects, issues: issues, person: person, account: account, request: request}
		h.registerTeamRoutes()
		h.registerProjectRoutes()
		h.registerIssueRoutes()
	}
}

const (
	_headerContentType = fiber.HeaderContentType
	_mimeJSON          = fiber.MIMEApplicationJSON
	// requestTimeout bounds a request's work, as AgentRQ's own routes.
	requestTimeout = 30 * time.Second
)

var (
	_invalidPayload = []byte(`{"error":{"message":"invalid request payload","code":400}}`)
	errBadRequest   = fiber.ErrBadRequest
	teamPathTeam    = []string{"teamId"}
)

// newContext is the server's context of a request, by which a task it makes
// says who made it, naming the person when they work in another account than
// their own.
func (h *handler) newContext(c fiber.Ctx) (context.Context, context.CancelFunc) {
	ctx, done := h.request(c)
	ctx, cancel := context.WithTimeout(byperson.With(ctx, monoflake.IDFromBase62(h.person(c)).Int64(), h.sessionUser(c)), requestTimeout)
	return ctx, func() { cancel(); done() }
}

// sessionUser is the account the request works on.
func (h *handler) sessionUser(c fiber.Ctx) int64 {
	return monoflake.IDFromBase62(h.account(c)).Int64()
}

// teamError answers a refused request: an issue's blocker that would close
// a loop names the loop, and anything else is answered as AgentRQ answers
// any team request's refusal.
func teamError(c fiber.Ctx, err error) error {
	var b []byte
	var status int
	if ce := (*projectentity.IssueCycleError)(nil); errors.As(err, &ce) {
		b, status = projectmapper.FromIssueCycleErrorToHTTPResponse(ce), fiber.StatusUnprocessableEntity
	} else {
		b, status = teamErrorBody(err)
	}
	c.Set(_headerContentType, _mimeJSON)
	return c.Status(status).Send(b)
}

// teamErrorStatus is the answer to each way a team request is refused.
var teamErrorStatus = map[projectentity.TeamErrorKind]int{
	projectentity.TeamInvalid:   http.StatusUnprocessableEntity,
	projectentity.TeamConflict:  http.StatusConflict,
	projectentity.TeamThrottled: http.StatusTooManyRequests,
}

type errorBody struct {
	Message string `json:"message"`
	Code    int    `json:"code"`
}

// teamErrorBody is the body and status a refusal is answered with: a
// change made from a stale version names the version now, and AgentRQ's
// refusal is answered as AgentRQ answers it.
func teamErrorBody(err error) ([]byte, int) {
	var out struct {
		Error    errorBody `json:"error"`
		Conflict bool      `json:"conflict,omitempty"`
		Version  int64     `json:"version,omitempty"`
	}
	var ve *projectentity.TeamVersionError
	var te *projectentity.TeamError
	var refused *addon.Refusal
	switch {
	case errors.As(err, &ve):
		out.Error = errorBody{Message: ve.Error(), Code: http.StatusConflict}
		out.Conflict, out.Version = true, ve.Version
	case errors.Is(err, projectentity.ErrNotFound):
		out.Error = errorBody{Message: "not found", Code: http.StatusNotFound}
	case errors.As(err, &te):
		out.Error = errorBody{Message: te.Message, Code: teamErrorStatus[te.Kind]}
	case errors.As(err, &refused):
		// AgentRQ refused it, a task's limit say: as its own REST answers.
		out.Error = errorBody{Message: refused.Message, Code: refused.Status}
	default:
		zlog.Error().Err(err).Msg("projects")
		out.Error = errorBody{Message: "internal server error", Code: http.StatusInternalServerError}
	}
	b, _ := json.Marshal(out)
	return b, out.Error.Code
}

// pathIDs reads the named base62 ids from the path; false when one is not an
// id.
func pathIDs(c fiber.Ctx, names ...string) ([]int64, bool) {
	ids := make([]int64, len(names))
	for i, name := range names {
		if ids[i] = monoflake.IDFromBase62(c.Params(name)).Int64(); ids[i] == 0 {
			return nil, false
		}
	}
	return ids, true
}

// teamRoute answers a request on the ids in its path, with fn's body or
// error. A path id that is not one answers 400.
func teamRoute(names []string, fn func(c fiber.Ctx, ids []int64) ([]byte, error)) fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, names...)
		if !ok {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		b, err := fn(c, ids)
		if err == errBadRequest {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		if err != nil {
			return teamError(c, err)
		}
		if b == nil {
			return c.SendStatus(fiber.StatusNoContent)
		}
		c.Set(_headerContentType, _mimeJSON)
		return c.Send(b)
	}
}
