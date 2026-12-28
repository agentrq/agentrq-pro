// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// ErrNotFounder is a deletion by somebody whose organization it is not.
	ErrNotFounder err = "only the person whose organization it is can delete it, from that organization"
	// ErrOnlyOne is the one organization somebody is in.
	ErrOnlyOne err = "this is your only organization: delete your account instead"
	// ErrNotAlone is an organization with others in it.
	ErrNotAlone err = "other people are in your organization: remove them first, then delete it"
	// ErrName is a deletion that does not name what it deletes.
	ErrName err = "type the name of the organization as it is shown"
	// ErrEmpty is a deleted organization whose account could not be emptied.
	ErrEmpty err = "empty the account of a deleted organization"
	// errNotDue is one that was emptied meanwhile.
	errNotDue err = "the account is not to be emptied"
)

const (
	// ActionOrganizationDelete counts a deleted organization.
	ActionOrganizationDelete = "organization_delete"
	// AuditOrganizationDelete is its audit line.
	AuditOrganizationDelete = "organization.delete"
)

type (
	// Deletions deletes organizations. Whoever's one it is deletes it, when
	// nobody else is in it and they are in another: it is closed at once, and
	// its account is emptied after, on any server and after any restart.
	Deletions interface {
		// Delete deletes the organization by works on, which name is typed to
		// confirm. The refusals are the errors above.
		Delete(ctx context.Context, by entity.Acting, name string) error
		// Deletable is whether by may delete the organization they work on.
		Deletable(ctx context.Context, by entity.Acting) (bool, error)
		// ClosedAccounts are those of the deleted organizations, and those
		// that AlsoClosed's list names.
		ClosedAccounts(ctx context.Context) ([]int64, error)
		AlsoClosed(list func(ctx context.Context) ([]int64, error))
		// Empty empties the account of every deleted organization that was not
		// emptied yet.
		Empty(ctx context.Context) error
		// Start empties them from now on, until ctx ends, and Stop waits for
		// that to end.
		Start(ctx context.Context) error
		Stop(ctx context.Context) error
	}

	// DeletionsParams are what NewDeletions makes a Deletions from.
	DeletionsParams struct {
		Repository    repository.Repository
		Organizations Organizations
		Count         func(ctx context.Context, c addon.Count)
		// EmptyAccount and ClosedChanged are the server's, as addon.Host has
		// them; due is asked in the transaction that empties the account.
		EmptyAccount  func(ctx context.Context, account int64, due func(repository.Repository) error) error
		ClosedChanged func(ctx context.Context) error
		// Every is how often those still to be emptied are looked for, and
		// Grace how long Stop waits.
		Every, Grace time.Duration
	}

	deletions struct {
		DeletionsParams
		wake chan struct{}
		done chan struct{}
		also atomic.Pointer[func(ctx context.Context) ([]int64, error)]
	}
)

// NewDeletions is a Deletions on p.
func NewDeletions(p DeletionsParams) Deletions {
	return &deletions{DeletionsParams: p, wake: make(chan struct{}, 1)}
}

// Emptied notes, in the transaction r is on, that the account was emptied at
// at, when it is a deleted organization's.
func Emptied(ctx context.Context, r repository.Repository, account int64, at time.Time) error {
	return r.SaveEmptied(ctx, account, at)
}

func (d *deletions) Delete(ctx context.Context, by entity.Acting, name string) error {
	if by.PersonID != by.AccountID {
		return ErrNotFounder
	}
	id, err := d.Organizations.IDOf(ctx, by.PersonID)
	if err != nil {
		return err
	}
	// One transaction, holding the organization: who joins it holds it too, and
	// is either counted here or finds no invitation.
	err = d.Repository.Transaction(ctx, func(tx repository.Repository) error {
		there, err := tx.HoldOrganization(ctx, id)
		if err != nil {
			return err
		}
		if !there {
			return ErrNoAccount
		}
		org, err := tx.GetOrganization(ctx, id)
		if err != nil {
			return err
		}
		if strings.TrimSpace(name) != org.Name {
			return ErrName
		}
		elsewhere, err := tx.CountElsewhere(ctx, by.PersonID, id)
		if err != nil {
			return err
		}
		if elsewhere == 0 {
			return ErrOnlyOne
		}
		if err := tx.DeleteInvitationsOf(ctx, id); err != nil {
			return err
		}
		// With the invitations gone, those in it.
		people, err := tx.CountPeople(ctx, id)
		if err != nil {
			return err
		}
		if people > 1 {
			return ErrNotAlone
		}
		if _, err := tx.SaveDeleted(ctx, id, time.Now().UTC()); err != nil {
			return err
		}
		return tx.TellDeleted(ctx, id)
	})
	if err != nil {
		return err
	}
	d.Count(ctx, addon.Count{Action: ActionOrganizationDelete, UserID: by.PersonID, Actor: "human"})
	line(ctx, AuditOrganizationDelete, id).Str("user_id", monoflake.ID(by.PersonID).String()).Msg("an organization was deleted")
	// Deleted already, so it is closed and emptied whether or not the person
	// waits for the answer.
	if err := d.ClosedChanged(context.WithoutCancel(ctx)); err != nil {
		zlog.Warn().Err(err).Msg("[authn] a deleted organization's account is closed only when the list is next read")
	}
	select {
	case d.wake <- struct{}{}:
	default: // it is about to look anyway
	}
	return nil
}

func (d *deletions) Deletable(ctx context.Context, by entity.Acting) (bool, error) {
	if by.PersonID != by.AccountID {
		return false, nil
	}
	id, err := d.Organizations.IDOf(ctx, by.PersonID)
	if err != nil {
		return false, err
	}
	members, err := d.Repository.ListMembers(ctx, id)
	if err != nil || len(members) > 1 {
		return false, err
	}
	elsewhere, err := d.Repository.CountElsewhere(ctx, by.PersonID, id)
	return elsewhere > 0, err
}

func (d *deletions) AlsoClosed(list func(ctx context.Context) ([]int64, error)) { d.also.Store(&list) }

func (d *deletions) ClosedAccounts(ctx context.Context) ([]int64, error) {
	ids, err := d.Repository.ListDeletedAccounts(ctx)
	if err != nil {
		return nil, err
	}
	also := d.also.Load()
	if also == nil {
		return ids, nil
	}
	more, err := (*also)(ctx)
	return slices.Concat(ids, more), err
}

func (d *deletions) Empty(ctx context.Context) error {
	rows, err := d.Repository.ListToEmpty(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrEmpty, err)
	}
	var failed []error
	for _, row := range rows {
		// Asked in the transaction that empties it, where one server alone
		// finds it still to be done.
		err := d.EmptyAccount(ctx, row.AccountID, func(tx repository.Repository) error {
			due, err := tx.HoldToEmpty(ctx, row.OrganizationID)
			if err == nil && !due {
				err = errNotDue
			}
			return err
		})
		// One whose account was deleted meanwhile is gone with it.
		if err != nil && !errors.Is(err, errNotDue) && !errors.Is(err, addon.ErrNotFound) {
			failed = append(failed, fmt.Errorf("%w: organization %d: %w", ErrEmpty, row.OrganizationID, err))
		}
	}
	return errors.Join(failed...)
}

func (d *deletions) Start(ctx context.Context) error {
	d.done = make(chan struct{})
	go func() {
		defer close(d.done)
		t := time.NewTicker(d.Every)
		defer t.Stop()
		for {
			d.pass(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-d.wake:
			}
		}
	}()
	return nil
}

// pass empties what is still to be emptied; what fails is tried again.
func (d *deletions) pass(ctx context.Context) {
	defer recovered.Log("authn: emptying the accounts of deleted organizations")
	if err := d.Empty(ctx); err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[authn] a deleted organization's account could not be emptied yet; it is tried again")
	}
}

func (d *deletions) Stop(ctx context.Context) error {
	if d.done == nil {
		return nil // never started
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d.Grace)
	defer cancel()
	select {
	case <-d.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
