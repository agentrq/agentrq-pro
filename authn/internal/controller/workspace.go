// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// ErrSameOrganization is a workspace moved to where it is.
	ErrSameOrganization err = "the workspace is in this organization already"
	// ErrClosedOrganization is one moved to where nothing can work.
	ErrClosedOrganization err = "nothing can run in that organization now: choose a plan for it first"
)

const (
	// ActionWorkspaceMove counts a workspace moved to another organization.
	ActionWorkspaceMove = "organization_workspace_move"
	// AuditWorkspaceMove is its audit line.
	AuditWorkspaceMove = "organization.workspace.move"
)

type (
	// Workspaces moves workspaces from one organization of a person's to
	// another.
	Workspaces interface {
		// Move gives the workspace of the account by works on to the account to,
		// which is by's in another organization. ErrNoAccount is an account that
		// is not theirs, or not any more, and addon.ErrNotFound a workspace that
		// is not; what else the server refuses is an addon.Refusal.
		Move(ctx context.Context, by entity.Acting, workspaceID, to int64) error
	}

	// WorkspacesParams are what NewWorkspaces makes a Workspaces from.
	WorkspacesParams struct {
		Repository repository.Repository
		// MoveWorkspace and Count are the server's, as addon.Host has them;
		// allowed is asked in the transaction that moves the workspace.
		MoveWorkspace func(ctx context.Context, workspaceID, from, to int64, allowed func(repository.Repository) error) error
		Count         func(ctx context.Context, c addon.Count)
		// Closed are the accounts that cannot work for want of a plan.
		Closed func(ctx context.Context) ([]int64, error)
	}

	workspaces struct{ WorkspacesParams }
)

// NewWorkspaces is a Workspaces on p.
func NewWorkspaces(p WorkspacesParams) Workspaces { return &workspaces{p} }

func (w *workspaces) Move(ctx context.Context, by entity.Acting, workspaceID, to int64) error {
	if to == by.AccountID {
		return ErrSameOrganization
	}
	places, err := placesOf(ctx, w.Repository, by.PersonID, by.AccountID, to)
	if err != nil {
		return err
	}
	closed, err := w.Closed(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(closed, to) {
		return ErrClosedOrganization
	}
	err = w.MoveWorkspace(ctx, workspaceID, by.AccountID, to, func(tx repository.Repository) error {
		return holdPlaces(ctx, tx, places, by.PersonID, by.AccountID, to)
	})
	if err != nil {
		return err
	}
	w.Count(ctx, addon.Count{Action: ActionWorkspaceMove, UserID: by.PersonID, WorkspaceID: workspaceID, Actor: "human"})
	line(ctx, AuditWorkspaceMove, places[0]).Str("to_organization_id", monoflake.ID(places[1]).String()).
		Str("workspace_id", monoflake.ID(workspaceID).String()).Msg("a workspace was moved to another organization")
	return nil
}

// holdPlaces holds the organizations ids until tx ends, each of whose accounts
// still has to be the person's: nobody leaves one, and none is deleted, until
// what moves has moved. Each move holds them in the same order.
func holdPlaces(ctx context.Context, tx repository.Repository, ids []int64, personID int64, accounts ...int64) error {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	for _, id := range ids {
		there, err := tx.HoldOrganization(ctx, id)
		if err != nil {
			return err
		}
		if !there {
			return ErrNoAccount
		}
	}
	_, err := placesOf(ctx, tx, personID, accounts...)
	return err
}

// placesOf are the organizations of the accounts, each of which has to be the
// person's.
func placesOf(ctx context.Context, r repository.Repository, personID int64, accounts ...int64) ([]int64, error) {
	out := make([]int64, len(accounts))
	for i, account := range accounts {
		id, err := r.GetMembershipPlace(ctx, personID, account)
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrNoAccount
		}
		if err != nil {
			return nil, err
		}
		out[i] = id
	}
	return out, nil
}
