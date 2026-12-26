// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package authn is the sign-in add-on: people sign in with Google, GitHub or
// any OAuth2 or OpenID Connect provider, in place of the server's own sign-in
// with them, and each has an organization. The server keeps the sessions, and
// signing in with the root access token. A server built with it imports it for its init.
package authn

import (
	"context"
	"errors"
	"os"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/handler"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:       "authn",
	Block:      block,
	Defaults:   []byte(defaults),
	EnabledEnv: turnedOnBy(os.Getenv(restoreEnv)),
	Adopts:     adopts,
	Models:     []any{&model.Account{}, &model.Organization{}, &model.Member{}},
	Hooks:      addon.Hooks{AccountIDReset: repository.MoveAccount, AccountCreated: accountCreated, AccountDeleted: accountDeleted},
	SignsIn:    true,
	Check:      check,
	Build:      build,
	Telemetry:  controller.Telemetry,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "hi@agentrq.com",
	LicenseSubject: "Commercial License for Sign-in Add-on",
}

func init() { addon.Register(AddOn) }

func build(h addon.Host) (addon.Parts, error) {
	built.Store(false)
	if restoring(os.Getenv(restoreEnv)) {
		return addon.Parts{}, giveBack(h)
	}
	cfg, err := load(h.Config)
	if err != nil {
		return addon.Parts{}, err
	}
	ended, err := licensed(h)
	if err != nil {
		return addon.Parts{}, sayWayBack(h, err)
	}
	// Before anything asks for an account, and only once it is sure to run.
	if err := takeAccounts(h, ended); err != nil {
		return addon.Parts{}, err
	}
	people := accounts{account: h.SignIn.Account, users: h.Users}
	orgs := controller.NewOrganizations(controller.OrganizationsParams{
		Repository:      repository.New(repository.Params{DB: h.DB, Accounts: repository.AccountIDs}),
		People:          people,
		NextID:          h.NextID,
		Count:           h.Count,
		AccountIDResets: h.AccountIDResets,
	})
	ctrl := controller.New(controller.Params{
		Accounts:      people,
		Organizations: orgs,
		Google:        cfg.Google.client(),
		GitHub:        cfg.GitHub.client(),
		OAuth2:        cfg.oauth2(),
	})
	built.Store(true)
	return addon.Parts{
		Authn: &addon.Authn{
			Routes:       handler.Routes(handler.Params{Controller: ctrl, SignIn: h.SignIn, Request: h.Request}),
			Authenticate: authenticate(h.SignIn.Authenticate, orgs),
			LoginPage:    loginPage(ctrl),
		},
		Accounts: repository.Accounts{},
		Routes:   handler.OrganizationRoutes(handler.OrganizationParams{Organizations: orgs, UserID: h.UserID, Request: h.Request}),
		// Before the server listens, so nobody is there without one.
		Start: orgs.CatchUp,
	}, nil
}

// accountCreated refuses a sign-up beside the accounts in the add-on's table,
// whether the add-on is on or not.
func accountCreated(tx *gorm.DB, a addon.Account) error { return repository.CheckNew(tx, a.ID) }

// accountDeleted deletes a deleted account's organization and memberships,
// whether the add-on is on or not.
func accountDeleted(tx *gorm.DB, userID int64, _ time.Time) error {
	return repository.DeleteAccount(tx, userID)
}

// authenticate is the server's own check of a session, own, with the
// organization the person works in. Without one the session is refused: as not
// signed in when the account is gone, and for this request alone when the
// organization cannot be read.
func authenticate(own func(ctx context.Context, token string) (addon.Identity, error), orgs controller.Organizations) func(ctx context.Context, token string) (addon.Identity, error) {
	return func(ctx context.Context, token string) (addon.Identity, error) {
		id, err := own(ctx, token)
		if err != nil {
			return addon.Identity{}, err
		}
		id.OrganizationID, err = orgs.IDOf(ctx, id.UserID)
		if errors.Is(err, controller.ErrNoAccount) {
			return addon.Identity{}, addon.ErrNotSignedIn
		}
		if err != nil {
			return addon.Identity{}, err
		}
		return id, nil
	}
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
