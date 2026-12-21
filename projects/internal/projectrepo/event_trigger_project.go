// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addons/teams"
)

// Event triggers into a team's project: AgentRQ keeps them, as rows of its
// event_triggers whose target_kind is "project" and target_id the
// project's; when the event fires, the add-on creates an issue in the
// project, as the trigger's owner. The rules (NOTES.md):
//
//   - A trigger into a project rests on the project and on its owner being in
//     the project's team. A project delete, a team delete and the owner
//     leaving delete it, in their transaction: AgentRQ's own sweep never
//     does. One saved while its project went is deleted when it next fires.
//   - Archiving keeps them, as it keeps the project's other parts; firing
//     skips an archived project.

// CheckTrigger refuses a trigger into a project unless its owner is in the
// project's team (ErrNotFound) and the project is not archived
// (ErrProjectArchived). AgentRQ saves it after, in a change of its own: one
// whose project goes meanwhile is deleted when it fires.
func (r *repository) CheckTrigger(ctx context.Context, userID, projectID int64) error {
	db := r.conn(ctx)
	p, err := coredb.First[projectmodel.Project](db.Select("id, team_id, status").Where("id = ?", projectID))
	if err != nil {
		return err
	}
	if _, err := teams.Member(db, p.TeamID, userID); err != nil {
		return err
	}
	if p.Status == projectmodel.ProjectStatusArchived {
		return ErrProjectArchived
	}
	return nil
}

// projectTriggers selects the triggers into the projects, a slice or a
// subquery of their ids.
func projectTriggers(tx *gorm.DB, projects any) *gorm.DB {
	return tx.Where("target_kind = ? AND target_id IN (?)", coremodel.TriggerKind, projects)
}

// DeleteTrigger deletes a trigger into a project, by its id.
func (r *repository) DeleteTrigger(ctx context.Context, triggerID int64) error {
	return r.conn(ctx).Where("id = ? AND target_kind = ?", triggerID, coremodel.TriggerKind).Delete(&coremodel.EventTrigger{}).Error
}

// deleteProjectTriggers deletes the triggers into a project, as it goes.
func deleteProjectTriggers(tx *gorm.DB, projectID int64) error {
	return projectTriggers(tx, []int64{projectID}).Delete(&coremodel.EventTrigger{}).Error
}

// deleteTeamProjectTriggers deletes the triggers into a team's projects:
// every member's when userID is 0 (the team goes), else that member's (they
// leave or are removed).
func deleteTeamProjectTriggers(tx *gorm.DB, teamID, userID int64) error {
	q := projectTriggers(tx, tx.Model(&projectmodel.Project{}).Select("id").Where("team_id = ?", teamID))
	if userID != 0 {
		q = q.Where("user_id = ?", userID)
	}
	return q.Delete(&coremodel.EventTrigger{}).Error
}

// CreateTriggeredIssue creates an issue as CreateIssue does, in the team
// whose project iss.ProjectID is: ErrNotFound when there is no such project
// or its creator is not in the team, ErrProjectArchived when it is archived.
func (r *repository) CreateTriggeredIssue(ctx context.Context, iss projectmodel.Issue, maxIssues int64) (IssueRow, error) {
	p, err := coredb.First[projectmodel.Project](r.conn(ctx).Select("id, team_id").Where("id = ?", iss.ProjectID))
	if err != nil {
		return IssueRow{}, err
	}
	iss.TeamID = p.TeamID
	return r.CreateIssue(ctx, iss, maxIssues)
}

// ListEventIssues is the issues an event's triggers created, newest first,
// in the teams userID is in.
func (r *repository) ListEventIssues(ctx context.Context, userID, eventID int64) ([]IssueRow, error) {
	rows := []IssueRow{}
	db := r.conn(ctx)
	err := issueRows(db).
		Where("addon_projects_issues.team_id IN (?)", teamsOf(db, userID)).
		Where("addon_projects_issues.trigger_id <> 0 AND addon_projects_issues.trigger_id = ?", eventID).
		Order("addon_projects_issues.created_at DESC, addon_projects_issues.id DESC").Find(&rows).Error
	return rows, err
}
