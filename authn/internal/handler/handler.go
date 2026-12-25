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
	"github.com/agentrq/agentrq/backend/addon"
)

// Params are what Routes serves with.
type Params struct {
	Controller controller.Controller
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
	google := func(fiber.Ctx) entity.Provider { return entity.Provider{Method: entity.MethodGoogle} }
	github := func(fiber.Ctx) entity.Provider { return entity.Provider{Method: entity.MethodGitHub} }
	oauth2 := func(c fiber.Ctx) entity.Provider {
		return entity.Provider{Method: entity.MethodOAuth2, ID: c.Params("id")}
	}
	return func(r fiber.Router) {
		r.Get("/google/login", h.login(google))
		r.Get("/google/callback", h.callback(google))
		r.Get("/github/login", h.login(github))
		r.Get("/github/callback", h.callback(github))
		r.Get("/oauth2/:id/login", h.login(oauth2))
		r.Get("/oauth2/:id/callback", h.callback(oauth2))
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
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": controller.ErrNoProvider.Error()})
	}
	return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"error": p.Method + " login disabled"})
}

// login sends a person to a provider to sign in.
func (h *handler) login(of func(fiber.Ctx) entity.Provider) fiber.Handler {
	return func(c fiber.Ctx) error {
		p := of(c)
		if !h.Controller.Has(p) {
			return notSetUp(c, p)
		}
		state, err := h.SignIn.Begin(c, p.Key())
		if err != nil {
			zlog.Error().Err(err).Str("method", p.Method).Str("provider", p.ID).Msg("[authn] a sign-in could not be started")
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "failed to generate state"})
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
func (h *handler) callback(of func(fiber.Ctx) entity.Provider) fiber.Handler {
	return func(c fiber.Ctx) error {
		p := of(c)
		if !h.Controller.Has(p) {
			return notSetUp(c, p)
		}
		started, err := h.SignIn.Finish(c, p.Key())
		if err != nil {
			return h.refuse(c, p, "", "state_expired", err)
		}
		ctx, cancel := h.Request(c)
		defer cancel()

		a, err := h.Controller.SignIn(ctx, entity.SignInRequest{
			Provider: p, Code: c.Query("code"),
			CallbackURL: h.SignIn.CallbackURL(c, callbackPath(p)), SignUpRegion: started.SignUpRegion,
		})
		if err != nil {
			return h.refuse(c, p, started.RedirectURL, "user_sync_failed", err)
		}
		err = h.SignIn.Start(c, addon.NewSession{
			User:   addon.User{ID: a.ID, Email: a.Email, Name: a.Name, Picture: a.Picture},
			Method: p.Method, Provider: p.ID,
		})
		if err != nil {
			return h.refuse(c, p, started.RedirectURL, "token_sign_failed", err)
		}
		return c.Redirect().Status(fiber.StatusFound).To(started.RedirectURL)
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
