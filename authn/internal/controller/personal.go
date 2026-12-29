// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// Attempts is how many times a start tries again when another instance writes
// the same rows meanwhile.
const Attempts = 10

// CreatePersonal stores p, a Personal organization, and reports whether it
// did: not when the person has one already. repository.ErrNotFound when there
// is no such account.
func CreatePersonal(ctx context.Context, r repository.Repository, p entity.Organization) (bool, error) {
	return createPersonal(ctx, r, p, func(repository.Repository) error { return nil })
}

// createPersonal does it after first, in one transaction.
func createPersonal(ctx context.Context, r repository.Repository, p entity.Organization, first func(tx repository.Repository) error) (bool, error) {
	row := mapper.PersonalToModel(p)
	created := false
	err := r.Transaction(ctx, func(tx repository.Repository) error {
		if err := first(tx); err != nil {
			return err
		}
		// The membership first: of two at once the second waits here for the
		// first, then finds its row.
		made, err := tx.CreateMember(ctx, row.Member)
		if err != nil || !made {
			return err
		}
		there, err := tx.CountAccounts(ctx, row.Member.UserID)
		if err != nil {
			return err
		}
		if there == 0 {
			return repository.ErrNotFound
		}
		if err := tx.CreateOrganization(ctx, row.Organization); err != nil {
			return err
		}
		if err := tx.DeleteGuest(ctx, row.Member.UserID); err != nil {
			return err
		}
		created = true
		return tx.TellNew(ctx, row.Organization.ID)
	})
	return created && err == nil, err
}

// CreateMissingPersonal stores what personal gives for each account without a
// Personal organization, all of them or, when any account would still not have
// one, none: ErrCounts. Guests are left out.
func CreateMissingPersonal(ctx context.Context, r repository.Repository, personal func(userID int64) entity.Organization) (entity.Counts, error) {
	for attempt := 1; ; attempt++ {
		var c entity.Counts
		// Of one moment, so that an account signing up meanwhile is in all of
		// the counts or in none.
		err := r.SnapshotTransaction(ctx, func(tx repository.Repository) (err error) {
			if err := tx.HoldWrites(ctx); err != nil {
				return err
			}
			c, err = createMissing(ctx, tx, personal)
			return err
		})
		if !repository.WrittenMeanwhile(err) || attempt == Attempts {
			return c, err
		}
	}
}

func createMissing(ctx context.Context, tx repository.Repository, personal func(userID int64) entity.Organization) (entity.Counts, error) {
	var c entity.Counts
	missing, err := tx.ListAccountsWithoutPersonal(ctx)
	if err != nil {
		return c, err
	}
	if len(missing) > 0 {
		personals := make([]entity.Organization, len(missing))
		for i, userID := range missing {
			personals[i] = personal(userID)
		}
		organizations, members := mapper.PersonalsToModel(personals)
		// A membership another instance stores meanwhile fails this one on
		// Postgres, by the snapshot, as a conflict to start over from.
		if err := tx.CreateMembers(ctx, members); err != nil {
			return c, err
		}
		if err := tx.CreateOrganizations(ctx, organizations); err != nil {
			return c, err
		}
	}
	counted, err := tx.CountPersonal(ctx)
	c = mapper.CountsToEntity(counted)
	if err != nil {
		return c, err
	}
	if c.Members != c.Accounts || c.Organizations != c.Accounts {
		return c, fmt.Errorf("%w: %d accounts, %d admins of their own, %d organizations", ErrCounts, c.Accounts, c.Members, c.Organizations)
	}
	c.Created = int64(len(missing))
	return c, nil
}

// MoveAccounts is MoveAccount for each, in turn, all or none.
func MoveAccounts(ctx context.Context, r repository.Repository, moves []entity.Move) error {
	return r.Transaction(ctx, func(tx repository.Repository) error {
		if err := tx.HoldWrites(ctx); err != nil {
			return err
		}
		for _, m := range moves {
			if err := MoveAccount(ctx, tx, m.OldID, m.NewID); err != nil {
				return err
			}
		}
		return nil
	})
}

// MoveAccount moves the memberships and the invitations of the account oldID
// to newID, in the
// transaction r is on, the Personal one's own id with it. Again, it finds
// nothing to move. When newID has a Personal organization already, that one
// stays and oldID's goes: a person has one.
func MoveAccount(ctx context.Context, r repository.Repository, oldID, newID int64) error {
	if oldID == 0 || oldID == newID {
		return nil
	}
	taken, err := r.CountMembers(ctx, newID)
	if err != nil {
		return err
	}
	if taken > 0 {
		if err := deletePersonal(ctx, r, oldID); err != nil {
			return err
		}
	}
	if err := r.SaveMemberID(ctx, oldID, newID); err != nil {
		return err
	}
	if err := r.SaveMemberUser(ctx, oldID, newID); err != nil {
		return err
	}
	return r.SaveInviter(ctx, oldID, newID)
}

// DeleteAccount deletes a deleted person's own organizations, every
// membership of theirs and the invitations they made, in the transaction r is
// on. Their accounts in others stay, frozen, so closed. Again, it finds
// nothing to delete.
func DeleteAccount(ctx context.Context, r repository.Repository, userID int64) error {
	own, err := r.ListOwn(ctx, userID)
	if err != nil {
		return err
	}
	if err := deletePersonal(ctx, r, userID); err != nil {
		return err
	}
	for _, o := range own {
		if o.AccountID == userID {
			continue
		}
		if err := closeFounded(ctx, r, o); err != nil {
			return err
		}
	}
	if err := r.FreezeMemberships(ctx, userID); err != nil {
		return err
	}
	if err := r.DeleteMemberships(ctx, userID); err != nil {
		return err
	}
	if err := r.DeleteGuest(ctx, userID); err != nil {
		return err
	}
	return r.DeleteInvitationsFrom(ctx, userID)
}

// closeFounded deletes another organization of a deleted person's. What their
// account in it holds is not the server's to clear with theirs, so it stays
// marked, with their membership, and is emptied as any deleted one is.
func closeFounded(ctx context.Context, r repository.Repository, o model.Own) error {
	// Those left are of accounts that are gone.
	if err := r.DeleteOthers(ctx, o.OrganizationID, o.AccountID); err != nil {
		return err
	}
	if err := r.DeleteInvitationsOf(ctx, o.OrganizationID); err != nil {
		return err
	}
	if o.Deleted {
		return nil
	}
	return markDeleted(ctx, r, o.OrganizationID, o.AccountID)
}

// markDeleted deletes an organization that is not a Personal one's way: its
// account is nobody's ever again, so it leaves the teams it shares at once.
func markDeleted(ctx context.Context, r repository.Repository, organizationID, accountID int64) error {
	marked, err := r.SaveDeleted(ctx, organizationID, time.Now().UTC())
	if err != nil || !marked {
		return err
	}
	if err := r.TellDeleted(ctx, organizationID); err != nil {
		return err
	}
	return r.TellClosed(ctx, accountID)
}

// deletePersonal deletes a person's Personal organization with everyone's
// membership of it.
func deletePersonal(ctx context.Context, r repository.Repository, userID int64) error {
	id, err := r.GetPersonalID(ctx, userID)
	if errors.Is(err, repository.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := r.DeleteMembersOf(ctx, id); err != nil {
		return err
	}
	if err := r.DeleteInvitationsOf(ctx, id); err != nil {
		return err
	}
	return r.DeleteOrganization(ctx, id)
}

// CheckNew refuses the new account id, as ErrAccountsElsewhere, when it is not
// in the add-on's table while others are: a person who has an account there
// would get a second one.
func CheckNew(ctx context.Context, r repository.Repository, id int64) error {
	if id == addon.RootAccountID {
		return nil
	}
	if itself, err := r.HasAccount(ctx, id); err != nil || itself {
		return err
	}
	if others, err := r.HasAccounts(ctx); err != nil || !others {
		return err
	}
	return ErrAccountsElsewhere
}
