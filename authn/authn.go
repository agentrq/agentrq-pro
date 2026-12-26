// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package authn is the sign-in add-on: people sign in with Google, GitHub or
// any OAuth2 or OpenID Connect provider, in place of the server's own sign-in
// with them. The server keeps the sessions, and signing in with the root
// access token. A server built with it imports it for its init.
package authn

import (
	"context"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/handler"
	"github.com/agentrq/agentrq/backend/addon"
)

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:       "authn",
	Block:      block,
	Defaults:   []byte(defaults),
	EnabledEnv: enabledEnv,
	Adopts:     adopts,
	SignsIn:    true,
	Check:      check,
	Build:      build,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "hi@agentrq.com",
	LicenseSubject: "Commercial License for Sign-in Add-on",
}

func init() { addon.Register(AddOn) }

func build(h addon.Host) (addon.Parts, error) {
	cfg, err := load(h.Config)
	if err != nil {
		return addon.Parts{}, err
	}
	if err := licensed(h); err != nil {
		return addon.Parts{}, err
	}
	ctrl := controller.New(controller.Params{
		Accounts: accounts{account: h.SignIn.Account},
		Google:   cfg.Google.client(),
		GitHub:   cfg.GitHub.client(),
		OAuth2:   cfg.oauth2(),
	})
	return addon.Parts{Authn: &addon.Authn{
		Routes:       handler.Routes(handler.Params{Controller: ctrl, SignIn: h.SignIn, Request: h.Request}),
		Authenticate: h.SignIn.Authenticate,
		LoginPage:    loginPage(ctrl),
	}}, nil
}

// loginPage is what the server's login page draws a button for.
func loginPage(ctrl controller.Controller) func(ctx context.Context) addon.LoginPage {
	return func(ctx context.Context) addon.LoginPage {
		o := ctrl.Offer(ctx)
		page := addon.LoginPage{Google: o.Google, GitHub: o.GitHub}
		for _, p := range o.OAuth2 {
			page.Providers = append(page.Providers, addon.LoginProvider{ID: p.ID, Name: p.Name, IconURL: p.IconURL})
		}
		return page
	}
}
