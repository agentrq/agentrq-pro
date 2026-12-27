// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"strings"
	"time"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// TeamWorkspaceTexts is a team workspace's mission and self-learning note
// as a workspace shared into it sees them, and whether its share keeps the
// workspace's own instead (Own*). MissionInUse and SelfLearningLoopNoteInUse
// mark the team workspace whose text the workspace's agent gets.
type TeamWorkspaceTexts struct {
	TeamWorkspaceID           int64
	TeamID                    int64
	TeamName                  string
	Name                      string
	Mission                   string
	SelfLearningLoopNote      string
	OwnMission                bool
	OwnSelfLearningNote       bool
	MissionInUse              bool `gorm:"-"`
	SelfLearningLoopNoteInUse bool `gorm:"-"`
}

// ListWorkspaceTeamTexts is the mission and note of each team workspace a
// workspace is shared into while its owner is in their team and it is not
// archived, oldest team workspace first. Pass a fork's parent: a fork
// follows its parent's shares. The oldest whose share uses the team's text,
// and whose text is not blank, is marked in use, one for the mission and
// one for the note: the rule team skills of the same name follow.
func (r *Repo) ListWorkspaceTeamTexts(ctx context.Context, workspaceID int64) ([]TeamWorkspaceTexts, error) {
	rows := []TeamWorkspaceTexts{}
	err := r.conn(ctx).Table("addon_teams_workspace_shares AS sh").
		Select("tw.id AS team_workspace_id, tw.team_id, addon_teams_teams.name AS team_name, tw.name, "+
			"COALESCE(tw.mission, '') AS mission, COALESCE(tw.self_learning_loop_note, '') AS self_learning_loop_note, "+
			"sh.own_mission, sh.own_self_learning_note").
		Joins("JOIN workspaces AS w ON w.id = sh.workspace_id AND w.archived_at IS NULL").
		Joins("JOIN addon_teams_members AS m ON m.team_id = sh.team_id AND m.user_id = w.user_id").
		Joins("JOIN addon_teams_workspaces AS tw ON tw.id = sh.team_workspace_id").
		Joins("JOIN addon_teams_teams ON addon_teams_teams.id = tw.team_id").
		Where("sh.workspace_id = ?", workspaceID).
		Order("tw.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	mission, note := false, false
	for i := range rows {
		if !mission && !rows[i].OwnMission && strings.TrimSpace(rows[i].Mission) != "" {
			rows[i].MissionInUse, mission = true, true
		}
		if !note && !rows[i].OwnSelfLearningNote && strings.TrimSpace(rows[i].SelfLearningLoopNote) != "" {
			rows[i].SelfLearningLoopNoteInUse, note = true, true
		}
	}
	return rows, nil
}

// GetTeamWorkspace is a team workspace, for a member of its team;
// addon.ErrNotFound for anyone else or a team workspace of another team.
func (r *Repo) GetTeamWorkspace(ctx context.Context, userID, teamID, teamWorkspaceID int64) (teammodel.TeamWorkspace, error) {
	return MemberTeamWorkspace(r.conn(ctx), userID, teamID, teamWorkspaceID)
}

// SaveTeamWorkspaceTexts writes a team workspace's mission and
// self-learning note.
func (r *Repo) SaveTeamWorkspaceTexts(ctx context.Context, teamWorkspaceID int64, mission, note string, at time.Time) error {
	return r.conn(ctx).Model(&teammodel.TeamWorkspace{}).Where("id = ?", teamWorkspaceID).
		Updates(map[string]any{"mission": mission, "self_learning_loop_note": note, "updated_at": at}).Error
}

// SharedTexts is a workspace's texts, its owner and whether its share keeps
// each text for its own agent.
type SharedTexts struct {
	Description          string
	SelfLearningLoopNote string
	UserID               int64
	OwnMission           bool
	OwnSelfLearningNote  bool
}

// SharedTexts are those of a workspace shared into the team workspace while
// its owner is in the team and it is not archived; addon.ErrNotFound
// otherwise.
func (r *Repo) SharedTexts(ctx context.Context, teamWorkspaceID, workspaceID int64) (SharedTexts, error) {
	return first[SharedTexts](r.conn(ctx).Model(&workspaceRow{}).
		Select("COALESCE(workspaces.description, '') AS description, COALESCE(workspaces.self_learning_loop_note, '') AS self_learning_loop_note, "+
			"workspaces.user_id, sh.own_mission, sh.own_self_learning_note").
		Joins("JOIN addon_teams_workspace_shares AS sh ON sh.workspace_id = workspaces.id AND sh.team_workspace_id = ?", teamWorkspaceID).
		Joins("JOIN addon_teams_members AS m ON m.team_id = sh.team_id AND m.user_id = workspaces.user_id").
		Where("workspaces.id = ? AND workspaces.archived_at IS NULL", workspaceID))
}
