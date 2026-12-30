// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teamrepo stores the Teams add-on's rows: teams, their members,
// invitations and activity, and the workspaces shared with them. It reads
// the server's database through the add-on API's DB, and is given what it
// needs of the server's own code in Deps.
package teamrepo

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// Deps is what the team rows' changes need of the server: a lock on an
// account, and the team hooks, which every add-on that added its own to
// Teams' (teams.AddHooks) hears.
type Deps struct {
	// LockUser holds an account's row until the transaction ends.
	LockUser func(tx *gorm.DB, userID int64) error
	// TeamDeleting runs the TeamDeleting hooks.
	TeamDeleting func(tx *gorm.DB, teamID int64) error
	// MemberLeaving runs the MemberLeaving hooks.
	MemberLeaving func(tx *gorm.DB, teamID, callerID, userID int64, at time.Time) error
	// MemberLinked runs the MemberLinked hooks for userID, who joined and is
	// the imported member from now on.
	MemberLinked func(tx *gorm.DB, from teammodel.ImportedMember, userID int64, at time.Time) error
	// WorkspaceUnshared runs the WorkspaceUnshared hooks.
	WorkspaceUnshared func(tx *gorm.DB, teamID, workspaceID, userID int64, at time.Time) error
	// PanoDocUnshared runs the PanoDocUnshared hooks.
	PanoDocUnshared func(tx *gorm.DB, teamID, docID int64) error
}

// Repo is the team rows' store.
type Repo struct {
	db   func(ctx context.Context) *gorm.DB
	deps Deps
}

// New is a store reading and writing through db, a connection for the
// request's context.
func New(db func(ctx context.Context) *gorm.DB, deps Deps) *Repo {
	return &Repo{db: db, deps: deps}
}

func (r *Repo) conn(ctx context.Context) *gorm.DB { return r.db(ctx) }

// OnContext is db with each connection bound to the context it is asked for.
func OnContext(db func(ctx context.Context) *gorm.DB) func(ctx context.Context) *gorm.DB {
	return func(ctx context.Context) *gorm.DB { return db(ctx).WithContext(ctx) }
}

// Repository is what a change made of several reads and writes does them
// with, in one transaction. It grows as such changes move to their
// controllers.
type Repository interface {
	// ChangeTeam moves the team from version to its next for a member of it,
	// holding the team's row until the transaction ends, as ChangeTeam does.
	ChangeTeam(ctx context.Context, teamID, callerID, version int64, at time.Time) (int64, error)
	GetTeamWorkspace(ctx context.Context, userID, teamID, teamWorkspaceID int64) (teammodel.TeamWorkspace, error)
	SaveGitSync(ctx context.Context, row teammodel.TeamWorkspaceGitSync) error
	DeleteGitSync(ctx context.Context, teamWorkspaceID int64) (bool, error)
	SharedTexts(ctx context.Context, teamWorkspaceID, workspaceID int64) (teammodel.SharedTexts, error)
	SaveTeamWorkspaceTexts(ctx context.Context, teamWorkspaceID int64, mission, note string, at time.Time) error
	Record(ctx context.Context, act teammodel.TeamManagementActivity) error
}

// Transaction runs fn over a store whose reads and writes are one
// transaction: all of them are kept, or none.
func (r *Repo) Transaction(ctx context.Context, fn func(Repository) error) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&Repo{db: func(context.Context) *gorm.DB { return tx }, deps: r.deps})
	})
}

// ChangeTeam is ChangeTeam over the store's connection.
func (r *Repo) ChangeTeam(ctx context.Context, teamID, callerID, version int64, at time.Time) (int64, error) {
	return ChangeTeam(r.conn(ctx), teamID, callerID, version, at)
}

// Record writes the activity of a change.
func (r *Repo) Record(ctx context.Context, act teammodel.TeamManagementActivity) error {
	return Record(r.conn(ctx), act)
}

// change runs fn in a transaction whose hooks may queue work with
// addon.AfterCommit: it runs once the transaction commits, never if it rolls
// back.
func (r *Repo) change(ctx context.Context, fn func(tx *gorm.DB) error) error {
	ctx, done := addon.WithAfterCommit(ctx)
	err := r.conn(ctx).Transaction(fn)
	done(err)
	return err
}

// changeTries is how many times changeAgain runs a change that ends in a
// deadlock, and busyTries one that finds a row busy. A busy row is waited
// for in between, and an agent writing to a linked task can be in the way
// several times running.
const (
	changeTries = 3
	busyTries   = 20
)

// ErrWorkspaceBusy is a share change that found the workspace or a linked
// task busy every time.
const ErrWorkspaceBusy err = "the workspace stayed busy"

// A share may wait for the team, but never for a workspace or task
// while holding the team. Emptying an account takes those locks first.
// On contention roll back, wait on the busy rows alone, then recheck.
func (r *Repo) changeAgain(ctx context.Context, workspaceID, userID int64, fn func(tx *gorm.DB) error) error {
	deadlocks, busy := 0, 0
	for {
		err := r.change(ctx, fn)
		var pg interface{ SQLState() string }
		if !errors.As(err, &pg) {
			return err
		}
		switch pg.SQLState() {
		case "40P01":
			if deadlocks++; deadlocks == changeTries {
				return err
			}
		case "55P03":
			if busy++; busy == busyTries {
				return ErrWorkspaceBusy
			}
			wait := func(db *gorm.DB) error {
				return lockShareWorkspace(db, workspaceID, userID, "")
			}
			var tasks interface{ WaitForTasks(*gorm.DB) error }
			if errors.As(err, &tasks) {
				wait = tasks.WaitForTasks
			}
			if err := wait(r.conn(ctx)); err != nil {
				return err
			}
		default:
			return err
		}
	}
}

func lockShareWorkspace(tx *gorm.DB, workspaceID, userID int64, options string) error {
	var ids []int64
	return tx.Model(&Workspace{}).Clauses(clause.Locking{Strength: "UPDATE", Options: options}).
		Where("id = ? AND user_id = ?", workspaceID, userID).Pluck("id", &ids).Error
}

// workspaceRow is a server workspace, as the team rows' reads join it.
type workspaceRow struct{}

func (workspaceRow) TableName() string { return "workspaces" }

// memoryRow is when a server memory of a workspace was last written.
type memoryRow struct {
	WorkspaceID int64
	UpdatedAt   time.Time
}

func (memoryRow) TableName() string { return "memories" }

// PanoDoc is a server Pano doc as a team lists it: every column but its
// markdown.
type PanoDoc struct {
	ID                   int64
	CreatedAt            time.Time
	UpdatedAt            time.Time
	UserID               int64
	Title                string
	Excerpt              string
	SizeBytes            int
	CreatedByWorkspaceID int64
	UpdatedByWorkspaceID int64
	TTLDays              int
	ExpiresAt            time.Time
	Color                uint8
	ChecklistDone        int
	ChecklistTotal       int
	Version              int64
}

func (PanoDoc) TableName() string { return "pano_docs" }

// panoDocExists is addon.ErrNotFound unless the user owns the doc and it
// has not expired by now.
func panoDocExists(tx *gorm.DB, userID, docID int64, now time.Time) error {
	var n int64
	if err := tx.Model(&PanoDoc{}).Where("id = ? AND user_id = ? AND expires_at > ?", docID, userID, now).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return addon.ErrNotFound
	}
	return nil
}

// failedGitSyncAccounts are the accounts with a sync in m whose last push
// failed.
func failedGitSyncAccounts(db *gorm.DB, m any) ([]int64, error) {
	ids := []int64{}
	err := db.Model(m).Where("last_error <> ?", "").Distinct().Order("user_id").Pluck("user_id", &ids).Error
	return ids, err
}

// hasFailedGitSync is whether the account has a sync in m whose last push
// failed.
func hasFailedGitSync(db *gorm.DB, m any, userID int64) (bool, error) {
	var ids []int64
	if err := db.Model(m).Where("user_id = ? AND last_error <> ?", userID, "").Limit(1).Pluck("id", &ids).Error; err != nil {
		return false, err
	}
	return len(ids) > 0, nil
}

type err string

func (e err) Error() string { return string(e) }
