// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import "errors"

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrNotFound is an organization or an account that is not there.
	ErrNotFound err = "not found"
	// ErrBusy is an organization that others held for longer than HoldWait.
	ErrBusy err = "somebody else is changing this organization: try again in a moment"
	// ErrInUse is a table to drop that something of the operator's uses.
	ErrInUse err = "nothing was moved: a table that goes with the move is used by something that is not AgentRQ's; remove it, and make it again on the other table once the accounts have moved"
	// ErrNotOwner is a table to drop that is another database user's.
	ErrNotOwner err = "nothing was moved: only a table's owner can drop it; connect as its owner, or run ALTER TABLE ... OWNER TO with AgentRQ's database user, then start again"
	// ErrHeld is a table of the accounts that another session keeps.
	ErrHeld err = "nothing was moved: another session, such as a dump of the database or a transaction left open, has the users or the addon_authn_users table; end it, or let it finish, and start again. To find it: SELECT pid, application_name, state, query FROM pg_stat_activity WHERE pid IN (SELECT pid FROM pg_locks WHERE granted AND relation IN (to_regclass('users'), to_regclass('addon_authn_users')))"
)

// LockedOut is whether err is of a wait for another transaction that took too
// long. Postgres alone says so.
func LockedOut(err error) bool {
	var pg interface{ SQLState() string }
	return errors.As(err, &pg) && pg.SQLState() == "55P03" // lock not available
}

// WrittenMeanwhile is whether err is another transaction's doing, which a new
// one gets past.
func WrittenMeanwhile(err error) bool {
	var pg interface{ SQLState() string }
	return errors.As(err, &pg) && (pg.SQLState() == "40001" || pg.SQLState() == "40P01") // serialization failure, deadlock
}
