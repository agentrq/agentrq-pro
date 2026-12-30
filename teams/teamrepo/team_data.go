// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// In is the store in tx, a transaction of the server's, with its context: for
// what the server calls in it.
func (r *Repo) In(tx *gorm.DB) (context.Context, *Repo) {
	return tx.Statement.Context, &Repo{db: func(context.Context) *gorm.DB { return tx }, deps: r.deps}
}

// all runs each step until one fails.
func all(steps ...func() error) error {
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// TeamRows are the team with what is in it that its file holds, whoever's it
// is: addon.ErrNotFound unless the account is in it.
func (r *Repo) TeamRows(ctx context.Context, teamID, accountID int64, now time.Time) (teammodel.TeamRows, error) {
	out := teammodel.TeamRows{Names: map[int64]string{}}
	of := func() *gorm.DB { return r.conn(ctx).Where("team_id = ?", teamID).Order("id") }
	var named []Workspace
	err := all(
		func() error { _, err := Member(r.conn(ctx), teamID, accountID); return err },
		func() (err error) {
			out.Team, err = first[teammodel.Team](r.conn(ctx).Where("id = ?", teamID))
			return err
		},
		func() error { return of().Find(&out.Members).Error },
		func() error {
			var n int64
			err := r.conn(ctx).Model(&teammodel.TeamInvitation{}).Where("team_id = ? AND expires_at > ? AND "+PendingInvitation, teamID, now).Count(&n).Error
			out.Invitations = int(n)
			return err
		},
		func() error { return of().Find(&out.Workspaces).Error },
		func() error { return of().Find(&out.Shares).Error },
		func() error {
			shared := r.conn(ctx).Model(&teammodel.WorkspaceShare{}).Select("workspace_id").Where("team_id = ?", teamID)
			return r.conn(ctx).Select("id, name").Where("id IN (?) AND archived_at IS NULL", shared).Find(&named).Error
		},
		func() error { return of().Find(&out.Docs).Error },
		func() error {
			in := r.conn(ctx).Model(&teammodel.TeamWorkspace{}).Select("id").Where("team_id = ?", teamID)
			return r.conn(ctx).Where("team_workspace_id IN (?)", in).Order("team_workspace_id, name").Find(&out.Skills).Error
		},
		func() error {
			return r.conn(ctx).Model(&teammodel.TeamWorkspaceGitSync{}).Where("team_id = ?", teamID).Order("id").Pluck("team_workspace_id", &out.GitSyncs).Error
		},
	)
	for _, w := range named {
		out.Names[w.ID] = w.Name
	}
	return out, err
}

// RecordExport stores the record of an export: addon.ErrNotFound when whoever
// asked for it left the team meanwhile.
func (r *Repo) RecordExport(ctx context.Context, act teammodel.TeamManagementActivity) error {
	return r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := Member(tx, act.TeamID, act.ActorUserID); err != nil {
			return err
		}
		return Record(tx, act)
	})
}

// AccountTeams are the teams the account is in, the oldest first.
func (r *Repo) AccountTeams(ctx context.Context, accountID int64) ([]teammodel.Team, error) {
	var out []teammodel.Team
	mine := SelectMembers(r.conn(ctx)).Select("team_id").Where("user_id = ?", accountID)
	return out, r.conn(ctx).Select("id, name").Where("id IN (?)", mine).Order("id").Find(&out).Error
}

// importBatch is how many rows of an import one statement stores.
const importBatch = 500

// KeepImportedWorkspaces stores what an account's workspaces were called in a
// file it imports, as the last file has it.
func (r *Repo) KeepImportedWorkspaces(ctx context.Context, rows []teammodel.ImportedWorkspace) error {
	if len(rows) == 0 {
		return nil
	}
	return r.conn(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}, {Name: "file_workspace_id"}}, DoUpdates: clause.AssignmentColumns([]string{"workspace_id"}),
	}).CreateInBatches(rows, importBatch).Error
}

// LockAccount holds the account's row until the transaction ends, as whoever
// adds it to a team does.
func (r *Repo) LockAccount(ctx context.Context, accountID int64) error {
	return r.deps.LockUser(r.conn(ctx), accountID)
}

// LockImportedTeams holds the teams that came in with the account's earlier
// imports until the transaction ends. An organization's row is held after
// every team's, so it goes before TeamsWithoutPlace.
func (r *Repo) LockImportedTeams(ctx context.Context, accountID int64) error {
	from := r.conn(ctx).Model(&teammodel.ImportedTeam{}).Select("team_id").Where("user_id = ?", accountID)
	var ids []int64
	if err := r.conn(ctx).Model(&teammodel.Team{}).Where("id IN (?)", from).Order("id").Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		// One deleted meanwhile is there for nobody.
		if err := LockTeam(r.conn(ctx), id); err != nil && !errors.Is(err, addon.ErrNotFound) {
			return err
		}
	}
	return nil
}

// AccountState is what the account has that an import goes by.
func (r *Repo) AccountState(ctx context.Context, accountID int64, now time.Time) (teammodel.AccountState, error) {
	out := teammodel.AccountState{Imported: map[int64]int64{}, Left: map[int64]bool{}, Workspaces: map[int64]teammodel.OwnWorkspace{}, Docs: map[int64]string{}, Names: map[int64]string{}}
	db := func() *gorm.DB { return r.conn(ctx) }
	mine := func() *gorm.DB {
		return db().Model(&teammodel.TeamMember{}).Select("team_id").Where("user_id = ?", accountID)
	}
	imported := func() *gorm.DB {
		return db().Model(&teammodel.ImportedTeam{}).Select("team_id").Where("user_id = ? AND team_id IN (?)", accountID, mine())
	}
	var teams []int64
	var from []teammodel.ImportedTeam
	var workspaces []teammodel.OwnWorkspace
	var docs []PanoDoc
	var named []teammodel.Team
	err := all(
		func() error { return mine().Scan(&teams).Error },
		func() error { return db().Where("user_id = ?", accountID).Find(&from).Error },
		func() error {
			return db().Select("id, team_id, name_key").Where("team_id IN (?)", imported()).Find(&out.TeamWorkspaces).Error
		},
		func() error {
			return db().Select("team_id, workspace_id, hide_tasks, hide_memory").Where("team_id IN (?)", imported()).Find(&out.Shares).Error
		},
		func() error {
			return db().Select("team_id, doc_id").Where("team_id IN (?)", imported()).Find(&out.DocShares).Error
		},
		func() error {
			return db().Model(&Workspace{}).Select("id, name, fork_of_id, created_at").Where("user_id = ?", accountID).Scan(&workspaces).Error
		},
		func() error {
			return db().Select("id, title").Where("user_id = ? AND expires_at > ?", accountID, now).Find(&docs).Error
		},
		func() error { return db().Select("id, name").Where("id IN (?)", imported()).Find(&named).Error },
	)
	out.Teams = len(teams)
	for _, t := range from {
		if slices.Contains(teams, t.TeamID) {
			out.Imported[t.FileTeamID] = t.TeamID
		} else {
			out.Left[t.FileTeamID] = true
		}
	}
	for _, w := range workspaces {
		out.Workspaces[w.ID] = w
	}
	for _, d := range docs {
		out.Docs[d.ID] = d.Title
	}
	for _, t := range named {
		out.Names[t.ID] = t.Name
	}
	return out, err
}

// TeamsWithoutPlace is how many of more teams the account's organization has
// no place for, and why.
func (r *Repo) TeamsWithoutPlace(ctx context.Context, accountID int64, more int) (int, string, error) {
	short, no, err := limit.Short(r.conn(ctx), accountID, Teams, int64(more))
	if err != nil || no == nil {
		return 0, "", err
	}
	return int(short), no.Message, nil
}

// AddImportedTeam stores a team at version 1 that an account's import makes,
// with the account as its only member, and which team of the file it is. It is
// an *addon.Refusal when the organization has no place for one more, and
// limit.ErrMeanwhile, which running the import again answers, when somebody
// took one at the same moment.
func (r *Repo) AddImportedTeam(ctx context.Context, team teammodel.Team, first teammodel.TeamMember, from teammodel.ImportedTeam, act teammodel.TeamManagementActivity) error {
	tx := r.conn(ctx)
	team.Version = 1
	act.TeamID, act.ActorUserID, act.Action = team.ID, first.UserID, teammodel.TeamActivityTeamCreated
	return all(
		func() error { return tx.Create(&team).Error },
		func() error { return tx.Create(&first).Error },
		func() error { return tx.Create(&from).Error },
		func() error { return Record(tx, act) },
		func() error {
			_, no, err := limit.Short(tx, first.UserID, Teams, 0)
			if err == nil && no != nil {
				return no
			}
			return err
		},
	)
}

// AddToTeam moves a team the account is in to its next version, whichever it
// is, and holds it until the transaction ends: addon.ErrNotFound when it is
// not in it any more.
func (r *Repo) AddToTeam(ctx context.Context, teamID, accountID int64, at time.Time) error {
	tx := r.conn(ctx)
	if err := bumpTeam(tx, teamID, at); err != nil {
		return err
	}
	_, err := Member(tx, teamID, accountID)
	return err
}

// AddTeamWorkspace stores a new team workspace.
func (r *Repo) AddTeamWorkspace(ctx context.Context, w teammodel.TeamWorkspace, act teammodel.TeamManagementActivity) error {
	tx := r.conn(ctx)
	if err := tx.Create(&w).Error; err != nil {
		return err
	}
	return Record(tx, act)
}

// AddShare stores a new share of an account's own workspace, on the mission
// and the self-learning note of one team at most, as SetWorkspaceShare does.
// The caller holds the team.
func (r *Repo) AddShare(ctx context.Context, s teammodel.WorkspaceShare, act teammodel.TeamManagementActivity) error {
	tx := r.conn(ctx)
	if err := holdOwn(tx, &Workspace{}, s.WorkspaceID, s.UserID); err != nil {
		return err
	}
	if err := oneTeamText(tx, &s, teammodel.WorkspaceShare{}, true); err != nil {
		return err
	}
	if err := tx.Create(&s).Error; err != nil {
		return err
	}
	act.Details = TextDetails(act.Details, s)
	return Record(tx, act)
}

// AddDocShare stores a new share of an account's own Pano doc. The caller
// holds the team.
func (r *Repo) AddDocShare(ctx context.Context, s teammodel.PanoDocShare, act teammodel.TeamManagementActivity) error {
	tx := r.conn(ctx)
	if err := holdOwn(tx, &PanoDoc{}, s.DocID, s.UserID); err != nil {
		return err
	}
	_, err := SharePanoDoc(tx, s, act)
	return err
}
