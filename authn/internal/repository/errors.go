// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrNotFound is an organization or an account that is not there.
	ErrNotFound err = "not found"
	// ErrCounts is a start after which some account would have no Personal
	// organization of its own, or not be its admin.
	ErrCounts err = "the accounts and their Personal organizations do not match"
	// ErrAccountsElsewhere is a sign-up on a server that runs without the
	// add-on, whose accounts are in the add-on's table.
	ErrAccountsElsewhere err = "the accounts are kept by the sign-in add-on, which is off: a sign-up now could give a person a second account"
	// ErrNotTheSame is a move whose rows are not what they were. It is undone.
	ErrNotTheSame err = "the accounts would not be the same after the move, so nothing was moved: look for a trigger or a rule of your own that changes them, then start again"
	// ErrColumns is a users table with columns that have no place to go.
	ErrColumns err = "the users table has columns AgentRQ does not know, which would be lost: remove them, or move them to a table of your own, then start again"
	// ErrInUse is a table to drop that something of the operator's uses.
	ErrInUse err = "nothing was moved: a table that goes with the move is used by something that is not AgentRQ's; remove it, and make it again on the other table once the accounts have moved"
	// ErrNotOwner is a table to drop that is another database user's.
	ErrNotOwner err = "nothing was moved: only a table's owner can drop it; connect as its owner, or run ALTER TABLE ... OWNER TO with AgentRQ's database user, then start again"
	// ErrHeld is a table of the accounts that another session keeps.
	ErrHeld err = "nothing was moved: another session, such as a dump of the database or a transaction left open, has the users or the addon_authn_users table; end it, or let it finish, and start again. To find it: SELECT pid, application_name, state, query FROM pg_stat_activity WHERE pid IN (SELECT pid FROM pg_locks WHERE granted AND relation IN (to_regclass('users'), to_regclass('addon_authn_users')))"
	// ErrBothTables is people in the server's table and the add-on's.
	ErrBothTables err = "people have accounts both in the users table and in addon_authn_users: an older release ran after the accounts were moved, and may have given the same people new accounts; nothing was changed. See \"An older release ran after the move\" in the sign-in add-on's README"
)
