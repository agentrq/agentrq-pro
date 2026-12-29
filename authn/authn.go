// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package authn is the sign-in add-on: people sign in with Google, GitHub or
// any OAuth2 or OpenID Connect provider, and each has an organization. The
// server signs in root alone; it keeps the sessions, and signing in with the
// root access token. A server built with it imports it for its init.
package authn

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/handler"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq/backend/addon"
)

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:       "authn",
	Block:      block,
	Defaults:   defaults(),
	EnabledEnv: turnedOnBy(os.Getenv(restoreEnv)),
	Adopts:     adopts,
	Models:     []any{&model.Account{}, &model.Organization{}, &model.Member{}, &model.Frozen{}, &model.Invitation{}, &model.InvitationEmails{}, &model.Guest{}},
	Sealed:     &addon.Sealed{}, // no table holds anything sealed
	Hooks:      addon.Hooks{AccountIDReset: accountIDReset, AccountCreated: accountCreated, AccountDeleting: accountDeleting, AccountDeleted: accountDeleted, AccountEmptied: accountEmptied},
	SignsIn:    true,
	Check:      check,
	Build:      build,
	Telemetry:  controller.Telemetry,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "license@agentrq.com",
	LicenseSubject: "Commercial License for Sign-in Add-on",
}

func init() { addon.Register(AddOn) }

// every is how often the accounts of deleted organizations are looked for,
// settle how long after its deletion each goes on being emptied, and heard how
// long every server takes to hear that it is closed. Tests shorten them.
var every, settle, heard = time.Minute, 10 * time.Minute, time.Minute

// leavers tells an organization's admins that somebody left, nil while the
// add-on is off.
var leavers atomic.Pointer[controller.Leavers]

func build(h addon.Host) (addon.Parts, error) {
	built.Store(false)
	OnNewOrganization(nil)
	repository.OnMembership(nil, nil)
	OnOrganizationDeleted(nil)
	forgetClosed()
	leavers.Store(nil)
	if restoring(os.Getenv(restoreEnv)) {
		return addon.Parts{}, giveBack(h)
	}
	cfg, err := load(h.Config)
	if err != nil {
		return addon.Parts{}, err
	}
	licenseType, ended, err := licensed(h)
	if err != nil {
		return addon.Parts{}, accountsMove(h).WayBack(err)
	}
	// Before anything asks for an account, and only once it is sure to run.
	if err := accountsMove(h).Take(ended); err != nil {
		return addon.Parts{}, err
	}
	people := controller.ServerAccounts{Find: h.SignIn.Account, Users: h.Users}
	repo := repository.New(repository.Params{DB: h.DB, Accounts: repository.AccountIDs, Plan: limit.PlanOf})
	orgs := controller.NewOrganizations(controller.OrganizationsParams{
		Repository:      repo,
		People:          people,
		NextID:          h.NextID,
		Count:           h.Count,
		AccountIDResets: h.AccountIDResets,
		LicenseType:     licenseType,
		HasPlans:        limit.HasPlans,
		Inviting:        cfg.InvitePeople,
		Closed:          limit.ClosedAccounts,
	})
	deletions := controller.NewDeletions(controller.DeletionsParams{
		Repository:    repo,
		Organizations: orgs,
		Count:         h.Count,
		EmptyAccount:  emptyAccount(h.EmptyAccount),
		ClosedChanged: h.ClosedAccountsChanged,
		Every:         every, Grace: 5 * time.Second, Heard: heard,
	})
	told := controller.NewLeavers(&controller.Leavers{Repository: repo, People: people, Mail: h.Mail, Origin: h.Origin, Grace: 5 * time.Second})
	members := controller.NewMembers(controller.MembersParams{
		Repository:    repo,
		Organizations: orgs,
		People:        people,
		Inviting:      cfg.InvitePeople,
		Origin:        h.Origin,
		Mail:          h.Mail,
		Leavers:       told,
		NextID:        h.NextID,
		Count:         h.Count,
		Seats:         h.Seats,
		UserByEmail:   h.UserByEmail,
		ToPause:       h.CountWorkToPause,
		Paused:        h.CountPausedWork,
	})
	ctrl := controller.New(controller.Params{
		Accounts:      people,
		Organizations: orgs,
		Members:       members,
		Google:        cfg.Google.client(),
		GitHub:        cfg.GitHub.client(),
		OAuth2:        cfg.oauth2(),
	})
	repository.OnMembership(h.MemberRemovedIn, h.MemberAdded)
	leavers.Store(told)
	inviting.Store(cfg.InvitePeople)
	built.Store(true)
	return addon.Parts{
		Authn: &addon.Authn{
			Routes:       handler.Routes(handler.Params{Controller: ctrl, Invitees: members, SignIn: h.SignIn, Request: h.Request}),
			Authenticate: handler.Authenticate(h.SignIn.Authenticate, orgs),
			WorksOn:      orgs.WorksOn,
			Admin:        orgs.Admin,
			Shared:       orgs.Shared,
			StartsIn:     orgs.StartsIn,
			NoAccount:    handler.NoAccount(orgs),
			LoginPage:    handler.LoginPage(ctrl),
		},
		Accounts: repository.Accounts{},
		Routes:   handler.OrganizationRoutes(handler.OrganizationParams{Organizations: orgs, Members: members, Deletions: deletions, PersonID: h.PersonID, AccountID: h.AccountID, Origins: h.Origins, Request: h.Request}),
		// An invited address keeps its seat of the server's license.
		ReservedSeats: members.ReservedEmails,
		// The server takes one add-on's closed accounts, so those another
		// closes go through here: see AlsoClose.
		ClosedAccounts: closeDeleted(deletions),
		// Before the server listens, so nobody is there without one.
		Start: func(ctx context.Context) error {
			if err := orgs.CatchUp(ctx); err != nil {
				return err
			}
			return deletions.Start(ctx)
		},
		Stop: func(ctx context.Context) error { return errors.Join(deletions.Stop(ctx), told.Stop(ctx)) },
	}, nil
}

// emptyAccount is the server's, asking due with the repository on the
// transaction that empties the account.
func emptyAccount(empty func(ctx context.Context, userID int64, stillDue func(tx *gorm.DB) error) error) func(context.Context, int64, func(repository.Repository) error) error {
	return func(ctx context.Context, account int64, due func(repository.Repository) error) error {
		return empty(ctx, account, func(tx *gorm.DB) error { return due(repository.Within(tx)) })
	}
}

// accountEmptied notes that a deleted organization's account was emptied,
// whether the add-on is on or not.
func accountEmptied(tx *gorm.DB, userID int64, at time.Time) error {
	return controller.Emptied(repository.ContextOf(tx), repository.Within(tx), userID, at, settle)
}

// accountIDReset, accountCreated and accountDeleted are what the server calls
// in a transaction of its own: each takes the repository on that transaction.
func accountIDReset(tx *gorm.DB, oldID, newID int64) error {
	return controller.MoveAccount(repository.ContextOf(tx), repository.Within(tx), oldID, newID)
}

// accountCreated refuses a sign-up beside the accounts in the add-on's table,
// whether the add-on is on or not.
func accountCreated(tx *gorm.DB, a addon.Account) error {
	return controller.CheckNew(repository.ContextOf(tx), repository.Within(tx), a.ID)
}

// accountDeleting refuses to delete an account others work on, and has no
// invitation keep the address, whether the add-on is on or not.
func accountDeleting(tx *gorm.DB, userID int64, email string, _ time.Time) error {
	err := controller.BeforeDelete(repository.ContextOf(tx), repository.Within(tx), userID, email, func(accountID int64) {
		// After the commit: an account that stays has not left.
		if l := leavers.Load(); l != nil {
			addon.AfterCommit(tx, func(ctx context.Context) { l.Tell(ctx, accountID, userID, email) })
		}
	})
	if errors.Is(err, controller.ErrOthersIn) {
		return &addon.Refusal{Status: http.StatusConflict, Message: err.Error()}
	}
	return tryAgain(err)
}

// tryAgain is err, and for a wait that took too long what the person can do.
// From accountDeleting on no wait of that transaction is a long one: somebody
// who joins may wait for it.
func tryAgain(err error) error {
	if LockedOut(err) {
		return &addon.Refusal{Status: http.StatusConflict, Message: controller.ErrBusy.Error()}
	}
	return err
}

// accountDeleted deletes a deleted account's organization and memberships,
// whether the add-on is on or not.
func accountDeleted(tx *gorm.DB, userID int64, _ time.Time) error {
	return tryAgain(controller.DeleteAccount(repository.ContextOf(tx), repository.Within(tx), userID))
}
