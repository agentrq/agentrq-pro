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

	"github.com/agentrq/agentrq-pro/internal/people"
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
// invitations to it until then go, with the count of its emails, and the team
// log no longer names it. A later one is to whoever has the address now.
func eraseAddress(tx *gorm.DB, email string, until time.Time) error {
	// Kept folded, and before that in lower case.
	emails := []string{people.FoldEmail(email), people.LowerEmail(email)}
	if err := tx.Model(&teammodel.TeamManagementActivity{}).Where("target_email IN ? AND created_at <= ?", emails, until).UpdateColumn("target_email", nil).Error; err != nil {
		return err
	}
	if err := tx.Where("email_hash IN ? AND since <= ?", []string{hashEmail(emails[0]), hashEmail(emails[1])}, until).Delete(&teammodel.InvitationEmails{}).Error; err != nil {
		return err
	}
	if err := tx.Model(&teammodel.ImportedMember{}).Where("email IN ? AND created_at <= ?", emails, until).Updates(forgotten()).Error; err != nil {
		return err
	}
	return tx.Where("email IN ? AND created_at <= ?", emails, until).Delete(&teammodel.TeamInvitation{}).Error
}

// lockDeleted holds the rows of a deleted account's tasks, then of its
// teams, before the server deletes its first workspace, whose add-ons' hooks
// lock what the tasks work on: every other change locks a task, then its
// team, then the rest (a share change never waits for a task: changeAgain),
// and one the other way round would deadlock with it. A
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

// AccountTeams are the teams a deleted or emptied account left: Ended are
// those it was the last member of, deleted with it.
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
	var in []teammodel.TeamMember
	if err := tx.Where("user_id = ?", userID).Order("team_id").Find(&in).Error; err != nil {
		return AccountTeams{}, err
	}
	out, err := r.leaveTeams(tx, in, at)
	if err != nil {
		return AccountTeams{}, err
	}
	// Only now: a member leaving is told of their shares.
	return out, deleteAccountRows(tx, userID)
}

// EmptyAccount deletes what Teams keeps of an emptied account's work, in tx,
// and answers the teams it left: those it is alone in, which end as with its
// deletion. In every other it stays a member, with the invitations it sent,
// and only its own things go. Run again, it finds nothing. at is when it runs.
func (r *Repo) EmptyAccount(tx *gorm.DB, userID int64, at time.Time) (AccountTeams, error) {
	alone, err := teamsAlone(tx, userID)
	if err != nil {
		return AccountTeams{}, err
	}
	out, err := r.leaveTeams(tx, alone, at)
	if err != nil {
		return AccountTeams{}, err
	}
	return out, deleteOwnThings(tx, userID)
}

// Freeze takes an account that is closed and kept, out of every team somebody
// else is in, in tx, and takes back what would still let anybody see into it:
// the invitations it sent, and those to a team it stays in, being alone there.
func (r *Repo) Freeze(tx *gorm.DB, userID int64, at time.Time) error {
	var in []teammodel.TeamMember
	if err := tx.Where("user_id = ?", userID).Order("team_id").Find(&in).Error; err != nil {
		return err
	}
	// Held before who else is in them is read: of the last two members closed at
	// once, the second stays, or nobody could open or delete the team.
	for _, m := range in {
		if err := LockTeam(tx, m.TeamID); err != nil && !errors.Is(err, addon.ErrNotFound) {
			return err
		}
	}
	alone, err := teamsAlone(tx, userID)
	if err != nil {
		return err
	}
	var kept []int64
	for _, m := range in {
		if slices.ContainsFunc(alone, func(a teammodel.TeamMember) bool { return a.TeamID == m.TeamID }) {
			kept = append(kept, m.TeamID)
			continue
		}
		if err := bumpTeam(tx, m.TeamID, at); errors.Is(err, addon.ErrNotFound) {
			continue
		} else if err != nil {
			return err
		}
		// No id can be made while Teams is off: the activity takes that of
		// the membership it ends.
		if err := r.unmember(tx, m, userID, &teammodel.TeamManagementActivity{ID: m.ID, CreatedAt: at}); err != nil {
			return err
		}
	}
	return tx.Model(&teammodel.TeamInvitation{}).
		Where("(invited_by = ? OR team_id IN ?) AND accepted_at IS NULL AND revoked_at IS NULL", userID, kept).
		Update("revoked_at", at).Error
}

// teamsAlone are an account's memberships of the teams nobody else is in, by
// team. A deleted account is nobody, though its membership goes later: the
// team then ends with that. It holds no team, as one that stays may be busy:
// somebody who joins meanwhile changes the team's row, which refuses the
// write that would end it, and the server empties the account again.
func teamsAlone(tx *gorm.DB, userID int64) ([]teammodel.TeamMember, error) {
	var in, others []teammodel.TeamMember
	mine := tx.Model(&teammodel.TeamMember{}).Select("team_id").Where("user_id = ?", userID)
	if err := tx.Where("team_id IN (?) AND user_id <> ?", mine, userID).Find(&others).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, len(others))
	for i, m := range others {
		ids[i] = m.UserID
	}
	deleted, err := addon.AccountsDeletedAt(tx, ids)
	if err != nil {
		return nil, err
	}
	shared := map[int64]bool{}
	for _, m := range others {
		if _, gone := deleted[m.UserID]; !gone {
			shared[m.TeamID] = true
		}
	}
	err = tx.Where("user_id = ?", userID).Order("team_id").Find(&in).Error
	return slices.DeleteFunc(in, func(m teammodel.TeamMember) bool { return shared[m.TeamID] }), err
}

// leaveTeams takes an account out of the teams of its memberships in, which
// are by team, so two accounts at once lock their teams in one order.
func (r *Repo) leaveTeams(tx *gorm.DB, in []teammodel.TeamMember, at time.Time) (AccountTeams, error) {
	var out AccountTeams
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
	return out, nil
}

// removeDeleted takes a deleted account, or an emptied one, out of a team, and
// deletes the team when nobody is left in it. A member somebody removed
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
	if err := tx.Model(&teammodel.ImportedMember{}).Where("user_id = ?", userID).Updates(forgotten()).Error; err != nil {
		return err
	}
	if err := tx.Model(&teammodel.ImportedMember{}).Where("matched_user_id = ?", userID).UpdateColumn("matched_user_id", 0).Error; err != nil {
		return err
	}
	return deleteOwnThings(tx, userID)
}

// ownRows are the tables of an account's own things, whichever team they are of.
func ownRows() []any {
	return []any{&teammodel.WorkspaceShare{}, &teammodel.PanoDocShare{}, &teammodel.TeamSkillChoice{}, &teammodel.TeamWorkspaceGitSync{}, &teammodel.MemoryExclusion{}, &teammodel.ImportedWorkspace{}}
}

// deleteOwnThings deletes the rows of an account's own things, whichever team
// they are of: what it shared, chose and connected, the team log's lines that
// name them, and the log of the teams it deleted, which nobody can read.
func deleteOwnThings(tx *gorm.DB, userID int64) error {
	for _, m := range ownRows() {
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
