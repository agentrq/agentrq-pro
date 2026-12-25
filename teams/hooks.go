// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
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
	// WorkspaceUnshared runs when a workspace stops being shared with a
	// team, or its tasks, shared until then, are held back from the team.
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
	// WorkspaceIDResets runs as Teams is built, once Teams' rows moved, with
	// every workspace id reset the server logged, oldest first, for the same
	// reason: those made without the add-ons linked ran no hook. The same
	// resets run again each time. One made with the add-ons linked is the
	// server's addon.Hooks.WorkspaceIDReset.
	WorkspaceIDResets func(tx *gorm.DB, resets []addon.WorkspaceIDReset) error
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

// moveAccountID moves the rows of Teams, then those of the add-ons on it, by
// an account's id reset.
func moveAccountID(tx *gorm.DB, oldID, newID int64) error {
	if err := teamrepo.MoveAccountID(tx, oldID, newID); err != nil {
		return err
	}
	return runHooks(func(h Hooks) func(*gorm.DB, int64, int64) error { return h.AccountIDReset },
		func(f func(*gorm.DB, int64, int64) error) error { return f(tx, oldID, newID) })
}

// moveWorkspaceIDs moves the rows of Teams, then those of the add-ons on it,
// by the workspace id resets.
func moveWorkspaceIDs(tx *gorm.DB, resets []addon.WorkspaceIDReset) error {
	if err := teamrepo.MoveWorkspaceIDs(tx, resets); err != nil {
		return err
	}
	return runHooks(func(h Hooks) func(*gorm.DB, []addon.WorkspaceIDReset) error { return h.WorkspaceIDResets },
		func(f func(*gorm.DB, []addon.WorkspaceIDReset) error) error { return f(tx, resets) })
}

// serverHooks are Teams' part in the server's own changes (teamrepo.Hooks),
// and in an account's deletion, whether Teams is on or not.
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
			accountLeft(ctx, userID, teamentity.AuditTeamLeave, teams.Left)
			accountLeft(ctx, userID, teamentity.AuditTeamDelete, teams.Ended)
			if len(teams.Ended) > 0 {
				wakePurge()
			}
		})
		return nil
	}
	return h
}

// accountLeft writes the audit line of each team a deleted account left, or
// was the last member of.
func accountLeft(ctx context.Context, userID int64, action audit.Action, teams []int64) {
	for _, id := range teams {
		audit.SuccessFromContext(ctx, action).Str("user_id", monoflake.ID(userID).String()).Str("team_id", monoflake.ID(id).String()).
			Msg("a deleted account left its team")
	}
}

// built is whether Teams was built in this start.
var built atomic.Bool

// Built is whether Teams was built in this start: on, with its routes and
// hooks running. An add-on that needs Teams checks it in its own Build,
// which runs after Teams': it registered after Teams, as it imports this
// package. Teams' setting alone does not say it: a start that never built
// it, or failed to, leaves this false.
func Built() bool { return built.Load() }
