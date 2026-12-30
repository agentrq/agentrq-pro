// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/internal/organization"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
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

// HoldTeam holds the team until the transaction ends. An organization's row is
// held after every team's, so it goes before TeamsWithoutPlace.
func (r *Repo) HoldTeam(ctx context.Context, teamID int64) error {
	return LockTeam(r.conn(ctx), teamID)
}

// TeamOfFile is what the team of a file is for the account's organization. One
// that another organization made of it is told of only to whoever is in it.
func (r *Repo) TeamOfFile(ctx context.Context, accountID, fileTeamID int64) (teammodel.TeamOfFile, error) {
	var out teammodel.TeamOfFile
	db := r.conn(ctx)
	var found []teammodel.Team
	var members, colleagues []int64
	err := all(
		func() (err error) {
			out.OrganizationID, err = organization.Of(db, accountID)
			return err
		},
		func() error {
			of := func() *gorm.DB {
				return db.Model(&teammodel.OrganizationTeam{}).Select("team_id").Where("file_team_id = ?", fileTeamID)
			}
			mine := func() *gorm.DB {
				return db.Model(&teammodel.TeamMember{}).Select("team_id").Where("user_id = ?", accountID)
			}
			// Those they are in, their organization's first, before one of it they
			// are not in.
			return db.Select("id, name").Where("id IN (?) OR (id IN (?) AND id IN (?))", of().Where("organization_id = ?", out.OrganizationID), of(), mine()).
				Order(clause.Expr{SQL: "CASE WHEN id IN (?) THEN 0 ELSE 1 END, CASE WHEN id IN (?) THEN 0 ELSE 1 END, id", Vars: []any{mine(), of().Where("organization_id = ?", out.OrganizationID)}}).
				Limit(1).Find(&found).Error
		},
	)
	if err != nil || len(found) == 0 {
		return out, err
	}
	out.TeamID, out.Name = found[0].ID, found[0].Name
	err = all(
		func() error {
			return db.Model(&teammodel.TeamMember{}).Where("team_id = ?", out.TeamID).Order("id").Pluck("user_id", &members).Error
		},
		func() (err error) {
			colleagues, err = organization.Accounts(db, out.OrganizationID)
			return err
		},
	)
	for _, id := range members {
		switch {
		case id == accountID:
			out.Member = true
		case slices.Contains(colleagues, id):
			out.Colleagues = append(out.Colleagues, id)
		}
	}
	return out, err
}

// ImportState is what the account, and the team, have that an import goes by.
func (r *Repo) ImportState(ctx context.Context, accountID, teamID int64, now time.Time) (teammodel.ImportState, error) {
	out := teammodel.ImportState{Workspaces: map[int64]teammodel.OwnWorkspace{}, Files: map[int64]int64{}, Docs: map[int64]string{}, Rows: map[int64]int64{}}
	db := func() *gorm.DB { return r.conn(ctx) }
	var teams int64
	var workspaces []teammodel.OwnWorkspace
	var from []teammodel.ImportedWorkspace
	var docs []PanoDoc
	var rows []teammodel.ImportedRow
	err := all(
		func() error { return db().Where("team_id = ?", teamID).Find(&rows).Error },
		func() error {
			return db().Model(&teammodel.TeamMember{}).Where("user_id = ?", accountID).Count(&teams).Error
		},
		func() error {
			return db().Model(&Workspace{}).Select("id, name, fork_of_id").Where("user_id = ?", accountID).Scan(&workspaces).Error
		},
		func() error { return db().Where("user_id = ?", accountID).Find(&from).Error },
		func() error {
			return db().Select("id, title").Where("user_id = ? AND expires_at > ?", accountID, now).Find(&docs).Error
		},
		func() error {
			return db().Model(&teammodel.TeamMember{}).Where("team_id = ?", teamID).Order("user_id").Pluck("user_id", &out.MemberIDs).Error
		},
		func() error { return db().Where("team_id = ?", teamID).Order("id").Find(&out.Imported).Error },
		func() error {
			return waiting(db().Model(&teammodel.ImportedMember{}), now).Where("team_id = ?", teamID).Pluck("id", &out.Waiting).Error
		},
		func() error {
			of, err := organization.Of(db(), accountID)
			if err == nil {
				out.Colleagues, err = organization.Accounts(db(), of)
			}
			return err
		},
		func() error {
			return db().Select("id, team_id, name_key").Where("team_id = ?", teamID).Find(&out.TeamWorkspaces).Error
		},
		func() error {
			return db().Select("id, team_workspace_id, name").Where("team_workspace_id IN (?)", db().Model(&teammodel.TeamWorkspace{}).Select("id").Where("team_id = ?", teamID)).Find(&out.Skills).Error
		},
		func() error {
			return db().Select("workspace_id, user_id, hide_tasks").Where("team_id = ?", teamID).Find(&out.Shares).Error
		},
		func() error {
			return db().Select("doc_id, user_id").Where("team_id = ?", teamID).Find(&out.DocShares).Error
		},
	)
	out.Teams = int(teams)
	for _, row := range rows {
		out.Rows[row.FileID] = row.RowID
	}
	for _, w := range workspaces {
		out.Workspaces[w.ID] = w
	}
	for _, w := range from {
		if _, there := out.Workspaces[w.WorkspaceID]; there {
			out.Files[w.FileWorkspaceID] = w.WorkspaceID
		}
	}
	for _, d := range docs {
		out.Docs[d.ID] = d.Title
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

// AddImportedTeam stores a team at version 1 that an import makes, with the
// account as its only member, and that it is the file's for the organization,
// instead of one its colleagues are in no more. It is an *addon.Refusal when the
// organization has no place for one more, and another error, which running the
// import again answers, when somebody took one, or imported the same file, at
// the same moment.
func (r *Repo) AddImportedTeam(ctx context.Context, team teammodel.Team, first teammodel.TeamMember, from teammodel.OrganizationTeam, act teammodel.TeamManagementActivity) error {
	tx := r.conn(ctx)
	team.Version = 1
	act.TeamID, act.ActorUserID, act.Action = team.ID, first.UserID, teammodel.TeamActivityTeamCreated
	return all(
		func() error { return tx.Create(&team).Error },
		func() error { return tx.Create(&first).Error },
		func() error {
			was, err := r.TeamOfFile(ctx, first.UserID, from.FileTeamID)
			switch {
			case err != nil:
				return err
			case was.Member || len(was.Colleagues) > 0:
				return limit.ErrMeanwhile
			case was.TeamID == 0:
				return tx.Create(&from).Error
			}
			// Only while it is still the team it was: a colleague may have made
			// theirs the file's at the same moment.
			res := tx.Model(&teammodel.OrganizationTeam{}).Where("organization_id = ? AND file_team_id = ? AND team_id = ?", from.OrganizationID, from.FileTeamID, was.TeamID).
				Updates(map[string]any{"team_id": from.TeamID, "created_at": from.CreatedAt})
			if res.Error == nil && res.RowsAffected == 0 {
				return limit.ErrMeanwhile
			}
			return res.Error
		},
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

// AddTeamWorkspaces stores new team workspaces.
func (r *Repo) AddTeamWorkspaces(ctx context.Context, all []teammodel.TeamWorkspace) error {
	if len(all) == 0 {
		return nil
	}
	return r.conn(ctx).CreateInBatches(all, importBatch).Error
}

// AddImportedRows stores what team workspaces and skills of a file became.
func (r *Repo) AddImportedRows(ctx context.Context, rows []teammodel.ImportedRow) error {
	if len(rows) == 0 {
		return nil
	}
	return r.conn(ctx).CreateInBatches(rows, importBatch).Error
}

// AddTeamSkill stores a new skill of a team workspace with its files, which are
// in the store. The caller holds the team.
func (r *Repo) AddTeamSkill(ctx context.Context, s teammodel.TeamSkill, files []teammodel.TeamSkillFile) error {
	rows := make([]SkillFile, len(files))
	for i, f := range files {
		rows[i] = SkillFile(f)
	}
	row := Skill(s)
	_, err := replaceSkill(r.conn(ctx), &row, rows)
	return err
}

// RecordImport stores the record of an import.
func (r *Repo) RecordImport(ctx context.Context, act teammodel.TeamManagementActivity) error {
	return Record(r.conn(ctx), act)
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
