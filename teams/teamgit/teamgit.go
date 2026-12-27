// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teamgit is a team workspace's own git sync, as its team's members
// set it: where its skills are pushed, with the connection of the member
// who saved it. The pushes are teamparts' GitSync.
package teamgit

import (
	"context"
	"errors"
	"time"

	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

// Controller reads and changes a team workspace's git sync for a member of
// its team; addon.ErrNotFound for anyone else, and a change from a version
// another change replaced is a *teamentity.TeamVersionError.
type Controller interface {
	GetTeamGitSync(ctx context.Context, req teamentity.TeamGitSyncRequest) (*teamentity.TeamGitSync, error)
	// SaveTeamGitSync is a member setting the team workspace's target,
	// pushed with their own connection from now on, and queues its first
	// push.
	SaveTeamGitSync(ctx context.Context, req teamentity.SaveTeamGitSyncRequest) (*teamentity.TeamGitSync, error)
	// DeleteTeamGitSync stops it, and answers the team's next version.
	DeleteTeamGitSync(ctx context.Context, req teamentity.TeamGitSyncRequest) (int64, error)
}

// Store is what a team workspace's git sync reads and changes: teamrepo's.
type Store interface {
	Transaction(ctx context.Context, fn func(teamrepo.Repository) error) error
	// GetTeamWorkspace is addon.ErrNotFound unless the user is in the team
	// and the team workspace is the team's.
	GetTeamWorkspace(ctx context.Context, userID, teamID, teamWorkspaceID int64) (teammodel.TeamWorkspace, error)
	GetGitSync(ctx context.Context, teamWorkspaceID int64) (*teammodel.TeamWorkspaceGitSync, error)
}

// Params is what the controller is made of; the functions are the
// addon.Host's of the same names.
type Params struct {
	Store           Store
	NextID          func() int64
	GitTarget       func(provider, repo, branch string) (string, string, error)
	GitRepositories func(ctx context.Context, userID int64) []addon.GitRepository
	GitSyncChanged  func(ctx context.Context, userID int64)
	Count           func(ctx context.Context, c addon.Count)
}

type controller struct{ p Params }

// New is the controller over p.
func New(p Params) Controller { return &controller{p: p} }

func (c *controller) GetTeamGitSync(ctx context.Context, req teamentity.TeamGitSyncRequest) (*teamentity.TeamGitSync, error) {
	if _, err := c.p.Store.GetTeamWorkspace(ctx, req.UserID, req.TeamID, req.TeamWorkspaceID); err != nil {
		return nil, err
	}
	row, err := c.p.Store.GetGitSync(ctx, req.TeamWorkspaceID)
	if err != nil {
		return nil, err
	}
	out := &teamentity.TeamGitSync{}
	if row != nil {
		out = teammapper.FromTeamGitSyncModelToEntity(*row)
	}
	// A member pushes with their own connection, so the list is theirs.
	if req.Repositories {
		out.Repositories = c.p.GitRepositories(ctx, req.UserID)
	}
	return out, nil
}

func (c *controller) SaveTeamGitSync(ctx context.Context, req teamentity.SaveTeamGitSyncRequest) (*teamentity.TeamGitSync, error) {
	repo, branch, err := c.p.GitTarget(req.Provider, req.Repo, req.Branch)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	row := teammapper.FromSaveTeamGitSyncEntityToModel(req, c.p.NextID(), repo, branch, now)
	act := teammodel.TeamManagementActivity{ID: c.p.NextID(), CreatedAt: now}
	var next int64
	err = c.p.Store.Transaction(ctx, func(tx teamrepo.Repository) error {
		var err error
		if next, err = tx.ChangeTeam(ctx, row.TeamID, row.UserID, req.Version, now); err != nil {
			return err
		}
		tw, err := tx.GetTeamWorkspace(ctx, row.UserID, row.TeamID, row.TeamWorkspaceID)
		if err != nil {
			return err
		}
		if err := tx.SaveGitSync(ctx, row); err != nil {
			return err
		}
		return tx.Record(ctx, teammapper.ToTeamGitSyncActivityModel(act, row.TeamID, row.UserID, tw.Name, row.Provider, row.Repo, row.Branch))
	})
	if err != nil {
		return nil, changeErr(err)
	}
	auditedFor(ctx, teamentity.AuditTeamWorkspaceGitSyncSave, req.UserID).Str("team_id", monoflake.ID(req.TeamID).String()).
		Str("team_workspace_id", monoflake.ID(req.TeamWorkspaceID).String()).Str("provider", row.Provider).Msg("team git sync set")
	c.p.Count(ctx, addon.Count{Action: teamentity.CountTeamGitSyncSave, UserID: req.UserID, Actor: "human"})
	c.p.GitSyncChanged(ctx, req.UserID)
	out := teammapper.FromTeamGitSyncModelToEntity(row)
	out.Version = next
	return out, nil
}

func (c *controller) DeleteTeamGitSync(ctx context.Context, req teamentity.TeamGitSyncRequest) (int64, error) {
	act := teammodel.TeamManagementActivity{ID: c.p.NextID(), CreatedAt: time.Now()}
	var next int64
	err := c.p.Store.Transaction(ctx, func(tx teamrepo.Repository) error {
		var err error
		if next, err = tx.ChangeTeam(ctx, req.TeamID, req.UserID, req.Version, act.CreatedAt); err != nil {
			return err
		}
		tw, err := tx.GetTeamWorkspace(ctx, req.UserID, req.TeamID, req.TeamWorkspaceID)
		if err != nil {
			return err
		}
		found, err := tx.DeleteGitSync(ctx, req.TeamWorkspaceID)
		if err != nil {
			return err
		}
		if !found {
			return addon.ErrNotFound
		}
		return tx.Record(ctx, teammapper.ToTeamGitSyncActivityModel(act, req.TeamID, req.UserID, tw.Name, "", "", ""))
	})
	if err != nil {
		return next, changeErr(err)
	}
	auditedFor(ctx, teamentity.AuditTeamWorkspaceGitSyncDelete, req.UserID).Str("team_id", monoflake.ID(req.TeamID).String()).
		Str("team_workspace_id", monoflake.ID(req.TeamWorkspaceID).String()).Msg("team git sync removed")
	return next, nil
}

// changeErr is a change refused on the team's version answered as the team
// routes answer it, with the version it is at.
func changeErr(err error) error {
	var vc *teamrepo.TeamVersionConflict
	if errors.As(err, &vc) {
		return &teamentity.TeamVersionError{Version: vc.Current}
	}
	return err
}

// auditedFor starts the audit line of a, by userID when the request's audit
// client names no one.
func auditedFor(ctx context.Context, a audit.Action, userID int64) *zerolog.Event {
	if c, ok := audit.ClientFromContext(ctx); ok && c.UserID != "" {
		return audit.SuccessFromContext(ctx, a)
	}
	return audit.SuccessFromContext(ctx, a).Str("user_id", monoflake.ID(userID).String())
}
