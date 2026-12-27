// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// namedIDs is how many account ids an error names.
const namedIDs = 20

// mover moves the server's accounts between its own table and the add-on's:
// every row but root's, its id and all else as it was, in one transaction that
// ends with the table they left dropped. An error leaves both tables as they
// were.
type mover struct{ tables repository.Tables }

// NewMover is a Mover between t.
func NewMover(t repository.Tables) Mover { return mover{t} }

// TakeUnless moves the accounts into the add-on's table. refuse, when not nil,
// is why they may not move now; a table an older release left beside those
// moved is still seen to. ErrBothTables when people are in both, as after an
// older release ran on accounts moved before.
func (m mover) TakeUnless(refuse error) (entity.Moved, error) {
	return m.move(func(ctx context.Context, tx repository.Tables) (entity.Moved, error) {
		// Every start asks. With nothing to move it locks no table: behind a
		// long read, such as a backup, every sign-in would then wait too.
		there, err := tx.HasTable(ctx, addon.AccountsTable)
		if err != nil || !there {
			return entity.Moved{}, err
		}
		here, err := hold(ctx, tx, there)
		if err != nil {
			return entity.Moved{}, err
		}
		if here > 0 {
			// Nobody but root, whose account is the same on every server:
			// dropping the table loses nothing.
			return entity.Moved{DroppedEmpty: true}, drop(ctx, tx, addon.AccountsTable)
		}
		if refuse != nil {
			return entity.Moved{}, refuse
		}
		if err := checkColumns(ctx, tx); err != nil {
			return entity.Moved{}, err
		}
		return moveRows(ctx, tx, addon.AccountsTable, model.AccountsTable)
	})
}

// GiveBack moves the accounts back into the server's table, made as an older
// release makes it, with root's account in it, and drops the add-on's, which
// the next start makes again: empty, so that it moves the accounts again.
// ErrBothTables as for TakeUnless.
func (m mover) GiveBack() (entity.Moved, error) {
	return m.move(func(ctx context.Context, tx repository.Tables) (entity.Moved, error) {
		there, err := tx.HasTable(ctx, addon.AccountsTable)
		if err != nil {
			return entity.Moved{}, err
		}
		here, err := hold(ctx, tx, there)
		if err != nil || there && here == 0 {
			return entity.Moved{}, err
		}
		if !there {
			// One an operator made for reports of their own has the name.
			view, err := tx.HasView(ctx, addon.AccountsTable)
			if err != nil {
				return entity.Moved{}, err
			}
			if view {
				return entity.Moved{}, inUse(addon.AccountsTable, "view "+addon.AccountsTable)
			}
			if err := tx.CreateServerTable(ctx); err != nil {
				return entity.Moved{}, err
			}
		}
		// Without it, an older release would give root another id, and none of
		// what it has.
		roots, err := tx.CountRoot(ctx)
		if err != nil {
			return entity.Moved{}, err
		}
		if roots == 0 {
			made, err := rootMade(ctx, tx)
			if err != nil {
				return entity.Moved{}, err
			}
			if err := tx.CreateServerAccount(ctx, mapper.RootToModel(addon.RootAccountID, repository.RootEmail, repository.RootName, made)); err != nil {
				return entity.Moved{}, err
			}
		}
		return moveRows(ctx, tx, model.AccountsTable, addon.AccountsTable)
	})
}

// HaveMoved is whether the accounts are where only the add-on finds them: some
// are in its table, or the server's is gone, as where only root had one.
// ErrBothTables when people have accounts in both.
func (m mover) HaveMoved() (bool, error) {
	ctx := context.Background()
	there, err := m.tables.HasTable(ctx, addon.AccountsTable)
	if err != nil || !there {
		return err == nil, err
	}
	moved, err := m.tables.HasAccounts(ctx)
	if err != nil || !moved {
		return false, err
	}
	people, err := m.tables.CountOtherPeople(ctx, repository.RootEmail)
	if people > 0 {
		err = bothTables(ctx, m.tables, people)
	}
	return err == nil, err
}

func (m mover) Close() { m.tables.Close() }

// rootMade is when root's account was made, which the server keeps while there
// is no users table; zero when it kept nothing. At the next upgrade it would
// take the restored row's date for it.
func rootMade(ctx context.Context, tx repository.Tables) (time.Time, error) {
	there, err := tx.HasTable(ctx, "root_accounts")
	if err != nil || !there {
		return time.Time{}, err
	}
	return tx.GetRootMade(ctx)
}

// move holds the accounts on this release's instances and has do move them.
// It starts over from a deadlock with an instance of an older release.
func (m mover) move(do func(context.Context, repository.Tables) (entity.Moved, error)) (entity.Moved, error) {
	ctx := context.Background()
	for attempt := 1; ; attempt++ {
		var out entity.Moved
		err := m.tables.Transaction(ctx, func(tx repository.Tables) error {
			err := tx.Lock(ctx)
			if err == nil {
				out, err = do(ctx, tx)
			}
			return err
		})
		if err == nil {
			return out, nil
		}
		if !repository.WrittenMeanwhile(err) || attempt == Attempts {
			return entity.Moved{}, err
		}
	}
}

// hold holds both tables until the transaction ends, then counts the accounts
// in the add-on's: ErrBothTables when the server's, which may not be there, has
// people too.
func hold(ctx context.Context, tx repository.Tables, there bool) (here int64, err error) {
	if err := tx.HoldTables(ctx, there); err != nil {
		return 0, err
	}
	here, err = tx.CountAccounts(ctx)
	if err != nil || !there {
		return here, err
	}
	people, err := tx.CountPeople(ctx)
	if err != nil {
		return 0, err
	}
	if here > 0 && people > 0 {
		return 0, bothTables(ctx, tx, people)
	}
	return here, nil
}

// moveRows copies every account but root's between the two tables, compares
// them, and drops from.
func moveRows(ctx context.Context, tx repository.Tables, from, to string) (entity.Moved, error) {
	if err := tx.CopyAccounts(ctx, from, to); err != nil {
		return entity.Moved{}, err
	}
	out, err := compare(ctx, tx, from, to)
	if err != nil {
		return entity.Moved{}, err
	}
	return out, drop(ctx, tx, from)
}

// compare is ErrNotTheSame unless to has every account from has but root's,
// each column the same, and no other.
func compare(ctx context.Context, tx repository.Tables, from, to string) (entity.Moved, error) {
	was, err := copied(ctx, tx, from)
	if err != nil {
		return entity.Moved{}, err
	}
	is, err := copied(ctx, tx, to)
	if err != nil {
		return entity.Moved{}, err
	}
	ids, err := tx.ListDiffering(ctx, from, to, namedIDs)
	if err != nil {
		return entity.Moved{}, err
	}
	if len(ids) > 0 || was != is {
		return entity.Moved{}, fmt.Errorf("%w: %d accounts, %d of them deleted, became %d and %d; the first ids that differ: %v",
			ErrNotTheSame, was.Accounts, was.Deleted, is.Accounts, is.Deleted, ids)
	}
	return is, nil
}

// copied counts the accounts of a table that a move is of.
func copied(ctx context.Context, tx repository.Tables, table string) (entity.Moved, error) {
	c, err := tx.CountCopied(ctx, table)
	return mapper.CopiedToEntity(c), err
}

// drop drops a table that nothing of the operator's uses, and is
// repository.ErrInUse with the names of what does, for the caller to undo. The
// database would drop it all the same: with it a trigger, on SQLite by ON
// DELETE CASCADE another table's rows, and there a view would be left broken.
func drop(ctx context.Context, tx repository.Tables, table string) error {
	names, err := tx.ListUses(ctx, table)
	if err != nil {
		return err
	}
	rows, breaks, err := tx.ListViews(ctx, table)
	if err != nil {
		return err
	}
	// A view that can't be read now, as with a function only its owner's own
	// tool has, is told by its text; the others by reading them again after.
	views := slices.DeleteFunc(mapper.ViewsToEntity(rows), func(v entity.View) bool {
		if tx.ViewReadable(ctx, v.Name) {
			return false
		}
		if v.Uses {
			names = append(names, "view "+v.Name)
		}
		return true
	})
	// Where a view can be left broken, in any case, to name those that are;
	// the caller undoes it.
	if len(names) == 0 || breaks {
		if err := tx.DropTable(ctx, table); err != nil && len(names) == 0 {
			return err
		}
		for _, v := range views {
			if !tx.ViewReadable(ctx, v.Name) {
				names = append(names, "view "+v.Name)
			}
		}
	}
	if len(names) > 0 {
		return inUse(table, strings.Join(names, ", "))
	}
	return nil
}

func inUse(table, by string) error {
	return fmt.Errorf("%w: %s, by: %s", repository.ErrInUse, table, by)
}

// bothTables is ErrBothTables with the ids in the server's table, people of
// them.
func bothTables(ctx context.Context, tx repository.Tables, people int64) error {
	ids, err := tx.ListPeople(ctx, namedIDs)
	if err != nil {
		return err
	}
	return fmt.Errorf("%w; %d there, the first ids: %v", ErrBothTables, people, ids)
}

// checkColumns is ErrColumns when the server's table has a column no release
// made, which would be lost with it.
func checkColumns(ctx context.Context, tx repository.Tables) error {
	columns, err := tx.ListColumns(ctx)
	known := strings.Split(model.AccountColumns, ", ")
	columns = slices.DeleteFunc(columns, func(c string) bool { return slices.Contains(known, c) })
	if len(columns) > 0 {
		return fmt.Errorf("%w: %s", ErrColumns, strings.Join(columns, ", "))
	}
	return err
}
