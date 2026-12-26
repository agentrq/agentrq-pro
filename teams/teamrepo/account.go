// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// ownThings are the activities of what a member shared or connected of their
// own: each names a workspace, a doc or a repository of theirs.
var ownThings = []string{
	teammodel.TeamActivityWorkspaceShared, teammodel.TeamActivityWorkspaceUnshared, teammodel.TeamActivityShareChanged,
	teammodel.TeamActivityPanoShared, teammodel.TeamActivityPanoUnshared, teammodel.TeamActivityTeamWorkspaceGitSync,
}

// eraseAddress erases an address that was an account's until until: the
// invitations to it until then go, and the team log no longer names it. A
// later one is to whoever has the address now.
func eraseAddress(tx *gorm.DB, email string, until time.Time) error {
	email = strings.ToLower(email)
	if err := tx.Model(&teammodel.TeamManagementActivity{}).Where("target_email = ? AND created_at <= ?", email, until).UpdateColumn("target_email", nil).Error; err != nil {
		return err
	}
	return tx.Where("email = ? AND created_at <= ?", email, until).Delete(&teammodel.TeamInvitation{}).Error
}

// lockDeleted holds the rows of a deleted account's tasks, then of its
// teams, before the server deletes its first workspace, whose add-ons' hooks
// lock what the tasks work on: every other change locks a task, then its
// team, then the rest, and one the other way round would deadlock with it. A
// workspace deleted by an account that stays locks nothing here, nor one of
// an account deleted before Teams noted it.
func lockDeleted(tx *gorm.DB, userID int64) error {
	var deleted int64
	if err := tx.Model(&teammodel.DeletedAccount{}).Where("user_id = ?", userID).Count(&deleted).Error; err != nil || deleted == 0 {
		return err
	}
	var tasks, teams []int64
	if err := tx.Table("tasks").Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).Order("id").Pluck("id", &tasks).Error; err != nil {
		return err
	}
	if err := tx.Model(&teammodel.TeamMember{}).Where("user_id = ?", userID).Order("team_id").Pluck("team_id", &teams).Error; err != nil {
		return err
	}
	for _, id := range teams {
		if err := LockTeam(tx, id); err != nil && !errors.Is(err, addon.ErrNotFound) {
			return err
		}
	}
	return nil
}

// AccountTeams are the teams a deleted account left: Ended are those it was
// the last member of, deleted with it.
type AccountTeams struct {
	Left, Ended []int64
}

// DeleteAccount deletes what Teams keeps on a deleted account, in tx: its
// memberships and all it shared, chose, connected and sent. A team it was
// the last member of goes, with its log; in the log of any other, what it
// did stays under an id that names nobody, without its own workspaces, docs
// and repositories. Run again, it finds nothing. at is when it runs, which
// may be long after the account was deleted.
func (r *Repo) DeleteAccount(tx *gorm.DB, userID int64, at time.Time) (AccountTeams, error) {
	var out AccountTeams
	var in []teammodel.TeamMember
	// By team, so two accounts deleted at once lock their teams in one order.
	if err := tx.Where("user_id = ?", userID).Order("team_id").Find(&in).Error; err != nil {
		return out, err
	}
	for _, m := range in {
		left, ended, err := r.removeDeleted(tx, m, at)
		if err != nil {
			return AccountTeams{}, err
		}
		if ended {
			out.Ended = append(out.Ended, m.TeamID)
		} else if left {
			out.Left = append(out.Left, m.TeamID)
		}
	}
	// Only now: a member leaving is told of their shares.
	return out, deleteAccountRows(tx, userID, at)
}

// removeDeleted takes a deleted account out of a team, and deletes the team
// when nobody is left in it. A member somebody removed
// meanwhile, or whose team is gone, left it before.
func (r *Repo) removeDeleted(tx *gorm.DB, m teammodel.TeamMember, at time.Time) (left, ended bool, err error) {
	// Its lock orders this with every other change to the team's members.
	bumped := bumpTeam(tx, m.TeamID, at)
	if bumped != nil && !errors.Is(bumped, addon.ErrNotFound) {
		return false, false, bumped
	}
	res := tx.Where("id = ?", m.ID).Delete(&teammodel.TeamMember{})
	if res.Error != nil || res.RowsAffected == 0 || bumped != nil {
		return false, false, res.Error
	}
	if err := r.deps.MemberLeaving(tx, m.TeamID, m.UserID, m.UserID, at); err != nil {
		return false, false, err
	}
	var others int64
	if err := tx.Model(&teammodel.TeamMember{}).Where("team_id = ?", m.TeamID).Count(&others).Error; err != nil {
		return false, false, err
	}
	// No id can be made while Teams is off: the activity takes that of the
	// membership it ends.
	act := teammodel.TeamManagementActivity{ID: m.ID, TeamID: m.TeamID, ActorUserID: m.UserID, Action: teammodel.TeamActivityMemberLeft, CreatedAt: at}
	if others > 0 {
		return true, false, Record(tx, act)
	}
	files, err := r.deleteTeamRows(tx, m.TeamID, act)
	if err != nil {
		return false, false, err
	}
	return true, true, forgetFiles(tx, files, at)
}

// forgetFiles notes the files no row names any more, for DeletedFiles.
func forgetFiles(tx *gorm.DB, files []string, at time.Time) error {
	if len(files) == 0 {
		return nil
	}
	rows := make([]teammodel.DeletedFile, len(files))
	for i, f := range files {
		rows[i] = teammodel.DeletedFile{StorageID: f, CreatedAt: at}
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 500).Error
}

// noteDeleted keeps that the account was deleted at at, unless it is noted
// already.
func noteDeleted(tx *gorm.DB, userID int64, at time.Time) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&teammodel.DeletedAccount{UserID: userID, DeletedAt: at}).Error
}

// deleteAccountRows deletes the rows that name a deleted account, whichever
// team they are of. The team log's stay, by its id alone, save those of its
// own things and those of the teams it deleted, which nobody can read. at is
// as DeleteAccount's.
func deleteAccountRows(tx *gorm.DB, userID int64, at time.Time) error {
	log := func() *gorm.DB { return tx.Model(&teammodel.TeamManagementActivity{}) }
	// One deleted before Teams noted it is noted now, so that a later run
	// spares what was sent to the address since.
	if err := noteDeleted(tx, userID, at); err != nil {
		return err
	}
	var noted teammodel.DeletedAccount
	if err := tx.Where("user_id = ?", userID).Take(&noted).Error; err != nil {
		return err
	}
	// The addresses it answered its invitations at, until it was deleted.
	var answered []string
	if err := log().Where("actor_user_id = ? AND target_email IS NOT NULL AND action IN ?", userID,
		[]string{teammodel.TeamActivityInvitationAccepted, teammodel.TeamActivityInvitationDeclined}).Distinct().Pluck("target_email", &answered).Error; err != nil {
		return err
	}
	for _, email := range answered {
		if err := eraseAddress(tx, email, noted.DeletedAt); err != nil {
			return err
		}
	}
	deleted := log().Select("team_id").Where("action = ? AND actor_user_id = ?", teammodel.TeamActivityTeamDeleted, userID)
	for _, d := range []struct {
		of    any
		where string
		args  []any
	}{
		{&teammodel.WorkspaceShare{}, "user_id = ?", []any{userID}},
		{&teammodel.PanoDocShare{}, "user_id = ?", []any{userID}},
		{&teammodel.TeamSkillChoice{}, "user_id = ?", []any{userID}},
		{&teammodel.TeamWorkspaceGitSync{}, "user_id = ?", []any{userID}},
		{&teammodel.MemoryExclusion{}, "user_id = ? OR excluded_user_id = ?", []any{userID, userID}},
		{&teammodel.TeamInvitation{}, "invited_by = ? OR accepted_by = ?", []any{userID, userID}},
		{&teammodel.TeamManagementActivity{}, "actor_user_id = ? AND action IN ?", []any{userID, ownThings}},
		{&teammodel.TeamManagementActivity{}, "team_id IN (?)", []any{deleted}},
	} {
		if err := tx.Where(d.where, d.args...).Delete(d.of).Error; err != nil {
			return err
		}
	}
	return nil
}

// DeletedFiles are the team skills' files to delete, whose rows went with an
// account. One the server has still to move into the add-on's store waits for
// that: deleted before, it would come back with no row to name it.
func (r *Repo) DeletedFiles(ctx context.Context) ([]string, error) {
	db := r.conn(ctx)
	q := db.Model(&teammodel.DeletedFile{})
	if db.Migrator().HasTable("team_skill_file_moves") {
		q = q.Where("storage_id NOT IN (SELECT storage_id FROM team_skill_file_moves)")
	}
	var files []string
	err := q.Order("storage_id").Pluck("storage_id", &files).Error
	return files, err
}

// FileDeleted forgets a file of DeletedFiles, once it is deleted.
func (r *Repo) FileDeleted(ctx context.Context, storageID string) error {
	return r.conn(ctx).Where("storage_id = ?", storageID).Delete(&teammodel.DeletedFile{}).Error
}
