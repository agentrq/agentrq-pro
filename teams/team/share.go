// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package team

import (
	"context"
	"strings"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq-pro/teams/teamview"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
	"github.com/mustafaturan/monoflake"
)

func shareEntity(s teamrepo.WorkspaceShareWithTeam) teamentity.WorkspaceShare {
	return teamentity.WorkspaceShare{
		TeamID: s.TeamID, TeamName: s.TeamName, WorkspaceID: s.WorkspaceID,
		SharedParts: teamentity.SharedParts{
			Tasks: !s.HideTasks, Memory: !s.HideMemory, AutoOptInSkills: !s.ManualTeamSkills,
			TeamMission: !s.OwnMission, TeamSelfLearningNote: !s.OwnSelfLearningNote,
		},
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

// onOff is how an activity's details name a part shared or held back.
func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (c *controller) ListShares(ctx context.Context, userID, workspaceID int64) ([]teamentity.WorkspaceShare, error) {
	if _, err := c.repo.OwnWorkspace(ctx, workspaceID, userID); err != nil {
		return nil, err
	}
	rows, err := c.repo.ListWorkspaceShares(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	out := make([]teamentity.WorkspaceShare, len(rows))
	for i, s := range rows {
		out[i] = shareEntity(s)
	}
	return out, nil
}

// workspaceActivity is a new activity that names the workspace as it was
// called then, which the log keeps after it is renamed or deleted.
func (c *controller) workspaceActivity(ws teamrepo.Workspace) teammodel.TeamManagementActivity {
	act := c.activity()
	act.Details = teamrepo.TeamActivityDetails(map[string]string{"workspaceName": ws.Name})
	return act
}

// ShareWorkspace shares the account's workspace with a team it is in, where
// it shows in the team workspace of its name, created when the team has none, letting the team read the parts given; on a
// workspace already shared, it sets the parts. The repository checks the
// account is in the team, under the team's lock.
func (c *controller) ShareWorkspace(ctx context.Context, ch teamentity.TeamChange, workspaceID int64, parts teamentity.SharedParts) (teamentity.WorkspaceShare, error) {
	ws, err := c.repo.OwnWorkspace(ctx, workspaceID, ch.UserID)
	if err != nil {
		return teamentity.WorkspaceShare{}, err
	}
	if ws.ForkOfID != 0 {
		return teamentity.WorkspaceShare{}, teamErr(teamentity.TeamInvalid, "a fork follows its parent: share the parent workspace instead")
	}
	if ws.ArchivedAt != nil {
		return teamentity.WorkspaceShare{}, teamErr(teamentity.TeamInvalid, "an archived workspace cannot be shared")
	}
	now := c.now()
	// Its id is taken first, so a team workspace created by the share is
	// recorded before the share. One created starts with the sharer's
	// mission and self-learning note, each one its share uses.
	tw := teammodel.TeamWorkspace{
		ID: c.ids.NextID(), CreatedAt: now, UpdatedAt: now, Name: strings.TrimSpace(ws.Name), NameKey: teamview.WorkspaceKey(ws.Name), Version: 1,
		Mission: ws.Description, SelfLearningLoopNote: ws.SelfLearningLoopNote,
	}
	act := c.activity()
	act.Details = teamrepo.TeamActivityDetails(map[string]string{
		"workspaceName": ws.Name, "tasks": onOff(parts.Tasks), "memory": onOff(parts.Memory),
		"autoOptInSkills": onOff(parts.AutoOptInSkills), "teamMission": onOff(parts.TeamMission),
		"teamSelfLearningNote": onOff(parts.TeamSelfLearningNote),
	})
	s, next, err := c.repo.SetWorkspaceShare(ctx, teammodel.WorkspaceShare{
		ID: c.ids.NextID(), TeamID: ch.TeamID, WorkspaceID: workspaceID, UserID: ch.UserID, CreatedAt: now, UpdatedAt: now,
		HideTasks: !parts.Tasks, HideMemory: !parts.Memory, ManualTeamSkills: !parts.AutoOptInSkills,
		OwnMission: !parts.TeamMission, OwnSelfLearningNote: !parts.TeamSelfLearningNote,
		KeepMission: parts.KeepTeamMission, KeepSelfLearningNote: parts.KeepTeamSelfLearningNote,
	}, tw, c.ids.NextID, ch.Version, act)
	if err != nil {
		return teamentity.WorkspaceShare{}, fromRepo(err)
	}
	c.emitShared(ctx, ch.UserID, workspaceID, ch.TeamID)
	out := shareEntity(s)
	out.Version = next
	return out, nil
}

func (c *controller) UnshareWorkspace(ctx context.Context, ch teamentity.TeamChange, workspaceID int64) (int64, error) {
	ws, err := c.repo.OwnWorkspace(ctx, workspaceID, ch.UserID)
	if err != nil {
		return 0, err
	}
	var next int64
	err = c.keeping(ctx, teamrepo.SkillsLeaving{TeamID: ch.TeamID, WorkspaceID: workspaceID}, func(keep Keep) ([]string, error) {
		var err error
		next, err = c.repo.DeleteWorkspaceShare(ctx, workspaceID, ch.TeamID, ch.UserID, ch.Version, c.workspaceActivity(ws), keep)
		return nil, err
	})
	return next, err
}

func (c *controller) CanReadTasksInTeam(ctx context.Context, userID, teamID, workspaceID int64) (bool, error) {
	return c.repo.CanReadTasksInTeam(ctx, userID, teamID, workspaceID)
}

func (c *controller) ListTeamWorkspaces(ctx context.Context, userID, teamID int64) ([]teamentity.TeamWorkspace, error) {
	if err := c.member(ctx, userID, teamID); err != nil {
		return nil, err
	}
	rows, err := c.repo.ListTeamWorkspaces(ctx, teamID)
	if err != nil {
		return nil, err
	}
	owners := make([]people.Person, len(rows))
	for i := range rows {
		owners[i] = people.Person{ID: rows[i].UserID, Name: &rows[i].OwnerName, Picture: &rows[i].OwnerPicture}
	}
	if err := c.users.Name(ctx, owners); err != nil {
		return nil, err
	}
	out := make([]teamentity.TeamWorkspace, len(rows))
	for i, w := range rows {
		out[i] = teamentity.TeamWorkspace{
			ID: w.ID, Name: w.Name, ForkOfID: w.ForkOfID, TeamWorkspaceID: w.TeamWorkspaceID, SharedName: w.SharedName,
			OwnerID: w.UserID, OwnerName: w.OwnerName, OwnerPicture: w.OwnerPicture,
			Tasks: !w.HideTasks,
		}
	}
	return out, nil
}

// GetTeamWorkspaceTexts is a team workspace's mission and self-learning
// note, for a member of its team.
func (c *controller) GetTeamWorkspaceTexts(ctx context.Context, userID, teamID, teamWorkspaceID int64) (teamentity.TeamWorkspaceTexts, error) {
	tw, err := c.repo.GetTeamWorkspace(ctx, userID, teamID, teamWorkspaceID)
	if err != nil {
		return teamentity.TeamWorkspaceTexts{}, err
	}
	return teammapper.FromTeamWorkspaceModelToTextsEntity(tw), nil
}

// SetTeamWorkspaceTexts sets a team workspace's mission and self-learning
// note, which the agents of the workspaces shared into it get in place of
// their own; or copies both from a member's workspace shared into it.
func (c *controller) SetTeamWorkspaceTexts(ctx context.Context, ch teamentity.TeamChange, rq teamentity.SetTeamWorkspaceTexts) (teamentity.TeamWorkspaceTexts, error) {
	actID, at := c.ids.NextID(), c.now()
	var out teamentity.TeamWorkspaceTexts
	err := c.repo.Transaction(ctx, func(tx teamrepo.Repository) error {
		next, err := tx.ChangeTeam(ctx, ch.TeamID, ch.UserID, ch.Version, at)
		if err != nil {
			return err
		}
		tw, err := tx.GetTeamWorkspace(ctx, ch.UserID, ch.TeamID, rq.TeamWorkspaceID)
		if err != nil {
			return err
		}
		out = teammapper.FromTeamWorkspaceModelToTextsEntity(tw)
		mission, note := rq.Mission, rq.SelfLearningLoopNote
		if rq.FromWorkspaceID != 0 {
			if mission, note, err = copiedTexts(ctx, tx, ch.UserID, rq, out); err != nil {
				return err
			}
		}
		out.Mission, out.SelfLearningLoopNote, out.UpdatedAt, out.Version = mission, note, at, next
		if err := tx.SaveTeamWorkspaceTexts(ctx, rq.TeamWorkspaceID, mission, note, at); err != nil {
			return err
		}
		return tx.Record(ctx, teammapper.ToTeamWorkspaceTextsActivityModel(actID, at, ch.TeamID, ch.UserID, out.Name))
	})
	if err != nil {
		return teamentity.TeamWorkspaceTexts{}, fromRepo(err)
	}
	audit.SuccessFromContext(ctx, teamentity.AuditTeamWorkspaceUpdate).Str("team_id", monoflake.ID(ch.TeamID).String()).
		Str("team_workspace_id", monoflake.ID(rq.TeamWorkspaceID).String()).Msg("team workspace texts changed")
	c.emit(ctx, teamentity.CountTeamWorkspaceTextsSave, ch.UserID, 0)
	return out, nil
}

// copiedTexts are the mission and note a member copies into a team workspace
// from one shared into it. From a teammate's only a text its share uses is
// copied, the team's staying as it is otherwise: one kept for its own agent
// is the teammate's alone, and a teammate's keeping both has nothing to copy.
func copiedTexts(ctx context.Context, tx teamrepo.Repository, userID int64, rq teamentity.SetTeamWorkspaceTexts, now teamentity.TeamWorkspaceTexts) (string, string, error) {
	row, err := tx.SharedTexts(ctx, rq.TeamWorkspaceID, rq.FromWorkspaceID)
	if err != nil {
		return "", "", err
	}
	from := teammapper.FromSharedTextsModelToEntity(row)
	mine := from.OwnerID == userID
	if !mine && from.OwnMission && from.OwnSelfLearningNote {
		return "", "", addon.ErrNotFound
	}
	mission, note := now.Mission, now.SelfLearningLoopNote
	if mine || !from.OwnMission {
		mission = from.Mission
	}
	if mine || !from.OwnSelfLearningNote {
		note = from.SelfLearningLoopNote
	}
	return mission, note, nil
}

// emitShared tells of a workspace shared with a team, as an add-on tells of
// it with Host.Emit: the event consumer, hooks and add-ons take
// workspace.shared.
func (c *controller) emitShared(ctx context.Context, userID, workspaceID, teamID int64) {
	if c.emitEvent == nil {
		return
	}
	_ = c.emitEvent(ctx, addon.Event{
		Type: "workspace.shared", WorkspaceID: workspaceID, UserID: userID,
		Resource: "team", ResourceID: teamID, Actor: "human", Origin: "api",
	})
}
