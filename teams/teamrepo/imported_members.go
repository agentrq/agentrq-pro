// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teams is the Teams add-on: teams of accounts, their invitations
// and activity, the workspaces and Pano docs their members share with them,
// team workspaces with their skills and Git Sync, and team mode, which reads
// a teammate's shared tasks and memory. It is built from the add-on API
// alone; a server built with it imports it for its init.
package teamrepo

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// invitedYet is whether an invitation of the team to an imported member's
// address is open.
const invitedYet = "EXISTS (SELECT 1 FROM addon_teams_invitations i WHERE i.team_id = addon_teams_imported_members.team_id AND i.email = addon_teams_imported_members.email AND i.expires_at > ? AND " + PendingInvitation + ")"

// waiting are the imported members who have not joined, whose address is still
// kept at now: for so long, and for as long as they can accept an invitation.
func waiting(db *gorm.DB, now time.Time) *gorm.DB {
	return db.Where("user_id = 0 AND email <> '' AND (created_at > ? OR (created_at > ? AND "+invitedYet+"))",
		now.Add(-teammodel.ImportedMemberFor), now.Add(-teammodel.InvitedMemberFor), now)
}

// forgotten is what an imported member's row has when their address goes: how
// much was theirs stays, as whoever comes with a later file gets it.
func forgotten() map[string]any {
	return map[string]any{"user_id": 0, "email": "", "name": ""}
}

// ListImportedMembers are those of a team's file who have not joined, by name.
func (r *Repo) ListImportedMembers(ctx context.Context, teamID int64, now time.Time) ([]teammodel.ImportedMember, error) {
	rows := []teammodel.ImportedMember{}
	return rows, waiting(r.conn(ctx), now).Where("team_id = ?", teamID).Order("name, id").Find(&rows).Error
}

// ImportedMember is who a file of the team says the address is; the zero one
// for nobody.
func (r *Repo) ImportedMember(ctx context.Context, teamID int64, email string, now time.Time) (teammodel.ImportedMember, error) {
	var row teammodel.ImportedMember
	return row, waiting(r.conn(ctx), now).Where("team_id = ? AND email = ?", teamID, people.FoldEmail(email)).Order("id").Limit(1).Find(&row).Error
}

// SaveImportedMembers stores the members an import names, instead of what an
// earlier one said of them, but for those who joined.
func (r *Repo) SaveImportedMembers(ctx context.Context, rows []teammodel.ImportedMember) error {
	if len(rows) == 0 {
		return nil
	}
	return r.conn(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "team_id"}, {Name: "file_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "email", "matched_user_id", "imported_by", "job_id", "issues", "entries", "chosen", "created_at"}),
	}).CreateInBatches(rows, importBatch).Error
}

// importedAs are whom the team's files say an account is that joins with the
// address. Somebody who was in the team before is who they were then too: a file
// that came since may have more for them. Read while their invitation is open.
func importedAs(tx *gorm.DB, teamID, userID int64, email string, now time.Time) (rows []teammodel.ImportedMember, err error) {
	was := tx.Where("user_id = ?", userID)
	return rows, tx.Where("team_id = ?", teamID).Where(waiting(tx, now).Where("email = ?", people.FoldEmail(email)).Or(was)).Order("id").Find(&rows).Error
}

// linkImported has the member, who just joined, be whom the rows say, and
// forgets the address and the name. The caller holds the team.
func (r *Repo) linkImported(tx *gorm.DB, m teammodel.TeamMember, rows []teammodel.ImportedMember, now time.Time) error {
	for _, row := range rows {
		if err := r.deps.MemberLinked(tx, row, m.UserID, now); err != nil {
			return err
		}
		if err := tx.Model(&teammodel.ImportedMember{}).Where("id = ?", row.ID).Updates(map[string]any{"user_id": m.UserID, "email": "", "name": ""}).Error; err != nil {
			return err
		}
	}
	return nil
}

// ForgetImportedMembers erases the names and addresses of those who have not
// joined by now, once they were kept long enough.
func (r *Repo) ForgetImportedMembers(ctx context.Context, now time.Time) error {
	db := r.conn(ctx)
	return db.Model(&teammodel.ImportedMember{}).Where("user_id = 0 AND email <> ''").Not(waiting(db, now)).Updates(forgotten()).Error
}
