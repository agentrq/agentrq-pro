// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmodel

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// IssueStatus is an issue's status, stored as its number: the task statuses
// plus backlog. Appended, never renumbered.
type IssueStatus uint8

const (
	IssueStatusUnknown IssueStatus = iota
	IssueStatusBacklog
	IssueStatusNotStarted
	IssueStatusOngoing
	IssueStatusBlocked
	IssueStatusCompleted
	IssueStatusRejected
)

func (s IssueStatus) String() string {
	switch s {
	case IssueStatusBacklog:
		return "backlog"
	case IssueStatusNotStarted:
		return "notstarted"
	case IssueStatusOngoing:
		return "ongoing"
	case IssueStatusBlocked:
		return "blocked"
	case IssueStatusCompleted:
		return "completed"
	case IssueStatusRejected:
		return "rejected"
	}
	return "unknown"
}

// IssueStatusOfTask is what one task's status says of its issue; unknown
// for one an issue never follows (cron). One paused as somebody left is
// still to be begun.
func IssueStatusOfTask(status string) IssueStatus {
	switch status {
	case "notstarted", "paused":
		return IssueStatusNotStarted
	case "ongoing":
		return IssueStatusOngoing
	case "blocked":
		return IssueStatusBlocked
	case "completed", "done":
		return IssueStatusCompleted
	case "rejected":
		return IssueStatusRejected
	}
	return IssueStatusUnknown
}

// IssueTaskStatus is a task's status as its issue takes it. A schedule, one
// paused too, makes a task of each run and works on no issue itself: cron. One
// that runs once is that run, still to be begun: notstarted.
func IssueTaskStatus(status, schedule string) string {
	switch {
	case status != "cron" && (status != "paused" || schedule == ""):
		return status
	case runsOnce(schedule):
		return "notstarted"
	}
	return "cron"
}

// runsOnce is AgentRQ's own rule (its schedule package, which is internal): a
// single minute, hour, day and month, and any day of the week.
func runsOnce(schedule string) bool {
	f := strings.Fields(schedule)
	if len(f) != 5 || (f[4] != "*" && f[4] != "?") {
		return false
	}
	for _, v := range f[:3] {
		if _, err := strconv.Atoi(v); err != nil {
			return false
		}
	}
	_, err := strconv.Atoi(f[3])
	return err == nil || slices.Contains(monthNames, strings.ToLower(f[3]))
}

var monthNames = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}

// IssueStatusOfTasks is the status an issue takes from all its tasks',
// whatever their order: blocked while one is, and completed once all are;
// between the two, ongoing as soon as one is or has been completed, else not
// started. Rejected ones count only when all are. Unknown with none it
// follows.
func IssueStatusOfTasks(statuses []string) IssueStatus {
	n := map[IssueStatus]int{}
	for _, s := range statuses {
		n[IssueStatusOfTask(s)]++
	}
	switch {
	case n[IssueStatusBlocked] > 0:
		return IssueStatusBlocked
	case n[IssueStatusOngoing] > 0, n[IssueStatusCompleted] > 0 && n[IssueStatusNotStarted] > 0:
		return IssueStatusOngoing
	case n[IssueStatusNotStarted] > 0:
		return IssueStatusNotStarted
	case n[IssueStatusCompleted] > 0:
		return IssueStatusCompleted
	case n[IssueStatusRejected] > 0:
		return IssueStatusRejected
	}
	return IssueStatusUnknown
}

// OpenTaskStatuses are the statuses of a task still being worked on. A paused schedule has one of them too:
// the repository reads that as the cron it is.
var OpenTaskStatuses = []string{"notstarted", "paused", "ongoing", "blocked"}

// OpenTaskStatus is whether a task in status is still being worked on.
func OpenTaskStatus(status string) bool {
	for _, s := range OpenTaskStatuses {
		if s == status {
			return true
		}
	}
	return false
}

// IssueAction is what an issue's history row records. Appended, never
// renumbered.
type IssueAction uint8

const (
	IssueActionUnknown IssueAction = iota
	IssueActionCreated
	IssueActionStatusChanged
	IssueActionAssigneeChanged
	IssueActionTaskLinked
	IssueActionTaskUnlinked
	IssueActionLinkAdded
	IssueActionLinkRemoved
	IssueActionPriorityChanged
	IssueActionProjectChanged
	IssueActionMilestoneChanged
	IssueActionParentChanged
	IssueActionEdited
	// IssueActionBlockedByAdded and IssueActionBlockedByRemoved are on the
	// waiting issue, the blocker's id in ToValue or FromValue;
	// IssueActionBlocksAdded and IssueActionBlocksRemoved on the blocker,
	// the waiting issue's id.
	IssueActionBlockedByAdded
	IssueActionBlockedByRemoved
	IssueActionBlocksAdded
	IssueActionBlocksRemoved
)

func (a IssueAction) String() string {
	switch a {
	case IssueActionCreated:
		return "created"
	case IssueActionStatusChanged:
		return "statusChanged"
	case IssueActionAssigneeChanged:
		return "assigneeChanged"
	case IssueActionTaskLinked:
		return "taskLinked"
	case IssueActionTaskUnlinked:
		return "taskUnlinked"
	case IssueActionLinkAdded:
		return "linkAdded"
	case IssueActionLinkRemoved:
		return "linkRemoved"
	case IssueActionPriorityChanged:
		return "priorityChanged"
	case IssueActionProjectChanged:
		return "projectChanged"
	case IssueActionMilestoneChanged:
		return "milestoneChanged"
	case IssueActionParentChanged:
		return "parentChanged"
	case IssueActionEdited:
		return "edited"
	case IssueActionBlockedByAdded:
		return "blockedByAdded"
	case IssueActionBlockedByRemoved:
		return "blockedByRemoved"
	case IssueActionBlocksAdded:
		return "blocksAdded"
	case IssueActionBlocksRemoved:
		return "blocksRemoved"
	}
	return "unknown"
}

// AccountActions are the actions whose FromValue and ToValue are accounts,
// 0 for nobody; any other's are statuses, priorities or the ids of tasks,
// links, projects, milestones and issues.
var AccountActions = []IssueAction{IssueActionAssigneeChanged}

// OpenIssueStatuses are the statuses of an issue not done yet: a blocker in
// one of them still holds the issue waiting on it.
var OpenIssueStatuses = []IssueStatus{IssueStatusBacklog, IssueStatusNotStarted, IssueStatusOngoing, IssueStatusBlocked}

// Issue is a piece of a team's project, numbered across the team: Number is
// the 42 of ENG-42, kept when the issue moves to another project. TitleKey
// is the title lowercased in Go, for search. TaskID is its current task, the
// open one, else the most recent; WorkerUserID that task's owner and AgentID
// the agent that last changed it, both kept when the last task is unlinked.
// AssigneeUserID is the member any member picks. The workspace is read from
// the current task, never stored: a task can change workspace.
type Issue struct {
	ID          int64       `gorm:"primaryKey;autoIncrement:false"`
	TeamID      int64       `gorm:"not null;uniqueIndex:uk_addon_projects_issues_team_id_number,priority:1;index:idx_addon_projects_issues_team_id_assignee_user_id,priority:1,where:assignee_user_id <> 0"`
	Number      int64       `gorm:"not null;uniqueIndex:uk_addon_projects_issues_team_id_number,priority:2"`
	ProjectID   int64       `gorm:"not null;index:idx_addon_projects_issues_project_id_status_sort_order,priority:1"`
	MilestoneID int64       `gorm:"not null;default:0;index:idx_addon_projects_issues_milestone_id,where:milestone_id <> 0"`
	ParentID    int64       `gorm:"not null;default:0;index:idx_addon_projects_issues_parent_id,where:parent_id <> 0"`
	Title       string      `gorm:"type:varchar(255);not null"`
	TitleKey    string      `gorm:"type:varchar(255);not null"`
	Description string      `gorm:"type:text"`
	Status      IssueStatus `gorm:"type:smallint;not null;default:0;index:idx_addon_projects_issues_project_id_status_sort_order,priority:2"`
	// HeldOverStatus is the tasks' own status (IssueStatusOfTasks) that a
	// Status set by hand stands over, until theirs is another; 0 while the
	// issue follows them.
	HeldOverStatus IssueStatus `gorm:"type:smallint;not null;default:0"`
	// ExpiredTasks are its completed tasks AgentRQ has deleted for their age:
	// they still count, so their going moves neither its status nor progress.
	ExpiredTasks int64         `gorm:"not null;default:0"`
	Priority     IssuePriority `gorm:"type:smallint;not null;default:0"`
	SortOrder    float64       `gorm:"not null;default:0;index:idx_addon_projects_issues_project_id_status_sort_order,priority:3"`
	// CreatorUserID is the member who created it; CreatedByWorkspaceID the
	// workspace whose agent did, 0 for a person.
	CreatorUserID        int64 `gorm:"not null;default:0"`
	CreatedByWorkspaceID int64 `gorm:"not null;default:0"`
	// TriggerID is the event whose trigger created it, as on a task.
	TriggerID      int64      `gorm:"not null;default:0;index:idx_addon_projects_issues_trigger_id,where:trigger_id <> 0"`
	TaskID         int64      `gorm:"not null;default:0"`
	AssigneeUserID int64      `gorm:"not null;default:0;index:idx_addon_projects_issues_team_id_assignee_user_id,priority:2,where:assignee_user_id <> 0"`
	WorkerUserID   int64      `gorm:"not null;default:0"`
	AgentID        int64      `gorm:"not null;default:0"`
	DueDate        *time.Time `gorm:"type:date"`
	StartedAt      *time.Time
	CompletedAt    *time.Time
	Version        int64 `gorm:"not null;default:1"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// IssueActivity is a row of an issue's history, written in the change's
// transaction: who (ActorUserID; ByWorkspaceID and AgentID for an agent),
// what, and the values before and after (a status, a member, a task id).
// Its id is the database's: the repository writes rows from many places.
type IssueActivity struct {
	ID            int64       `gorm:"primaryKey"`
	TeamID        int64       `gorm:"not null;index:idx_addon_projects_issue_activities_team_id"`
	IssueID       int64       `gorm:"not null;index:idx_addon_projects_issue_activities_issue_id_created_at,priority:1"`
	ActorUserID   int64       `gorm:"not null;default:0"`
	ByWorkspaceID int64       `gorm:"not null;default:0"`
	AgentID       int64       `gorm:"not null;default:0"`
	Action        IssueAction `gorm:"type:smallint;not null;default:0"`
	FromValue     int64       `gorm:"not null;default:0"`
	ToValue       int64       `gorm:"not null;default:0"`
	CreatedAt     time.Time   `gorm:"index:idx_addon_projects_issue_activities_issue_id_created_at,priority:2"`
}

// TeamKey is a team's issue key, exactly [A-Z]{3}, "" until a member sets
// it: set once, it never changes. It is varchar(3), not char(3): Postgres
// pads char with spaces. LastNumber is the last number the team gave an
// issue: kept here, not on the team, so that numbering an issue never locks
// the team's row.
type TeamKey struct {
	TeamID     int64  `gorm:"primaryKey;autoIncrement:false"`
	IssueKey   string `gorm:"type:varchar(3);not null;default:''"`
	LastNumber int64  `gorm:"not null;default:0"`
}

// IssueTask is a task working on an issue: one row a task, written in the
// transaction that creates the task and gone with its unlink. AgentRQ's
// tasks table knows nothing of issues.
type IssueTask struct {
	TaskID    int64 `gorm:"primaryKey;autoIncrement:false"`
	IssueID   int64 `gorm:"not null;index:idx_addon_projects_issue_tasks_issue_id"`
	CreatedAt time.Time
}

// IssueLinkSource is how a link reached an issue. Appended, never
// renumbered.
type IssueLinkSource uint8

const (
	IssueLinkSourceUnknown IssueLinkSource = iota
	// IssueLinkSourceManual is a link a member added.
	IssueLinkSourceManual
	// IssueLinkSourceAuto is a link copied from a message, or the body, of
	// a task working on the issue.
	IssueLinkSourceAuto
)

func (s IssueLinkSource) String() string {
	switch s {
	case IssueLinkSourceManual:
		return "manual"
	case IssueLinkSourceAuto:
		return "auto"
	}
	return "unknown"
}

// IssueLink is a link on an issue: a pull request, an issue, a run, a task,
// a Pano doc (TargetID, no URL) or any URL, stored once per key (KeyHash, as
// on project links). A removed link keeps its row with RemovedAt set, so
// the next mention of it does not bring it back; it still counts toward the
// cap. FromTaskID is the task an auto link was found in; AddedByUserID the
// member, or that task's owner; ByWorkspaceID and AgentID the workspace and
// agent that wrote it, 0 for a person.
type IssueLink struct {
	ID            int64           `gorm:"primaryKey;autoIncrement:false"`
	TeamID        int64           `gorm:"not null;index:idx_addon_projects_issue_links_team_id"`
	IssueID       int64           `gorm:"not null;uniqueIndex:uk_addon_projects_issue_links_issue_id_key_hash,priority:1"`
	Kind          LinkKind        `gorm:"type:smallint;not null;default:0"`
	Provider      LinkProvider    `gorm:"type:smallint;not null;default:0"`
	URL           string          `gorm:"type:varchar(2048);not null;default:''"`
	TargetID      int64           `gorm:"not null;default:0;index:idx_addon_projects_issue_links_target_id,where:target_id <> 0"`
	KeyHash       int64           `gorm:"not null;uniqueIndex:uk_addon_projects_issue_links_issue_id_key_hash,priority:2"`
	Title         string          `gorm:"type:varchar(255);not null;default:''"`
	Source        IssueLinkSource `gorm:"type:smallint;not null;default:0"`
	FromTaskID    int64           `gorm:"not null;default:0"`
	AddedByUserID int64           `gorm:"not null;default:0"`
	ByWorkspaceID int64           `gorm:"not null;default:0"`
	AgentID       int64           `gorm:"not null;default:0"`
	RemovedAt     *time.Time
	CreatedAt     time.Time
}

// IssueBlocker is an issue of a team waiting on another of the same team:
// IssueID is blocked by BlockerID. The edges never close a loop. Written by
// a member (CreatedByUserID), or their agent from CreatedByWorkspaceID.
type IssueBlocker struct {
	IssueID              int64 `gorm:"primaryKey;autoIncrement:false"`
	BlockerID            int64 `gorm:"primaryKey;autoIncrement:false;index:idx_addon_projects_issue_blockers_blocker_id"`
	TeamID               int64 `gorm:"not null;index:idx_addon_projects_issue_blockers_team_id"`
	CreatedByUserID      int64 `gorm:"not null;default:0"`
	CreatedByWorkspaceID int64 `gorm:"not null;default:0"`
	CreatedAt            time.Time
}

func (Issue) TableName() string         { return "addon_projects_issues" }
func (IssueActivity) TableName() string { return "addon_projects_issue_activities" }
func (IssueLink) TableName() string     { return "addon_projects_issue_links" }
func (IssueBlocker) TableName() string  { return "addon_projects_issue_blockers" }
func (IssueTask) TableName() string     { return "addon_projects_issue_tasks" }
func (TeamKey) TableName() string       { return "addon_projects_team_keys" }
