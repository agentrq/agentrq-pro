// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
)

// A team's issue key is the add-on's, set once by any member: it never
// changes, and no project can be created until it is set.

// ErrIssueKeySet is a team whose issue key is set, to another one.
var ErrIssueKeySet = errors.New("the team's issue key is set and never changes")

// issueKeyOf is the team's issue key, "" while it has none.
func issueKeyOf(tx *gorm.DB, teamID int64) (string, error) {
	k, err := coredb.First[projectmodel.TeamKey](tx.Where("team_id = ?", teamID))
	if errors.Is(err, coredb.ErrNotFound) {
		return "", nil
	}
	return k.IssueKey, err
}

// setIssueKey gives the team key unless it has one, and reports whether it
// did: false when it has key already, which changes nothing;
// ErrIssueKeySet when it has another. The row is written whether or not the
// team's is held: the key is set only where it is "".
func setIssueKey(tx *gorm.DB, teamID int64, key string) (bool, error) {
	res := tx.Exec("INSERT INTO addon_projects_team_keys (team_id, issue_key, last_number) VALUES (?, ?, 0) "+
		"ON CONFLICT (team_id) DO UPDATE SET issue_key = excluded.issue_key WHERE addon_projects_team_keys.issue_key = ''", teamID, key)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected > 0 {
		return true, nil
	}
	has, err := issueKeyOf(tx, teamID)
	if err == nil && has != key {
		err = ErrIssueKeySet
	}
	return false, err
}

// ClaimIssueKey gives the team key unless it has one, as setIssueKey does.
func (r *repository) ClaimIssueKey(ctx context.Context, teamID int64, key string) (bool, error) {
	return setIssueKey(r.conn(ctx), teamID, key)
}

// ReadIssueKey is the team's issue key, "" while it has none, whoever asks.
func (r *repository) ReadIssueKey(ctx context.Context, teamID int64) (string, error) {
	return issueKeyOf(r.conn(ctx), teamID)
}

// GetIssueKey is the team's issue key, "" while it has none, for a member;
// ErrNotFound for anyone else.
func (r *repository) GetIssueKey(ctx context.Context, userID, teamID int64) (string, error) {
	db := r.conn(ctx)
	if _, err := teams.Member(db, teamID, userID); err != nil {
		return "", err
	}
	return issueKeyOf(db, teamID)
}

// SetIssueKey sets the team's issue key as a member, under the team's lock,
// and reports whether it did: false when it has that key already, which
// changes nothing; ErrIssueKeySet when it has another; ErrNotFound unless
// the user is in the team.
func (r *repository) SetIssueKey(ctx context.Context, userID, teamID int64, key string) (bool, error) {
	set := false
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teams.LockTeam(tx, teamID); err != nil {
			return err
		}
		if _, err := teams.Member(tx, teamID, userID); err != nil {
			return err
		}
		var err error
		set, err = setIssueKey(tx, teamID, key)
		return err
	})
	return set, err
}
