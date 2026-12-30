// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq/backend/addon"
)

// DataStore is what the exports of a team and of an account read, and their
// imports write.
type DataStore struct {
	db func(context.Context) *gorm.DB
}

// NewDataStore is the store over AgentRQ's database, db.
func NewDataStore(db func(ctx context.Context) *gorm.DB) *DataStore { return &DataStore{db} }

// In is the store in tx, a transaction of the server's, with its context: for
// what the server calls in it.
func (r *DataStore) In(tx *gorm.DB) (context.Context, *DataStore) {
	return tx.Statement.Context, &DataStore{func(context.Context) *gorm.DB { return tx }}
}

func (r *DataStore) conn(ctx context.Context) *gorm.DB { return r.db(ctx).WithContext(ctx) }

// steps runs each until one fails.
func steps(all ...func() error) error {
	for _, step := range all {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// TeamRows are the team's projects with all in them but the issues, in the
// order the pages show them. Whoever reads them has to be in the team, which
// the caller asks.
func (r *DataStore) TeamRows(ctx context.Context, teamID int64) (projectmodel.TeamRows, error) {
	var out projectmodel.TeamRows
	of := func(order string) *gorm.DB { return r.conn(ctx).Where("team_id = ?", teamID).Order(order) }
	err := steps(
		func() error { return of("team_id").Find(&out.Keys).Error },
		func() error { return of("sort_order, id").Find(&out.Projects).Error },
		func() error { return of("sort_order, id").Find(&out.Milestones).Error },
		func() error { return of("sort_order, id").Find(&out.Links).Error },
		func() error { return of("id").Find(&out.Workspaces).Error },
	)
	return out, err
}

// IssueRows are the team's next issues after the number after, limit at most,
// with all on them: none is the end. The caller asks as for TeamRows.
func (r *DataStore) IssueRows(ctx context.Context, teamID, after int64, limit int) (projectmodel.TeamRows, error) {
	var out projectmodel.TeamRows
	if err := r.conn(ctx).Where("team_id = ? AND number > ?", teamID, after).Order("number").Limit(limit).Find(&out.Issues).Error; err != nil || len(out.Issues) == 0 {
		return out, err
	}
	ids := make([]int64, len(out.Issues))
	for i := range out.Issues {
		ids[i] = out.Issues[i].ID
	}
	on := func(order string) *gorm.DB { return r.conn(ctx).Where("issue_id IN ?", ids).Order(order) }
	err := steps(
		func() error { return on("id").Find(&out.IssueLinks).Error },
		func() error { return on("created_at, issue_id, blocker_id").Find(&out.Blockers).Error },
		func() error { return on("id").Find(&out.Activities).Error },
		func() error {
			return r.conn(ctx).Model(&projectmodel.IssueTask{}).
				Select("addon_projects_issue_tasks.task_id, addon_projects_issue_tasks.issue_id, addon_projects_issue_tasks.created_at, tasks.user_id, tasks.workspace_id, tasks.status").
				Joins("JOIN tasks ON tasks.id = addon_projects_issue_tasks.task_id").
				Where("addon_projects_issue_tasks.issue_id IN ?", ids).
				Order("addon_projects_issue_tasks.created_at, addon_projects_issue_tasks.task_id").Scan(&out.Tasks).Error
		},
	)
	return out, err
}

// AccountProjects are the projects of the teams the account is in, the oldest
// first.
func (r *DataStore) AccountProjects(ctx context.Context, accountID int64) ([]projectmodel.Project, error) {
	var out []projectmodel.Project
	return out, r.conn(ctx).Select("id, name").Where("team_id IN (?)", teamsOf(r.conn(ctx), accountID)).Order("id").Find(&out).Error
}

// ImportedProjects are what projects of a file are here, by their ids there:
// those that came in with a file of a team the account is in. One in two teams
// is the first's.
func (r *DataStore) ImportedProjects(ctx context.Context, accountID int64, fileIDs []int64) (map[int64]projectmodel.Project, error) {
	var rows []struct {
		FileID, ID int64
		Name       string
	}
	db := r.conn(ctx)
	err := db.Model(&projectmodel.ImportedRow{}).
		Select("addon_projects_imported_rows.file_id, addon_projects_projects.id, addon_projects_projects.name").
		Joins("JOIN addon_projects_projects ON addon_projects_projects.id = addon_projects_imported_rows.row_id").
		Where("addon_projects_imported_rows.team_id IN (?) AND addon_projects_imported_rows.file_id IN ?", teamsOf(db, accountID), fileIDs).
		Order("addon_projects_projects.id DESC").Scan(&rows).Error
	out := make(map[int64]projectmodel.Project, len(rows))
	for _, row := range rows {
		out[row.FileID] = projectmodel.Project{ID: row.ID, Name: row.Name}
	}
	return out, err
}

// ImportedPeople are the names of those among ids who came with an import.
func (r *DataStore) ImportedPeople(ctx context.Context, ids []int64) (map[int64]string, error) {
	var rows []projectmodel.ImportedPerson
	if err := r.conn(ctx).Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[int64]string, len(rows))
	for _, p := range rows {
		out[p.ID] = p.Name
	}
	return out, nil
}

// LockImportTeam holds the projects and issue numbers of the team an import
// adds to, in the order every change takes them, until the transaction ends.
// Teams' own part of the import, which goes first, holds the team already.
func (r *DataStore) LockImportTeam(ctx context.Context, teamID int64) error {
	hold := func(m any, key string) error {
		var ids []int64
		return r.conn(ctx).Model(m).Clauses(clause.Locking{Strength: "UPDATE"}).Where("team_id = ?", teamID).Order(key).Pluck(key, &ids).Error
	}
	return steps(
		func() error { return hold(&projectmodel.Project{}, "id") },
		func() error { return hold(&projectmodel.TeamKey{}, "team_id") },
	)
}

// ImportState is what the team has that an import adds to, and what the account
// has for it.
func (r *DataStore) ImportState(ctx context.Context, accountID, teamID int64) (projectmodel.ImportState, error) {
	out := projectmodel.ImportState{Rows: map[int64]int64{}, Parents: map[int64]int64{}, Names: map[int64]string{}, Worked: map[int64]bool{}}
	in := func() *gorm.DB { return r.conn(ctx).Where("team_id = ?", teamID) }
	var keys []projectmodel.TeamKey
	var rows []projectmodel.ImportedRow
	var workspaces []coremodel.Workspace
	var worked []int64
	err := steps(
		func() error { return in().Find(&keys).Error },
		func() error { return in().Find(&rows).Error },
		func() error { return in().Select("id, team_id, name, status").Find(&out.Projects).Error },
		func() error {
			return in().Select("id, team_id, number, project_id, parent_id").Find(&out.Issues).Error
		},
		func() error { return in().Select("project_id, key_hash").Find(&out.Links).Error },
		func() error { return in().Select("project_id, workspace_id").Find(&out.Workspaces).Error },
		func() error { return in().Select("id, project_id").Find(&out.Milestones).Error },
		func() error { return in().Order("id").Find(&out.People).Error },
		func() error { return in().Select("issue_id, key_hash").Find(&out.IssueLinks).Error },
		func() error {
			return r.conn(ctx).Select("id, name, fork_of_id").Where("user_id = ?", accountID).Find(&workspaces).Error
		},
		func() error {
			db := r.conn(ctx)
			return db.Model(&projectmodel.IssueTask{}).Where("task_id IN (?)", db.Model(&coremodel.Task{}).Select("id").Where("user_id = ?", accountID)).Pluck("task_id", &worked).Error
		},
	)
	for _, k := range keys { // one, the team's
		out.Key = k
	}
	for _, row := range rows {
		out.Rows[row.FileID] = row.RowID
	}
	for _, w := range workspaces {
		out.Names[w.ID] = w.Name
		out.Parents[w.ID] = w.ID
		if w.ForkOfID != 0 {
			out.Parents[w.ID] = w.ForkOfID
		}
	}
	for _, id := range worked {
		out.Worked[id] = true
	}
	return out, err
}

// taskBatch is how many ids one statement names: SQLite takes at most 32766
// values in one.
const taskBatch = 10_000

// OwnTasks are the account's own tasks among ids; one that is not the
// account's is left out. With hold they stay as they are until the transaction
// ends. A task's row is taken before its team's, which the import has by now, so
// one that somebody is changing is not waited for: that is limit.ErrMeanwhile,
// and the import runs again.
func (r *DataStore) OwnTasks(ctx context.Context, accountID int64, ids []int64, hold bool) (map[int64]projectmodel.TaskOnIssue, error) {
	out := make(map[int64]projectmodel.TaskOnIssue, len(ids))
	for len(ids) > 0 {
		some := ids[:min(len(ids), taskBatch)]
		ids = ids[len(some):]
		var rows []projectmodel.TaskOnIssue
		q := r.conn(ctx)
		if hold {
			q = q.Clauses(clause.Locking{Strength: "UPDATE", Options: "NOWAIT"})
		}
		var busy interface{ SQLState() string }
		if err := q.Model(&coremodel.Task{}).Select("id, user_id, workspace_id, "+taskStatus+" AS status, updated_at").
			Where("user_id = ? AND id IN ?", accountID, some).Order("id").Find(&rows).Error; errors.As(err, &busy) && busy.SQLState() == "55P03" {
			return nil, limit.ErrMeanwhile
		} else if err != nil {
			return nil, err
		}
		for _, t := range rows {
			out[t.ID] = t
		}
	}
	return out, nil
}

// ProjectsWithoutPlace is how many of more projects of the team the account's
// organization has no place for, and why.
func (r *DataStore) ProjectsWithoutPlace(ctx context.Context, accountID, teamID int64, more int) (int, string, error) {
	short, no, err := r.places(ctx, accountID, teamID, more)
	if err != nil || no == nil {
		return 0, "", err
	}
	return int(short), no.Message, nil
}

// places asks for more places for projects of the team, holding everybody in
// it, as takePlace does.
func (r *DataStore) places(ctx context.Context, accountID, teamID int64, more int) (int64, *addon.Refusal, error) {
	var members []int64
	if err := teams.Members(r.conn(ctx)).Select("user_id").Where("team_id = ?", teamID).Pluck("user_id", &members).Error; err != nil {
		return 0, nil, err
	}
	return limit.Short(r.conn(ctx), accountID, Projects, int64(more), members...)
}

// importBatch is how many rows one statement stores.
const importBatch = 500

func store[T any](db *gorm.DB, rows []T) error {
	if len(rows) == 0 {
		return nil
	}
	return db.CreateInBatches(rows, importBatch).Error
}

// AddImport stores what an import brings into the team at at, has the issues
// that were here follow the tasks they get, and takes the
// projects' places in the account's organization: an *addon.Refusal when there
// are not enough, and limit.ErrMeanwhile, which running the import again
// answers, when somebody took one at the same moment.
func (r *DataStore) AddImport(ctx context.Context, accountID, teamID int64, at time.Time, rows projectmodel.TeamRows) error {
	db := r.conn(ctx)
	return steps(
		func() error { return store(db, rows.People) },
		func() error { return store(db, rows.Projects) },
		func() error { return store(db, rows.Milestones) },
		func() error { return store(db, rows.Links) },
		func() error { return store(db, rows.Workspaces) },
		func() error { return store(db, rows.Issues) },
		func() error { return store(db, rows.IssueLinks) },
		func() error { return store(db, rows.Blockers) },
		func() error { return store(db, rows.Activities) },
		func() error { return store(db, rows.IssueTasks) },
		func() error { return connect(db, issueActor{UserID: accountID, At: at}, rows.Connected) },
		func() error { return store(db, rows.Imported) },
		func() error {
			if len(rows.Keys) == 0 {
				return nil
			}
			return db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "team_id"}}, DoUpdates: clause.AssignmentColumns([]string{"issue_key", "last_number"})}).Create(&rows.Keys).Error
		},
		func() error {
			// An archived one takes no place, and is no reason to ask.
			if !slices.ContainsFunc(rows.Projects, func(p projectmodel.Project) bool { return p.Status != projectmodel.ProjectStatusArchived }) {
				return nil
			}
			_, no, err := r.places(ctx, accountID, teamID, 0)
			if err == nil && no != nil {
				return no
			}
			return err
		},
	)
}

// connect has each issue follow the tasks it was just given, of which as many as
// it says were counted as completed ones that are gone. The status it has stays,
// as one set by hand does, until its tasks' own is another.
func connect(tx *gorm.DB, who issueActor, issues map[int64]int64) error {
	for _, id := range slices.Sorted(maps.Keys(issues)) {
		iss, err := lockIssue(tx, id)
		if err != nil {
			return err
		}
		iss.ExpiredTasks = max(iss.ExpiredTasks-issues[id], 0)
		tasks, err := issueTasks(tx, id)
		if err != nil {
			return err
		}
		if own := iss.StatusOfTasks(tasks); own != iss.Status {
			iss.HeldOverStatus = own
		}
		if err := tx.Model(&projectmodel.Issue{}).Where("id = ?", id).UpdateColumns(map[string]any{"expired_tasks": iss.ExpiredTasks, "held_over_status": iss.HeldOverStatus}).Error; err != nil {
			return err
		}
		if err := followTasks(tx, iss, who, 0); err != nil {
			return err
		}
	}
	return nil
}
