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
// workspace deleted by an account that stays locks nothing here.
func lockDeleted(tx *gorm.DB, userID int64) error {
	if deleted, err := addon.AccountsDeletedAt(tx, []int64{userID}); err != nil || len(deleted) == 0 {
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

// DeletedAccounts are those of ids whose account was deleted.
func (r *Repo) DeletedAccounts(ctx context.Context, ids []int64) (map[int64]time.Time, error) {
	return addon.AccountsDeletedAt(r.conn(ctx), ids)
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
	return out, deleteAccountRows(tx, userID)
}

// EmptyAccount deletes what Teams keeps of an emptied account's work, in tx,
// and answers the teams that ended: those it is the only member of, as with
// its deletion. In every other it stays a member, with the invitations it
// sent, and only its own things go. Run again, it finds nothing. at is when
// it runs.
func (r *Repo) EmptyAccount(tx *gorm.DB, userID int64, at time.Time) ([]int64, error) {
	var in []teammodel.TeamMember
	// By team, so two accounts emptied at once lock their teams in one order.
	if err := tx.Where("user_id = ?", userID).Order("team_id").Find(&in).Error; err != nil {
		return nil, err
	}
	var ended []int64
	for _, m := range in {
		// Its lock orders the count with every change to the team's members,
		// and leaves a team that stays at its version.
		if err := LockTeam(tx, m.TeamID); err != nil && !errors.Is(err, addon.ErrNotFound) {
			return nil, err
		}
		var others int64
		if err := tx.Model(&teammodel.TeamMember{}).Where("team_id = ? AND user_id <> ?", m.TeamID, userID).Count(&others).Error; err != nil {
			return nil, err
		}
		if others > 0 {
			continue
		}
		_, end, err := r.removeDeleted(tx, m, at)
		if err != nil {
			return nil, err
		}
		if end {
			ended = append(ended, m.TeamID)
		}
	}
	return ended, deleteOwnThings(tx, userID)
}

// removeDeleted takes a deleted account out of a team, or an emptied one out
// of a team it is alone in, and deletes the team when nobody is left in it. A
// member somebody removed meanwhile, or whose team is gone, left it before.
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

// deleteAccountRows deletes the rows that name a deleted account, whichever
// team they are of. The team log's stay, by its id alone, save those of its
// own things and those of the teams it deleted, which nobody can read.
func deleteAccountRows(tx *gorm.DB, userID int64) error {
	log := func() *gorm.DB { return tx.Model(&teammodel.TeamManagementActivity{}) }
	// An account deleted before Teams heard of it: the address it answered
	// its invitations at.
	var answered []string
	if err := log().Where("actor_user_id = ? AND target_email IS NOT NULL AND action IN ?", userID,
		[]string{teammodel.TeamActivityInvitationAccepted, teammodel.TeamActivityInvitationDeclined}).Distinct().Pluck("target_email", &answered).Error; err != nil {
		return err
	}
	deletedAt, err := addon.AccountsDeletedAt(tx, []int64{userID})
	if err != nil {
		return err
	}
	for _, until := range deletedAt { // one, its own
		for _, email := range answered {
			if err := eraseAddress(tx, email, until); err != nil {
				return err
			}
		}
	}
	for _, d := range []struct {
		of    any
		where string
	}{
		{&teammodel.MemoryExclusion{}, "excluded_user_id = ?"},
		{&teammodel.TeamInvitation{}, "invited_by = ?"},
		{&teammodel.TeamInvitation{}, "accepted_by = ?"},
	} {
		if err := tx.Where(d.where, userID).Delete(d.of).Error; err != nil {
			return err
		}
	}
	return deleteOwnThings(tx, userID)
}

// deleteOwnThings deletes the rows of an account's own things, whichever team
// they are of: what it shared, chose and connected, the team log's lines that
// name them, and the log of the teams it deleted, which nobody can read.
func deleteOwnThings(tx *gorm.DB, userID int64) error {
	for _, m := range []any{&teammodel.WorkspaceShare{}, &teammodel.PanoDocShare{}, &teammodel.TeamSkillChoice{}, &teammodel.TeamWorkspaceGitSync{}, &teammodel.MemoryExclusion{}} {
		if err := tx.Where("user_id = ?", userID).Delete(m).Error; err != nil {
			return err
		}
	}
	if err := tx.Where("actor_user_id = ? AND action IN ?", userID, ownThings).Delete(&teammodel.TeamManagementActivity{}).Error; err != nil {
		return err
	}
	deleted := tx.Model(&teammodel.TeamManagementActivity{}).Select("team_id").Where("action = ? AND actor_user_id = ?", teammodel.TeamActivityTeamDeleted, userID)
	return tx.Where("team_id IN (?)", deleted).Delete(&teammodel.TeamManagementActivity{}).Error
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
