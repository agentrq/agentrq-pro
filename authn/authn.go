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
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/handler"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/internal/limit"
	colleagues "github.com/agentrq/agentrq-pro/internal/organization"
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

func build(h addon.Host) (addon.Parts, error) {
	built.Store(false)
	OnNewOrganization(nil)
	OnOrganizationDeleted(nil)
	forgetClosed()
	colleagues.Have(nil)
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
	repo := repository.New(repository.Params{DB: h.DB, Accounts: repository.AccountIDs, Plan: limit.PlanOf, Unsubscribed: limit.Unsubscribed})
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
	members := controller.NewMembers(controller.MembersParams{
		Repository:    repo,
		Organizations: orgs,
		People:        people,
		Inviting:      cfg.InvitePeople,
		Origin:        h.Origin,
		Mail:          h.Mail,
		ClosedChanged: h.ClosedAccountsChanged,
		NextID:        h.NextID,
		Count:         h.Count,
		Seats:         h.Seats,
		UserByEmail:   h.UserByEmail,
	})
	workspaces := controller.NewWorkspaces(controller.WorkspacesParams{
		Repository:    repo,
		MoveWorkspace: moveWorkspace(h.MoveWorkspace),
		Count:         h.Count,
		Closed:        limit.ClosedAccounts,
	})
	moves := controller.NewAccountMoves(controller.AccountMovesParams{
		Repository:    repo,
		Organizations: orgs,
		MoveAccount:   moveAccount(h.MoveAccount),
		AccountMove: func(ctx context.Context, account int64) (entity.MoveStatus, error) {
			s, err := h.AccountMove(ctx, account)
			return mapper.MoveStatusToEntity(s), err
		},
		Count:  h.Count,
		Closed: limit.ClosedAccounts,
		Stays: func(ctx context.Context, from int64) ([]entity.Staying, error) {
			lists, err := accountmove.Stays(ctx, h.DB(ctx), from)
			return mapper.StayingToEntity(lists), err
		},
		Refuses: accountmove.Refuses,
		Merges: func(ctx context.Context, from, to int64) ([]entity.Merge, []entity.Kept, error) {
			m, err := accountmove.MergesOf(ctx, h.AccountMerges, from, to)
			merges, apart := mapper.MergesToEntity(m)
			return merges, apart, err
		},
	})
	ctrl := controller.New(controller.Params{
		Accounts:      people,
		Organizations: orgs,
		Members:       members,
		Google:        cfg.Google.client(),
		GitHub:        cfg.GitHub.client(),
		OAuth2:        cfg.oauth2(),
	})
	inviting.Store(cfg.InvitePeople)
	built.Store(true)
	colleagues.Have(organizations)
	return addon.Parts{
		Authn: &addon.Authn{
			Routes:       handler.Routes(handler.Params{Controller: ctrl, Invitees: members, SignIn: h.SignIn, Request: h.Request}),
			Authenticate: handler.Authenticate(h.SignIn.Authenticate, orgs),
			WorksOn:      orgs.WorksOn,
			// The account's person is its only admin: they start again what
			// is paused there.
			Admin: orgs.WorksOn,
			// Nobody else works there. The server asks for this with WorksOn.
			Shared:    func(context.Context, int64) (bool, error) { return false, nil },
			StartsIn:  orgs.StartsIn,
			NoAccount: handler.NoAccount(orgs),
			LoginPage: handler.LoginPage(ctrl),
		},
		Accounts: repository.Accounts{},
		Routes:   handler.OrganizationRoutes(handler.OrganizationParams{Organizations: orgs, Members: members, Deletions: deletions, Workspaces: workspaces, AccountMoves: moves, PersonID: h.PersonID, AccountID: h.AccountID, Origins: h.Origins, Request: h.Request}),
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
		Stop: deletions.Stop,
	}, nil
}

// emptyAccount is the server's, asking due with the repository on the
// transaction that empties the account.
func emptyAccount(empty func(ctx context.Context, userID int64, stillDue func(tx *gorm.DB) error) error) func(context.Context, int64, func(repository.Repository) error) error {
	return func(ctx context.Context, account int64, due func(repository.Repository) error) error {
		return empty(ctx, account, func(tx *gorm.DB) error { return due(repository.Within(tx)) })
	}
}

// moveWorkspace is the server's, asking allowed with the repository on the
// transaction that moves the workspace.
func moveWorkspace(move func(ctx context.Context, workspaceID, from, to int64, allowed func(tx *gorm.DB) error) error) func(context.Context, int64, int64, int64, func(repository.Repository) error) error {
	return func(ctx context.Context, workspaceID, from, to int64, allowed func(repository.Repository) error) error {
		err := move(ctx, workspaceID, from, to, func(tx *gorm.DB) error { return allowed(repository.Within(tx)) })
		// No wait of that transaction is a long one, and what ends it for
		// another's sake is over when it is asked again.
		if LockedOut(err) || repository.WrittenMeanwhile(err) {
			return controller.ErrBusy
		}
		return err
	}
}

// moveAccount is the server's, asking allowed with the repository on each of
// its transactions. An account has one person, whose browsers come along.
func moveAccount(move func(ctx context.Context, m addon.AccountMove, allowed func(tx *gorm.DB) error) error) func(context.Context, entity.AccountMove, func(repository.Repository) error) error {
	return func(ctx context.Context, m entity.AccountMove, allowed func(repository.Repository) error) error {
		err := move(ctx, addon.AccountMove{
			FromUserID: m.From, ToUserID: m.To, SupervisorName: m.Supervisor, OnePerson: true, SupervisorUsed: accountmove.Uses,
			Merges: mapper.MergesFromEntity(m.Merges), Apart: accountmove.Apart,
		},
			func(tx *gorm.DB) error { return allowed(repository.Within(tx)) })
		if LockedOut(err) || repository.WrittenMeanwhile(err) {
			return controller.ErrBusy
		}
		return err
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

// accountDeleting refuses to delete an account whose organization others are
// in, and has no invitation keep the address, whether the add-on is on or not.
func accountDeleting(tx *gorm.DB, userID int64, email string, _ time.Time) error {
	err := controller.BeforeDelete(repository.ContextOf(tx), repository.Within(tx), userID, email)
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
