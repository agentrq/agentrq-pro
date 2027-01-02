// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"slices"
	"strings"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// ErrSameAccount is everything moved to where it is.
	ErrSameAccount err = "you work in this organization already: choose another one"
	// ErrRootMove is root's account, which the server itself belongs to.
	ErrRootMove err = "root's account cannot be moved"
)

const (
	// ActionAccountMove counts the move of everything of an account that began.
	ActionAccountMove = "organization_account_move"
	// AuditAccountMove is its audit line.
	AuditAccountMove = "organization.account.move"
)

// maxWorkspaceName is the longest name the server gives a workspace.
const maxWorkspaceName = 128

type (
	// AccountMoves moves everything of a person's in one organization to
	// another of theirs.
	AccountMoves interface {
		// Preview is what a move to the account to would leave behind, and why it
		// cannot be.
		Preview(ctx context.Context, by entity.Acting, to int64) (entity.MovePreview, error)
		// Start begins the move to the account to, once name is the name of its
		// organization. ErrNoAccount is an account that is not by's. merges are
		// those of the preview: nothing moves if they are others now. The server
		// goes on with it after Start has answered.
		Start(ctx context.Context, by entity.Acting, to int64, name string, merges []entity.Merge) error
		// Status is how far the latest move from the account by works on is.
		Status(ctx context.Context, by entity.Acting) (entity.MoveStatus, error)
	}

	// AccountMovesParams are what NewAccountMoves makes an AccountMoves from.
	AccountMovesParams struct {
		Repository    repository.Repository
		Organizations Organizations
		// MoveAccount, AccountMove and Count are the server's, as addon.Host has
		// them; allowed is asked in each transaction that changes something.
		MoveAccount func(ctx context.Context, m entity.AccountMove, allowed func(repository.Repository) error) error
		AccountMove func(ctx context.Context, account int64) (entity.MoveStatus, error)
		Count       func(ctx context.Context, c addon.Count)
		// Closed are the accounts that cannot work for want of a plan.
		Closed func(ctx context.Context) ([]int64, error)
		// Merges are the workspaces that would be merged, and those that stay
		// beside one of their name.
		Merges func(ctx context.Context, from, to int64) ([]entity.Merge, []entity.Kept, error)
		// Stays and Refuses are what the other add-ons say of a move.
		Stays   func(ctx context.Context, from int64) ([]entity.Staying, error)
		Refuses func(ctx context.Context, from, to int64) ([]string, error)
	}

	accountMoves struct{ AccountMovesParams }
)

// NewAccountMoves is an AccountMoves on p.
func NewAccountMoves(p AccountMovesParams) AccountMoves { return &accountMoves{p} }

func (a *accountMoves) Preview(ctx context.Context, by entity.Acting, to int64) (entity.MovePreview, error) {
	place, err := a.target(ctx, by, to)
	if err != nil {
		return entity.MovePreview{}, err
	}
	out := entity.MovePreview{Name: place.Name}
	if out.Refusals, err = a.refusals(ctx, by, to); err != nil {
		return entity.MovePreview{}, err
	}
	if out.Staying, err = a.Stays(ctx, by.AccountID); err != nil {
		return entity.MovePreview{}, err
	}
	if len(out.Refusals) > 0 {
		return out, nil
	}
	if out.LosesGitLab, err = a.Repository.HaveGitLab(ctx, by.AccountID, to); err != nil {
		return entity.MovePreview{}, err
	}
	if out.Merges, out.Apart, err = a.Merges(ctx, by.AccountID, to); err != nil {
		return entity.MovePreview{}, err
	}
	for i := range out.Apart {
		if out.Apart[i].Name == supervisorName {
			out.Apart[i].OtherName = supervisorOf(place.Name)
		}
	}
	return out, nil
}

// target is the account to, as the person knows it.
func (a *accountMoves) target(ctx context.Context, by entity.Acting, to int64) (entity.Workplace, error) {
	if to == by.AccountID {
		return entity.Workplace{}, ErrSameAccount
	}
	places, err := a.Organizations.Workplaces(ctx, by.PersonID)
	if err != nil {
		return entity.Workplace{}, err
	}
	at := func(account int64) int {
		return slices.IndexFunc(places, func(w entity.Workplace) bool { return w.AccountID == account })
	}
	i := at(to)
	if i < 0 || at(by.AccountID) < 0 {
		return entity.Workplace{}, ErrNoAccount
	}
	return places[i], nil
}

// refusals is why nothing can be moved, in sentences.
func (a *accountMoves) refusals(ctx context.Context, by entity.Acting, to int64) ([]string, error) {
	if by.AccountID == addon.RootAccountID {
		return []string{ErrRootMove.Error()}, nil
	}
	closed, err := a.Closed(ctx)
	if err != nil {
		return nil, err
	}
	if slices.Contains(closed, to) {
		return []string{ErrClosedOrganization.Error()}, nil
	}
	return a.Refuses(ctx, by.AccountID, to)
}

func (a *accountMoves) Start(ctx context.Context, by entity.Acting, to int64, name string, merges []entity.Merge) error {
	place, err := a.target(ctx, by, to)
	if err != nil {
		return err
	}
	if strings.TrimSpace(name) != strings.TrimSpace(place.Name) {
		return ErrNameNotTyped
	}
	why, err := a.refusals(ctx, by, to)
	if err != nil {
		return err
	}
	if len(why) > 0 {
		return &addon.Refusal{Status: 409, Message: strings.Join(why, " ")}
	}
	places, err := placesOf(ctx, a.Repository, by.PersonID, by.AccountID, to)
	if err != nil {
		return err
	}
	// Asked again as the move ends, when the request is long over.
	later := context.WithoutCancel(ctx)
	if err := a.MoveAccount(ctx, entity.AccountMove{From: by.AccountID, To: to, Supervisor: supervisorOf(place.Name), Merges: merges}, func(tx repository.Repository) error {
		return holdPlaces(later, tx, places, by.PersonID, by.AccountID, to)
	}); err != nil {
		return err
	}
	a.Count(ctx, addon.Count{Action: ActionAccountMove, UserID: by.PersonID, Actor: "human"})
	line(ctx, AuditAccountMove, places[0]).Str("to_organization_id", monoflake.ID(places[1]).String()).
		Str("user_id", monoflake.ID(by.PersonID).String()).Int("merges", len(merges)).Msg("the move of everything of an account to another organization began")
	return nil
}

// supervisorName is the name by which AgentRQ knows an account's supervisor
// workspace.
const supervisorName = "supervisor"

// supervisorOf is what the supervisor that was in the organization called name
// is called beside the one that comes.
func supervisorOf(name string) string {
	const before, after = "Supervisor (", ")"
	r := []rune(strings.TrimSpace(name))
	return before + string(r[:min(len(r), maxWorkspaceName-len(before)-len(after))]) + after
}

func (a *accountMoves) Status(ctx context.Context, by entity.Acting) (entity.MoveStatus, error) {
	return a.AccountMove(ctx, by.AccountID)
}
