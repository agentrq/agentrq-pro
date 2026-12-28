// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package upkeep is what Teams does of its own accord: its catch-up at start,
// the count of expired invitations, and what follows an account's deletion.
package upkeep

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

// Starts is what a start reads and records.
type Starts interface {
	LastStart(ctx context.Context) (time.Time, bool, error)
	MarkStart(ctx context.Context, at time.Time) error
	MoveWorkspaceIDs(ctx context.Context, resets []addon.WorkspaceIDReset) error
	SharedWorkspaceOwners(ctx context.Context) ([]int64, error)
}

// Server is what a start reads and tells the server.
type Server struct {
	WorkspaceIDResets func(ctx context.Context, since time.Time) ([]addon.WorkspaceIDReset, error)
	GitSyncChanged    func(ctx context.Context, userID int64)
}

// CatchUp brings the team rows up to what the server did while Teams could
// not hear of it, then records the start, which began at began. Its hooks run
// while Teams is off too, so only a server that ran without Teams linked
// reset a workspace's id without moving its team rows: a start moves them by
// the reset log, since the last start, or the whole log at the first, as
// Teams' tables may be older than its first start; moving a row moved already
// changes nothing. An account's reset id moved in the build
// (accountid.CatchUp). The first start also marks the Git Sync of every
// account with a shared workspace changed, so each push sends what Teams now
// gives it, as a push sends only what changed since the last.
func CatchUp(ctx context.Context, s Starts, server Server, began time.Time) error {
	since, started, err := s.LastStart(ctx)
	if err != nil {
		return fmt.Errorf("read the last start: %w", err)
	}
	resets, err := server.WorkspaceIDResets(ctx, since)
	if err != nil {
		return fmt.Errorf("read the workspace id resets: %w", err)
	}
	if err := s.MoveWorkspaceIDs(ctx, resets); err != nil {
		return fmt.Errorf("move the team rows by the workspace id resets: %w", err)
	}
	if !started {
		owners, err := s.SharedWorkspaceOwners(ctx)
		if err != nil {
			return fmt.Errorf("list the shared workspaces' owners: %w", err)
		}
		for _, uid := range owners {
			server.GitSyncChanged(ctx, uid)
		}
	}
	// Recorded last: a start that fails before it does it all again, and
	// neither step minds that.
	if err := s.MarkStart(ctx, began); err != nil {
		return fmt.Errorf("record the start: %w", err)
	}
	return nil
}

// Invitations counts the invitations that expired since its last count.
type Invitations interface {
	CountExpiredInvitations(ctx context.Context) (int, error)
}

// CountExpired counts the team invitations that expired. An expiry happens to
// no request, so this is its only telemetry; every instance counts, and the
// mark keeps each counted once.
func CountExpired(ctx context.Context, c Invitations) {
	n, err := c.CountExpiredInvitations(ctx)
	if err != nil {
		zlog.Warn().Err(err).Int("counted", n).Msg("team invitation expiry sweep failed")
	}
	// What was marked is marked, failed run or not.
	if n > 0 {
		audit.SuccessFromContext(ctx, teamentity.AuditTeamInvitationExpire).Int("expired", n).Msg("team invitations expired")
	}
}

// Files is the list of the files of teams that went with an account.
type Files interface {
	DeletedFiles(ctx context.Context) ([]string, error)
	FileDeleted(ctx context.Context, storageID string) error
}

// Purge deletes each of those files once, whichever instance does: one gone
// already is deleted. One that fails stays for the next run.
func Purge(ctx context.Context, files Files, remove func(storageID string) error) error {
	ids, err := files.DeletedFiles(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, id := range ids {
		err := remove(id)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			err = files.FileDeleted(ctx, id)
		}
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}

// AccountLeft writes the audit line of each team a deleted account left, or
// was the last member of, whose files purge then deletes.
func AccountLeft(ctx context.Context, userID int64, left, ended []int64, purge func()) {
	trail(ctx, teamentity.AuditTeamLeave, userID, left, "a deleted account left its team")
	trail(ctx, teamentity.AuditTeamDelete, userID, ended, "a deleted account left its team")
	if len(ended) > 0 {
		purge()
	}
}

// AccountEmptied writes the audit line of each team that ended with an emptied
// account, the only one in it, whose files purge then deletes.
func AccountEmptied(ctx context.Context, userID int64, ended []int64, purge func()) {
	trail(ctx, teamentity.AuditTeamDelete, userID, ended, "an emptied account's team ended")
	if len(ended) > 0 {
		purge()
	}
}

// trail writes the audit line of action on each of an account's teams.
func trail(ctx context.Context, action audit.Action, userID int64, teams []int64, message string) {
	for _, id := range teams {
		audit.SuccessFromContext(ctx, action).Str("user_id", monoflake.ID(userID).String()).Str("team_id", monoflake.ID(id).String()).
			Msg(message)
	}
}
