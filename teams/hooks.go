// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/internal/upkeep"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

// Hooks are another add-on's part in Teams' own changes, as addon.Hooks are
// in the server's: each runs inside the transaction of the change it
// follows, on tx, so the add-on's rows move with Teams' or not at all; an
// error rolls the change back. A nil hook does nothing. While Teams is off a
// team changes only as a member's account is deleted, which runs
// MemberLeaving and TeamDeleting.
//
// A hook writes only its add-on's own tables, and reads what it needs in tx:
// it must not start another transaction, nor publish anything itself, since
// the change may still roll back. It tells of its change with
// addon.AfterCommit.
type Hooks struct {
	// TeamDeleting runs before a team's rows go.
	TeamDeleting func(tx *gorm.DB, teamID int64) error
	// MemberLeaving runs once userID is out of the team, which they left or
	// callerID removed them from, before their shares go. A member whose
	// account is deleted leaves too, their workspaces, docs and tasks gone
	// already.
	MemberLeaving func(tx *gorm.DB, teamID, callerID, userID int64, at time.Time) error
	// MemberLinked runs once userID is in the team, having joined with the
	// address that an imported file has of the member fileID, whose work there
	// becomes theirs.
	MemberLinked func(tx *gorm.DB, teamID, fileID, userID int64, at time.Time) error
	// WorkspaceUnshared runs when a workspace stops being shared with a
	// team, or its tasks, shared until then, are held back from the team:
	// before the share's row changes, so its tasks are held before that.
	WorkspaceUnshared func(tx *gorm.DB, teamID, workspaceID, userID int64, at time.Time) error
	// PanoDocUnshared runs when a Pano doc leaves a team, its share gone. A
	// doc deleted is told by the server's addon.Hooks.PanoDocDeleted, which
	// runs whether Teams is on or not.
	PanoDocUnshared func(tx *gorm.DB, teamID, docID int64) error
	// AccountIDReset runs as Teams is built, for every account id reset the
	// server logged, once Teams' rows moved: one made without the add-ons
	// linked ran no hook. An add-on that is off then has no start to move its
	// rows in, and Teams' later changes would not find them. The same reset
	// runs again each time. One made with the add-ons linked is the
	// server's addon.Hooks.AccountIDReset.
	AccountIDReset func(tx *gorm.DB, oldID, newID int64) error
	// TeamData writes the add-on's part of a team's file, in lists no other
	// has. Unlike the others it follows no change: it reads what any member of
	// the team may, and whoever asked is one. While the add-on is off it writes
	// nothing, and says so (Missing).
	TeamData func(ctx context.Context, teamID int64, w addon.DataFileWriter) (teamentity.TeamDataPart, error)
	// ImportTeamData brings the add-on's part of a team's file into the team, in
	// tx, or without write says what it would and writes nothing. In a check a
	// new team is not there yet. The file is whatever somebody uploaded; the rest
	// of in is Teams' own, and says what of the account's the team sees.
	ImportTeamData func(tx *gorm.DB, in teamentity.TeamDataPartImport, write bool) (teamentity.TeamDataPartImported, error)
}

// added are the hooks other add-ons added, in the order they added them.
var added struct {
	mu  sync.Mutex
	all []Hooks
}

// AddHooks adds an add-on's hooks to Teams' changes, after those added
// before. Call it from the add-on's init: an add-on that imports this
// package is registered after Teams, and its hooks are there before Teams
// is built.
func AddHooks(h Hooks) {
	added.mu.Lock()
	defer added.mu.Unlock()
	added.all = append(added.all, h)
}

// addedHooks are the hooks added so far.
func addedHooks() []Hooks {
	added.mu.Lock()
	defer added.mu.Unlock()
	return added.all
}

// runHooks calls each added hook pick gives, in turn, until one fails. A nil
// one is skipped.
func runHooks[F any](pick func(Hooks) F, call func(F) error) error {
	for _, h := range addedHooks() {
		f := pick(h)
		if reflect.ValueOf(f).IsNil() {
			continue
		}
		if err := call(f); err != nil {
			return err
		}
	}
	return nil
}

// hookDeps are the team rows' changes' Deps: lockUser, and the hooks other
// add-ons added, run as each change happens, in its transaction.
func hookDeps(lockUser func(tx *gorm.DB, userID int64) error) teamrepo.Deps {
	return teamrepo.Deps{
		LockUser: lockUser,
		TeamDeleting: func(tx *gorm.DB, teamID int64) error {
			return runHooks(func(h Hooks) func(*gorm.DB, int64) error { return h.TeamDeleting },
				func(f func(*gorm.DB, int64) error) error { return f(tx, teamID) })
		},
		MemberLeaving: func(tx *gorm.DB, teamID, callerID, userID int64, at time.Time) error {
			return runHooks(func(h Hooks) func(*gorm.DB, int64, int64, int64, time.Time) error { return h.MemberLeaving },
				func(f func(*gorm.DB, int64, int64, int64, time.Time) error) error {
					return f(tx, teamID, callerID, userID, at)
				})
		},
		MemberLinked: func(tx *gorm.DB, from teammodel.ImportedMember, userID int64, at time.Time) error {
			addon.AfterCommit(tx, func(ctx context.Context) { auditLinked(ctx, from, userID) })
			return runHooks(func(h Hooks) func(*gorm.DB, int64, int64, int64, time.Time) error { return h.MemberLinked },
				func(f func(*gorm.DB, int64, int64, int64, time.Time) error) error {
					return f(tx, from.TeamID, from.FileID, userID, at)
				})
		},
		WorkspaceUnshared: func(tx *gorm.DB, teamID, workspaceID, userID int64, at time.Time) error {
			return runHooks(func(h Hooks) func(*gorm.DB, int64, int64, int64, time.Time) error { return h.WorkspaceUnshared },
				func(f func(*gorm.DB, int64, int64, int64, time.Time) error) error {
					return f(tx, teamID, workspaceID, userID, at)
				})
		},
		PanoDocUnshared: func(tx *gorm.DB, teamID, docID int64) error {
			return runHooks(func(h Hooks) func(*gorm.DB, int64, int64) error { return h.PanoDocUnshared },
				func(f func(*gorm.DB, int64, int64) error) error { return f(tx, teamID, docID) })
		},
	}
}

// teamDataParts writes the parts of a team's file the added hooks give.
func teamDataParts(ctx context.Context, teamID int64, w addon.DataFileWriter) (parts []teamentity.TeamDataPart, err error) {
	type write = func(context.Context, int64, addon.DataFileWriter) (teamentity.TeamDataPart, error)
	err = runHooks(func(h Hooks) write { return h.TeamData }, func(f write) error {
		part, err := f(ctx, teamID, w)
		parts = append(parts, part)
		return err
	})
	return parts, err
}

// importTeamParts brings the parts of a team's file in that the added hooks
// have, on tx.
func importTeamParts(tx *gorm.DB) func(context.Context, teamentity.TeamDataPartImport, bool) ([]teamentity.TeamDataPartImported, error) {
	return func(_ context.Context, in teamentity.TeamDataPartImport, write bool) (parts []teamentity.TeamDataPartImported, err error) {
		type bring = func(*gorm.DB, teamentity.TeamDataPartImport, bool) (teamentity.TeamDataPartImported, error)
		err = runHooks(func(h Hooks) bring { return h.ImportTeamData }, func(f bring) error {
			part, err := f(tx, in, write)
			parts = append(parts, part)
			return err
		})
		return parts, err
	}
}

// moveAccountID moves the rows of Teams, then those of the add-ons on it, by
// an account's id reset.
func moveAccountID(tx *gorm.DB, oldID, newID int64) error {
	if err := teamrepo.MoveAccountID(tx, oldID, newID); err != nil {
		return err
	}
	return runHooks(func(h Hooks) func(*gorm.DB, int64, int64) error { return h.AccountIDReset },
		func(f func(*gorm.DB, int64, int64) error) error { return f(tx, oldID, newID) })
}

// accountFrozen is what Teams does, whether it is on or not, when the sign-in add-on
// closes and keeps the account of somebody who is in an organization no more.
func accountFrozen(tx *gorm.DB, accountID int64) error {
	// A server set up without Teams, as a test's may be, has none of its rows.
	if !slices.ContainsFunc(addon.Registered(), func(a addon.AddOn) bool { return a.Name == AddOn.Name }) {
		return nil
	}
	return teamrepo.New(nil, hookDeps(nil)).Freeze(tx, accountID, time.Now())
}

// serverHooks are Teams' part in the server's own changes (teamrepo.Hooks),
// and in an account's deletion and emptying, whether Teams is on or not.
func serverHooks() addon.Hooks {
	h := teamrepo.Hooks()
	// The hooks write in the server's transaction, and add no one to a team.
	store := teamrepo.New(nil, hookDeps(nil))
	h.AccountDeleted = func(tx *gorm.DB, userID int64, at time.Time) error {
		teams, err := store.DeleteAccount(tx, userID, at)
		if err != nil {
			return err
		}
		addon.AfterCommit(tx, func(ctx context.Context) {
			upkeep.AccountLeft(ctx, userID, teams.Left, teams.Ended, wakePurge)
		})
		return nil
	}
	h.AccountMoved = func(tx *gorm.DB, from, _ int64) error { return store.MoveAccount(tx, from) }
	h.AccountEmptied = func(tx *gorm.DB, userID int64, at time.Time) error {
		teams, err := store.EmptyAccount(tx, userID, at)
		if err != nil {
			return err
		}
		addon.AfterCommit(tx, func(ctx context.Context) {
			upkeep.AccountEmptied(ctx, userID, teams.Left, teams.Ended, wakePurge)
		})
		return nil
	}
	return h
}

// built is whether Teams was built in this start.
var built atomic.Bool

// Built is whether Teams was built in this start: on, with its routes and
// hooks running. An add-on that needs Teams checks it in its own Build,
// which runs after Teams': it registered after Teams, as it imports this
// package. Teams' setting alone does not say it: a start that never built
// it, or failed to, leaves this false.
func Built() bool { return built.Load() }
