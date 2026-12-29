// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package coremodel is the rows of AgentRQ's own tables the add-on reads
// and writes, each the columns it names: an add-on imports none of AgentRQ's
// internals. Accounts are not among them: the add-on reads people through
// AgentRQ's Host (package people). Nor are Teams' rows: the add-on reaches them through
// the Teams add-on's API (package teams). They are never migrated here, nor listed in the add-on's
// Models, which AgentRQ would refuse; the tests migrate AgentRQ's real
// schema (addontest.Migrate) and check each column, so a change there that
// these do not follow fails a test.
package coremodel

import (
	"time"

	"github.com/agentrq/agentrq/backend/addon"
)

type (
	// Workspace is an account's workspace; ForkOfID is its parent, for a
	// fork.
	Workspace struct {
		ID         int64 `gorm:"primaryKey;autoIncrement:false"`
		CreatedAt  time.Time
		UpdatedAt  time.Time
		UserID     int64
		Name       string
		ArchivedAt *time.Time
		ForkOfID   int64
	}

	// Task is a task in a workspace.
	Task struct {
		ID                   int64 `gorm:"primaryKey;autoIncrement:false"`
		CreatedAt            time.Time
		UpdatedAt            time.Time
		UserID               int64
		WorkspaceID          int64
		CreatedBy            string
		Assignee             string
		Status               string
		Title                string
		Body                 string
		CronSchedule         string
		ParentID             int64
		TriggerID            int64
		CreatedByWorkspaceID int64
		AgentID              int64
		AgentModelID         int64
	}

	// PanoDoc is an account's Pano doc, gone once ExpiresAt is past.
	PanoDoc struct {
		ID        int64 `gorm:"primaryKey;autoIncrement:false"`
		CreatedAt time.Time
		UpdatedAt time.Time
		UserID    int64
		Title     string
		ExpiresAt time.Time
		Version   int64
	}

	// EventTrigger makes a task in a workspace, or an add-on's work in its
	// target, when its event fires. TargetKind is "" for a workspace's.
	EventTrigger struct {
		ID          int64 `gorm:"primaryKey;autoIncrement:false"`
		CreatedAt   time.Time
		UpdatedAt   time.Time
		EventID     int64
		WorkspaceID int64
		UserID      int64
		Title       string
		Body        string
		TargetKind  string
		TargetID    int64
	}

	// TaskStateTransition is a task's move from one state to another, and
	// AgentID the agent that made it, 0 for none.
	TaskStateTransition struct {
		ID        int64 `gorm:"primaryKey"`
		TaskID    int64
		AgentID   int64
		FromState TaskState
	}

	// Agent and AgentModel name an agent and a model, by their names'
	// hashes.
	Agent struct {
		ID        int64 `gorm:"primaryKey;autoIncrement:false"`
		Name      string
		CreatedAt time.Time
	}
	AgentModel struct {
		ID        int64 `gorm:"primaryKey;autoIncrement:false"`
		Name      string
		CreatedAt time.Time
	}
)

func (Workspace) TableName() string           { return "workspaces" }
func (Task) TableName() string                { return "tasks" }
func (PanoDoc) TableName() string             { return "pano_docs" }
func (EventTrigger) TableName() string        { return addon.TriggersTable }
func (TaskStateTransition) TableName() string { return "task_state_transitions" }
func (Agent) TableName() string               { return "agents" }
func (AgentModel) TableName() string          { return "agent_models" }

// All are the rows, for a test that checks them against AgentRQ's schema.
func All() []any {
	return []any{&Workspace{}, &Task{}, &PanoDoc{}, &EventTrigger{}, &TaskStateTransition{}, &Agent{}, &AgentModel{}}
}

// TaskState is a task's state as its history stores it.
type TaskState int16

// The states of a task not begun, by AgentRQ's numbers for them: stored, so
// they never change.
const (
	TaskStateNotStarted TaskState = 1
	TaskStateCron       TaskState = 6
	TaskStatePaused     TaskState = 8
)

// TriggerKind is the add-on's trigger target kind, a trigger's target_kind.
const TriggerKind = "project"
