// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package handler serves the routes people sign in on.
package handler

import (
	"context"
	"errors"

	"github.com/gofiber/fiber/v3"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
	"github.com/agentrq/agentrq/backend/addon"
)

// Params are what Routes serves with.
type Params struct {
	Controller controller.Controller
	Invitees   controller.Invitees
	// SignIn is the server's part of a sign-in: its state, session and checks.
	SignIn addon.SignIn
	// Request is the context a request runs in.
	Request func(c fiber.Ctx) (context.Context, context.CancelFunc)
}

type handler struct{ Params }

// Routes registers the routes under the server's public /auth, at the paths
// providers have them registered under: never change one.
func Routes(p Params) func(r fiber.Router) {
	h := &handler{p}
	return func(r fiber.Router) {
		r.Get("/google/login", h.login(entity.MethodGoogle))
		r.Get("/google/callback", h.callback(entity.MethodGoogle))
		r.Get("/github/login", h.login(entity.MethodGitHub))
		r.Get("/github/callback", h.callback(entity.MethodGitHub))
		r.Get("/oauth2/:id/login", h.login(entity.MethodOAuth2))
		r.Get("/oauth2/:id/callback", h.callback(entity.MethodOAuth2))
		r.Post("/invitation", h.readInvitation)
		r.Post("/invitation/yes", h.sayYes)
	}
}

// callbackPath is where a provider sends a sign-in back to, under /auth.
func callbackPath(p entity.Provider) string {
	if p.Method == entity.MethodOAuth2 {
		return "/oauth2/" + p.ID + "/callback"
	}
	return "/" + p.Method + "/callback"
}

// notSetUp answers a sign-in with a provider that is not set up.
func notSetUp(c fiber.Ctx, p entity.Provider) error {
	if p.Method == entity.MethodOAuth2 {
		return c.Status(fiber.StatusNotFound).JSON(view.SignInError{Error: controller.ErrNoProvider.Error()})
	}
	return c.Status(fiber.StatusForbidden).JSON(view.SignInError{Error: p.Method + " login disabled"})
}

// login sends a person to a provider to sign in.
func (h *handler) login(method string) fiber.Handler {
	return func(c fiber.Ctx) error {
		p := mapper.SignInViewToProvider(mapper.RequestToSignInView(c, method))
		if !h.Controller.Has(p) {
			return notSetUp(c, p)
		}
		// A yes is for the sign-in it was said with, and for no later one.
		if c.Query("invitation") != "yes" {
			h.forgetYes(c)
		}
		state, err := h.SignIn.Begin(c, p.Key())
		if err != nil {
			zlog.Error().Err(err).Str("method", p.Method).Str("provider", p.ID).Msg("[authn] a sign-in could not be started")
			return c.Status(fiber.StatusInternalServerError).JSON(view.SignInError{Error: "failed to generate state"})
		}
		to, err := h.Controller.AuthURL(c.Context(), entity.AuthURLRequest{Provider: p, State: state, CallbackURL: h.SignIn.CallbackURL(c, callbackPath(p))})
		if err != nil {
			return notSetUp(c, p)
		}
		return c.Redirect().Status(fiber.StatusFound).To(to)
	}
}

// callback signs in whoever comes back from a provider. Only a sign-in this
// browser started is finished: a link that starts one elsewhere would sign
// its reader in as somebody else.
func (h *handler) callback(method string) fiber.Handler {
	return func(c fiber.Ctx) error {
		rq := mapper.RequestToSignInView(c, method)
		p := mapper.SignInViewToProvider(rq)
		if !h.Controller.Has(p) {
			return notSetUp(c, p)
		}
		started, err := h.SignIn.Finish(c, p.Key())
		if err != nil {
			return h.refuse(c, p, "", "state_expired", err)
		}
		ctx, cancel := h.Request(c)
		defer cancel()

		yes := yesTo(c)
		h.forgetYes(c)
		in, err := h.Controller.SignIn(ctx, mapper.SignInViewToEntity(rq, h.SignIn.CallbackURL(c, callbackPath(p)), started, yes))
		if err != nil {
			return h.refuse(c, p, started.RedirectURL, "user_sync_failed", err)
		}
		err = h.SignIn.Start(c, addon.NewSession{
			User: mapper.AccountToServer(in.Account), Method: p.Method, Provider: p.ID,
		})
		if err != nil {
			return h.refuse(c, p, started.RedirectURL, "token_sign_failed", err)
		}
		return c.Redirect().Status(fiber.StatusFound).To(h.after(c, in, len(yes) > 0, started.RedirectURL))
	}
}

// codeFailed is what the login page is told of a sign-in that failed for a
// reason the person can do nothing about but try again.
const codeFailed = "signInFailed"

// refusals are the failures a person can act on, each with its code in the
// audit line and the one the login page explains.
var refusals = []struct {
	is           error
	reason, code string
}{
	{addon.ErrSignInExpired, "state_expired", "signInExpired"},
	{addon.ErrNoAccountInRegion, "no_account_in_region", "noAccountInRegion"},
	{addon.ErrLicenseUserLimit, "license_user_limit", "licenseUserLimit"},
	{addon.ErrRootAccount, "root_account", codeFailed},
}

// refuse sends a sign-in that failed back to the login page, which says why.
// to is where the person was going, and reason the audit line's for an error
// that has none of its own.
func (h *handler) refuse(c fiber.Ctx, p entity.Provider, to, reason string, err error) error {
	r := addon.SignInRefusal{Method: p.Method, Provider: p.ID, RedirectURL: to}
	for _, known := range refusals {
		if errors.Is(err, known.is) {
			r.Reason, r.Code = known.reason, known.code
			return h.SignIn.Refuse(c, r)
		}
	}
	if errors.Is(err, controller.ErrEmailNotVerified) {
		r.Reason, r.Code = "email_unverified", p.Method+"EmailUnverified"
		return h.SignIn.Refuse(c, r)
	}
	r.Reason, r.Code = reason, codeFailed
	if errors.Is(err, controller.ErrNotIdentified) {
		r.Reason = "exchange_failed"
	}
	zlog.Error().Err(err).Str("method", p.Method).Str("provider", p.ID).Msg("[authn] a sign-in failed")
	return h.SignIn.Refuse(c, r)
}
