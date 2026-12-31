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
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// ErrRoot is root's organization: the server never closes root's account or
	// empties it.
	ErrRoot err = "root's account cannot be emptied, so its organization stays"
	// ErrNotFounder is a deletion by somebody whose organization it is not.
	ErrNotFounder err = "only the person whose organization it is can delete it, from that organization"
	// ErrOnlyOne is the one organization somebody is in.
	ErrOnlyOne err = "this is your only organization: delete your account instead"
	// ErrNotAlone is an organization with others in it.
	ErrNotAlone err = "other people are in your organization: remove them first, then delete it"
	// ErrNameNotTyped is a deletion that does not name what it deletes.
	ErrNameNotTyped err = "type the name of the organization as it is shown"
	// ErrDeleting is a new organization asked for before every server has
	// heard that the account of the deleted one is closed.
	ErrDeleting err = "your organization is still being deleted: try again in a minute"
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
	// AuditOrganizationForget is that of a deleted one let go of, so that its
	// founder makes another.
	AuditOrganizationForget = "organization.forget"
)

type (
	// Deletions deletes organizations. Whoever's one it is deletes it, when
	// nobody else is in it and they are in another: it is closed at once, and
	// its account is emptied after, on any server and after any restart.
	Deletions interface {
		// Delete deletes the organization by works on, which name is typed to
		// confirm. The refusals are the errors above.
		Delete(ctx context.Context, by entity.Acting, name string) error
		// Forget lets go of the organization personID deleted, if any, before
		// they make another: its account is emptied now, and they are then
		// somebody who made none.
		Forget(ctx context.Context, personID int64) error
		// Deletable is whether by may delete the organization they work on.
		Deletable(ctx context.Context, by entity.Acting) (bool, error)
		// ClosedAccounts are those of the deleted organizations, the frozen ones,
		// and those that AlsoClosed's list names.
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
		// Every is how often those still to be emptied are looked for, Grace
		// how long Stop waits, and Heard how long it takes every server to hear
		// that an account is closed.
		Every, Grace, Heard time.Duration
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
// at, when it is a deleted organization's and was deleted settle before. Until
// then it is emptied again: a server that has not heard of the closing yet, or
// a request under way, may still write to it.
func Emptied(ctx context.Context, r repository.Repository, account int64, at time.Time, settle time.Duration) error {
	return r.SaveEmptied(ctx, account, at, at.Add(-settle))
}

// founding is by's membership of the organization, when it is the founder's
// and the account they work on; ErrNotFounder when not.
func founding(ctx context.Context, r repository.Repository, organizationID int64, by entity.Acting) (model.Member, error) {
	member, err := r.GetMember(ctx, organizationID, by.PersonID)
	if errors.Is(err, repository.ErrNotFound) || err == nil && (member.ID != by.AccountID || !founder(member)) {
		return model.Member{}, ErrNotFounder
	}
	return member, err
}

func (d *deletions) Delete(ctx context.Context, by entity.Acting, name string) error {
	if by.PersonID == addon.RootAccountID {
		return ErrRoot
	}
	id, err := d.Organizations.IDOf(ctx, by.AccountID)
	if err != nil {
		return err
	}
	// One transaction, holding the organization: who joins it holds it too, and
	// is either counted here or finds no invitation. The person is held first, as
	// by the deletion of their account: of two of their organizations deleted at
	// once, the second finds the first gone.
	err = d.Repository.Transaction(ctx, func(tx repository.Repository) error {
		if err := tx.HoldPerson(ctx, by.PersonID); err != nil {
			return err
		}
		there, err := tx.HoldOrganization(ctx, id)
		if err != nil {
			return err
		}
		if !there {
			return ErrNoAccount
		}
		org, err := tx.GetOrganization(ctx, id)
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNoAccount // deleted already
		}
		if err != nil {
			return err
		}
		member, err := founding(ctx, tx, id, by)
		if err != nil {
			return err
		}
		if strings.TrimSpace(name) != org.Name {
			return ErrNameNotTyped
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
		// A Personal account is the person's, who may work in it again.
		if member.Founded {
			return markDeleted(ctx, tx, id, member.ID)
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

func (d *deletions) Forget(ctx context.Context, personID int64) error {
	old, err := d.Repository.GetDeleted(ctx, personID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// A server that has not heard may still write to the account, and that
	// would be the new organization's.
	if time.Since(old.DeletedAt) < d.Heard {
		return ErrDeleting
	}
	id := old.OrganizationID
	// Not through empty, whose recovered panic would pass for emptied.
	if err := d.emptyAccount(ctx, id, personID); err != nil && !errors.Is(err, errNotDue) {
		return err
	}
	forgotten := false
	err = d.Repository.Transaction(ctx, func(tx repository.Repository) error {
		// The organization first: whoever empties its account holds it, and
		// finds it gone once they are through.
		there, err := tx.DeleteDeleted(ctx, id)
		if err != nil || !there {
			return err
		}
		if err := tx.DeleteMembersOf(ctx, id); err != nil {
			return err
		}
		forgotten = true
		return tx.SaveGuest(ctx, model.Guest{ID: personID, CreatedAt: time.Now().UTC()})
	})
	if err != nil || !forgotten {
		return err
	}
	line(ctx, AuditOrganizationForget, id).Str("user_id", monoflake.ID(personID).String()).Msg("a deleted organization was let go of")
	if err := d.ClosedChanged(context.WithoutCancel(ctx)); err != nil {
		zlog.Warn().Err(err).Msg("[authn] the account of a deleted organization is open only when the list is next read")
	}
	return nil
}

func (d *deletions) Deletable(ctx context.Context, by entity.Acting) (bool, error) {
	if by.PersonID == addon.RootAccountID {
		return false, nil
	}
	id, err := d.Organizations.IDOf(ctx, by.AccountID)
	if err != nil {
		return false, err
	}
	if _, err := founding(ctx, d.Repository, id, by); errors.Is(err, ErrNotFounder) {
		return false, nil
	} else if err != nil {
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
	frozen, err := d.Repository.ListFrozen(ctx)
	if err != nil {
		return nil, err
	}
	ids = append(ids, frozen...)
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
		err := d.empty(ctx, row.OrganizationID, row.AccountID)
		// One whose account was deleted meanwhile is gone with it.
		if err != nil && !errors.Is(err, errNotDue) && !errors.Is(err, addon.ErrNotFound) {
			failed = append(failed, fmt.Errorf("%w: organization %d: %w", ErrEmpty, row.OrganizationID, err))
		}
	}
	return errors.Join(failed...)
}

// empty empties the account of one deleted organization. A panic ends here, so
// those after it are emptied all the same.
func (d *deletions) empty(ctx context.Context, organization, account int64) error {
	defer recovered.Log("authn: emptying the account of a deleted organization")
	return d.emptyAccount(ctx, organization, account)
}

func (d *deletions) emptyAccount(ctx context.Context, organization, account int64) error {
	// Asked in the transaction that empties it, where one server alone finds it
	// still to be done.
	return d.EmptyAccount(ctx, account, func(tx repository.Repository) error {
		due, err := tx.HoldToEmpty(ctx, organization)
		if err == nil && !due {
			err = errNotDue
		}
		return err
	})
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
	end, ok := addon.Round(ctx)
	if !ok {
		return
	}
	defer end()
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
