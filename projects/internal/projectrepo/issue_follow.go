// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq/backend/addon"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// An issue follows its tasks (NOTES.md): its status, current
// task, worker and agent are worked out from the tasks whose issue_id names
// it, in the transaction that changed one of them. The lock order is one
// everywhere: task rows, then the project row, then issue rows.

// TouchedIssues collects the issues a repository call changed on the way:
// a clean-up unlinking tasks, a task moved off its issue. A transaction
// publishes no event, so the controller that put it on the context sends
// each issue's change once the call has succeeded.
type TouchedIssues struct {
	mu  sync.Mutex
	ids map[int64]struct{}
}

type touchedIssuesKey struct{}

// WithTouchedIssues is ctx collecting the issues the repository calls made
// with it change.
func WithTouchedIssues(ctx context.Context) (context.Context, *TouchedIssues) {
	t := &TouchedIssues{ids: map[int64]struct{}{}}
	return context.WithValue(ctx, touchedIssuesKey{}, t), t
}

// IDs are the issues touched, in order; none for a nil collector.
func (t *TouchedIssues) IDs() []int64 {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]int64, 0, len(t.ids))
	for id := range t.ids {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// TouchIssue puts the issue in the context's collector, if it has one.
func TouchIssue(ctx context.Context, id int64) {
	t, ok := ctx.Value(touchedIssuesKey{}).(*TouchedIssues)
	if !ok {
		return
	}
	t.mu.Lock()
	t.ids[id] = struct{}{}
	t.mu.Unlock()
}

// issueActor is who an issue's change is put down to: a member, and the
// workspace and agent when an agent made it.
type issueActor struct {
	UserID      int64
	WorkspaceID int64
	AgentID     int64
	At          time.Time
}

// issueTask is a task working on an issue, its Status as taskStatus reads it.
type issueTask struct {
	ID        int64
	UserID    int64
	Status    string
	UpdatedAt time.Time
}

// lockIssue holds the issue's row until the transaction ends.
func lockIssue(tx *gorm.DB, issueID int64) (projectmodel.Issue, error) {
	return coredb.First[projectmodel.Issue](tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", issueID))
}

// lockedTask is a task whose row a change holds, with its status, and the
// issue it works on.
type lockedTask struct {
	ID      int64
	IssueID int64
	Status  string `gorm:"-"`
}

// lockTasks holds the rows of the tasks q selects, in id order, and returns
// their ids and issues: a task on none is left out. A task's row guards its
// row in addon_projects_issue_tasks: every change to that takes it first.
func lockTasks(tx, q *gorm.DB) ([]lockedTask, error) {
	var held []coremodel.Task
	q.Statement.AddClauseIfNotExists(clause.Locking{Strength: "UPDATE"})
	if err := q.Select("id, status").Order("id").Find(&held).Error; err != nil || len(held) == 0 {
		return nil, err
	}
	ids := make([]int64, len(held))
	statuses := make(map[int64]string, len(held))
	for i, t := range held {
		ids[i], statuses[t.ID] = t.ID, t.Status
	}
	var rows []lockedTask
	err := tx.Model(&projectmodel.IssueTask{}).Select("task_id AS id, issue_id").Where("task_id IN ?", ids).Order("task_id").Scan(&rows).Error
	for i := range rows {
		rows[i].Status = statuses[rows[i].ID]
	}
	return rows, err
}

// tasksOnIssues selects the ids of the tasks working on the issues, a
// slice or a subquery of their ids, for a subquery.
func tasksOnIssues(tx *gorm.DB, issues any) *gorm.DB {
	return tx.Model(&projectmodel.IssueTask{}).Select("task_id").Where("issue_id IN (?)", issues)
}

// tasksOn selects the tasks working on the issues, a slice or a subquery
// of their ids.
func tasksOn(tx *gorm.DB, issues any) *gorm.DB {
	return tx.Model(&coremodel.Task{}).Where("id IN (?)", tasksOnIssues(tx, issues))
}

// dropIssueTasks takes the tasks, whose rows the change holds, off their
// issues.
func dropIssueTasks(tx *gorm.DB, taskIDs any) error {
	return tx.Where("task_id IN (?)", taskIDs).Delete(&projectmodel.IssueTask{}).Error
}

// taskStatus is a task's status, a paused schedule's still cron: nobody
// works on either now.
const taskStatus = "CASE WHEN tasks.status = 'paused' AND COALESCE(tasks.cron_schedule, '') <> '' THEN 'cron' ELSE tasks.status END"

// issueTasks are the tasks working on the issue.
func issueTasks(tx *gorm.DB, issueID int64) ([]issueTask, error) {
	rows := []issueTask{}
	err := tx.Model(&coremodel.Task{}).Select("tasks.id, tasks.user_id, "+taskStatus+" AS status, tasks.updated_at").
		Joins("JOIN addon_projects_issue_tasks ON addon_projects_issue_tasks.task_id = tasks.id").
		Where("addon_projects_issue_tasks.issue_id = ?", issueID).Scan(&rows).Error
	return rows, err
}

// currentIssueTask is the task an issue follows: the open one, else the
// most recent; of two, the one changed last.
func currentIssueTask(ts []issueTask) (issueTask, bool) {
	var cur issueTask
	found := false
	for _, t := range ts {
		if !found || laterIssueTask(t, cur) {
			cur, found = t, true
		}
	}
	return cur, found
}

func laterIssueTask(a, b issueTask) bool {
	if ao, bo := projectmodel.OpenTaskStatus(a.Status), projectmodel.OpenTaskStatus(b.Status); ao != bo {
		return ao
	}
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	return a.ID > b.ID
}

// setIssueStatus puts the columns of a move to status to in set, with when
// it started and completed; false when it is the status the issue has.
func setIssueStatus(set map[string]any, iss projectmodel.Issue, to projectmodel.IssueStatus, at time.Time) bool {
	if to == iss.Status || to == projectmodel.IssueStatusUnknown {
		return false
	}
	set["status"] = to
	if to == projectmodel.IssueStatusOngoing && iss.StartedAt == nil {
		set["started_at"] = at
	}
	switch {
	case to == projectmodel.IssueStatusCompleted:
		set["completed_at"] = at
	case iss.CompletedAt != nil:
		set["completed_at"] = (*time.Time)(nil)
	}
	return true
}

// writeIssueActivity adds a row to the issue's history.
func writeIssueActivity(tx *gorm.DB, iss projectmodel.Issue, who issueActor, action projectmodel.IssueAction, from, to int64) error {
	return tx.Create(&projectmodel.IssueActivity{
		TeamID: iss.TeamID, IssueID: iss.ID, ActorUserID: who.UserID, ByWorkspaceID: who.WorkspaceID, AgentID: who.AgentID,
		Action: action, FromValue: from, ToValue: to, CreatedAt: who.At,
	}).Error
}

// updateIssue writes set on the issue, its version one up, and puts it in
// the context's collector.
func updateIssue(tx *gorm.DB, issueID int64, set map[string]any, at time.Time) error {
	set["version"], set["updated_at"] = gorm.Expr("version + 1"), at
	if err := tx.Model(&projectmodel.Issue{}).Where("id = ?", issueID).Updates(set).Error; err != nil {
		return err
	}
	TouchIssue(tx.Statement.Context, issueID)
	return nil
}

// statusOfTasks is the status the issue's tasks ts give it between them,
// with the completed ones that expired; unknown with none left.
func statusOfTasks(iss projectmodel.Issue, ts []issueTask) projectmodel.IssueStatus {
	if len(ts) == 0 {
		return projectmodel.IssueStatusUnknown
	}
	statuses := make([]string, len(ts), len(ts)+1)
	for i, t := range ts {
		statuses[i] = t.Status
	}
	if iss.ExpiredTasks > 0 {
		statuses = append(statuses, "completed")
	}
	return projectmodel.IssueStatusOfTasks(statuses)
}

// followTasks works the locked issue out from its tasks: status from them
// all, current task, worker and agent from the current one; its agent is the
// one that moved it last (changed is the task that did now). A status set by
// hand holds until the tasks' own is another. With no task left, the issue keeps
// its status, worker and agent, and only loses its current task. A status
// that moves is written to its history.
func followTasks(tx *gorm.DB, iss projectmodel.Issue, who issueActor, changed int64) error {
	ts, err := issueTasks(tx, iss.ID)
	if err != nil {
		return err
	}
	set := map[string]any{}
	cur, ok := currentIssueTask(ts)
	moved := false
	if !ok {
		if iss.TaskID != 0 {
			set["task_id"] = int64(0)
		}
		if iss.HeldOverStatus != projectmodel.IssueStatusUnknown {
			set["held_over_status"] = projectmodel.IssueStatusUnknown
		}
	} else {
		if cur.ID != iss.TaskID {
			set["task_id"] = cur.ID
		}
		if cur.UserID != iss.WorkerUserID {
			set["worker_user_id"] = cur.UserID
		}
		agent := iss.AgentID
		if who.AgentID != 0 && changed == cur.ID {
			agent = who.AgentID
		} else if cur.ID != iss.TaskID {
			if agent, err = lastAgent(tx, cur.ID); err != nil {
				return err
			}
		}
		if agent != iss.AgentID {
			set["agent_id"] = agent
		}
		if to := statusOfTasks(iss, ts); to != projectmodel.IssueStatusUnknown && to != iss.HeldOverStatus {
			moved = setIssueStatus(set, iss, to, who.At)
			if iss.HeldOverStatus != projectmodel.IssueStatusUnknown {
				set["held_over_status"] = projectmodel.IssueStatusUnknown
			}
		}
	}
	if len(set) == 0 {
		return nil
	}
	if err := updateIssue(tx, iss.ID, set, who.At); err != nil {
		return err
	}
	if !moved {
		return nil
	}
	return writeIssueActivity(tx, iss, who, projectmodel.IssueActionStatusChanged, int64(iss.Status), int64(set["status"].(projectmodel.IssueStatus)))
}

// lastAgent is the agent that last moved the task, 0 for none.
func lastAgent(tx *gorm.DB, taskID int64) (int64, error) {
	var ids []int64
	err := tx.Model(&coremodel.TaskStateTransition{}).Where("task_id = ? AND agent_id <> 0", taskID).Order("id DESC").Limit(1).Pluck("agent_id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	return ids[0], nil
}

// pausedOrBack is whether the task's move, which AgentRQ just recorded, is of
// one not begun into a pause, or of one out of it.
func pausedOrBack(tx *gorm.DB, t addon.Task) (bool, error) {
	was := []coremodel.TaskState{coremodel.TaskStatePaused}
	switch t.Status {
	case "notstarted", "cron":
	case "paused":
		was = append(was, coremodel.TaskStateNotStarted, coremodel.TaskStateCron)
	default:
		return false, nil
	}
	var from []coremodel.TaskState
	err := tx.Model(&coremodel.TaskStateTransition{}).Where("task_id = ?", t.ID).Order("id DESC").Limit(1).Pluck("from_state", &from).Error
	return len(from) == 1 && slices.Contains(was, from[0]), err
}

// followTaskChange works the task's issue out again after the task, whose
// row AgentRQ holds, changed, put down to its owner and, when an agent made
// the change, the agent. A task working on no issue costs one read by its
// primary key.
func (h hooks) followTaskChange(tx *gorm.DB, t addon.Task) error {
	on, err := coredb.First[projectmodel.IssueTask](tx.Where("task_id = ?", t.ID))
	if errors.Is(err, coredb.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// Paused before it began, or started again, a task says the same of its
	// issue. Many are at once, in their own order: no issue is locked for
	// them, as issues are locked in id order. One of somebody who left is also
	// paused as it is reopened, and that its issue follows.
	if same, err := pausedOrBack(tx, t); err != nil || same {
		return err
	}
	iss, err := lockIssue(tx, on.IssueID)
	if errors.Is(err, coredb.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	c := h.caller(tx.Statement.Context)
	who := issueActor{UserID: t.UserID, WorkspaceID: c.WorkspaceID, AgentID: c.AgentID, At: time.Now().UTC()}
	return followTasks(tx, iss, who, t.ID)
}

// unlinkTasks takes the tasks q selects off their issues: their rows first,
// then each issue's, which records the unlink and works the issue out
// again. It returns the issues, in order.
func unlinkTasks(tx *gorm.DB, q *gorm.DB, who issueActor) ([]int64, error) {
	// Correlated, so each task reads its own link by its key rather than
	// every task's link being listed.
	rows, err := lockTasks(tx, q.Where("EXISTS (SELECT 1 FROM addon_projects_issue_tasks WHERE addon_projects_issue_tasks.task_id = tasks.id)"))
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	byIssue := map[int64][]int64{}
	completed := map[int64]int64{}
	taskIDs := make([]int64, len(rows))
	for i, t := range rows {
		taskIDs[i] = t.ID
		byIssue[t.IssueID] = append(byIssue[t.IssueID], t.ID)
		if projectmodel.IssueStatusOfTask(t.Status) == projectmodel.IssueStatusCompleted {
			completed[t.IssueID]++
		}
	}
	if err := dropIssueTasks(tx, taskIDs); err != nil {
		return nil, err
	}
	issues := make([]int64, 0, len(byIssue))
	for id := range byIssue {
		issues = append(issues, id)
	}
	slices.Sort(issues)
	for _, id := range issues {
		iss, err := lockIssue(tx, id)
		if errors.Is(err, coredb.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if limit.IsExpiring(tx.Statement.Context) {
			if err := leaveExpired(tx, iss, completed[id]); err != nil {
				return nil, err
			}
			continue
		}
		for _, taskID := range byIssue[id] {
			if err := writeIssueActivity(tx, iss, who, projectmodel.IssueActionTaskUnlinked, taskID, 0); err != nil {
				return nil, err
			}
		}
		if err := followTasks(tx, iss, who, 0); err != nil {
			return nil, err
		}
		TouchIssue(tx.Statement.Context, id)
	}
	return issues, nil
}

// leaveExpired points the locked issue, whose finished task expired, at the
// latest one left, or none, and counts the completed ones that did. Nobody
// did anything: its status, worker, history and time stay. With no task left,
// its status stands over none.
func leaveExpired(tx *gorm.DB, iss projectmodel.Issue, completed int64) error {
	ts, err := issueTasks(tx, iss.ID)
	if err != nil {
		return err
	}
	// Its open page lists the task.
	TouchIssue(tx.Statement.Context, iss.ID)
	cur, _ := currentIssueTask(ts)
	set := map[string]any{}
	if cur.ID != iss.TaskID {
		set["task_id"] = cur.ID
	}
	if completed != 0 {
		set["expired_tasks"] = iss.ExpiredTasks + completed
	}
	if len(ts) == 0 && iss.HeldOverStatus != projectmodel.IssueStatusUnknown {
		set["held_over_status"] = projectmodel.IssueStatusUnknown
	}
	if len(set) == 0 {
		return nil
	}
	return updateIssue(tx, iss.ID, set, iss.UpdatedAt)
}

// teamIssues selects the ids of a team's issues, for a subquery.
func teamIssues(tx *gorm.DB, teamID int64) *gorm.DB {
	return tx.Model(&projectmodel.Issue{}).Select("id").Where("team_id = ?", teamID)
}

// workspaceAndForks selects a workspace's id and its forks', for a subquery.
func workspaceAndForks(tx *gorm.DB, workspaceID int64) *gorm.DB {
	return tx.Model(&coremodel.Workspace{}).Select("id").Where("id = ? OR fork_of_id = ?", workspaceID, workspaceID)
}

// busyTasks lets Teams wait for just these linked tasks after rolling
// back the share, without holding the team or workspace while it waits.
type busyTasks struct {
	error
	workspaceID, teamID int64
}

func (b busyTasks) Unwrap() error { return b.error }

func (b busyTasks) WaitForTasks(db *gorm.DB) error {
	var ids []int64
	return workspaceIssueTasks(db, b.workspaceID, b.teamID).Clauses(clause.Locking{Strength: "UPDATE"}).
		Order("id").Pluck("id", &ids).Error
}

func workspaceIssueTasks(tx *gorm.DB, workspaceID, teamID int64) *gorm.DB {
	q := tx.Model(&coremodel.Task{}).Where("workspace_id IN (?)", workspaceAndForks(tx, workspaceID))
	if teamID != 0 {
		q = q.Where("id IN (?)", tasksOnIssues(tx, teamIssues(tx, teamID)))
	}
	return q
}

// unlinkWorkspaceTasks takes the tasks of a workspace and its forks off
// the issues of a team, or of every team when teamID is 0.
func unlinkWorkspaceTasks(tx *gorm.DB, workspaceID, teamID int64, who issueActor) error {
	q := workspaceIssueTasks(tx, workspaceID, teamID)
	if teamID != 0 {
		q = q.Clauses(clause.Locking{Strength: "UPDATE", Options: "NOWAIT"})
	}
	_, err := unlinkTasks(tx, q, who)
	var pg interface{ SQLState() string }
	if teamID != 0 && errors.As(err, &pg) && pg.SQLState() == "55P03" {
		return busyTasks{err, workspaceID, teamID}
	}
	return err
}

// taskStaysOnIssue reports whether a workspace is still working on the
// issue's project: it, or its parent for a fork, is on the project.
func taskStaysOnIssue(tx *gorm.DB, issueID, workspaceID int64) (bool, error) {
	ws, err := coredb.First[coremodel.Workspace](tx.Select("id, fork_of_id").Where("id = ?", workspaceID))
	if err != nil {
		return false, err
	}
	if ws.ForkOfID != 0 {
		workspaceID = ws.ForkOfID
	}
	var n int64
	err = tx.Model(&projectmodel.ProjectWorkspace{}).
		Where("workspace_id = ? AND project_id IN (?)", workspaceID, tx.Model(&projectmodel.Issue{}).Select("project_id").Where("id = ?", issueID)).
		Count(&n).Error
	return n > 0, err
}

// leaveIssueOnMove takes a moved task, its row held, off its issue when its
// new workspace is not on the issue's project.
func leaveIssueOnMove(tx *gorm.DB, t addon.Task) error {
	on, err := coredb.First[projectmodel.IssueTask](tx.Where("task_id = ?", t.ID))
	if errors.Is(err, coredb.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	stays, err := taskStaysOnIssue(tx, on.IssueID, t.WorkspaceID)
	if err != nil || stays {
		return err
	}
	_, err = unlinkTasks(tx, tx.Model(&coremodel.Task{}).Where("id = ?", t.ID), issueActor{UserID: t.UserID, At: t.UpdatedAt})
	return err
}

// TaskIssue is the issue the task works on, 0 for none.
func (r *repository) TaskIssue(ctx context.Context, taskID int64) (int64, error) {
	var ids []int64
	err := r.conn(ctx).Model(&projectmodel.IssueTask{}).Where("task_id = ?", taskID).Limit(1).Pluck("issue_id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	return ids[0], nil
}
