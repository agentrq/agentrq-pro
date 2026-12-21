// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package model is the imports add-on's table.
package model

import "time"

// Job is one account import: the export file a person uploaded, checked
// and queued, until a worker brings it in.
type Job struct {
	ID        int64 `gorm:"primaryKey;autoIncrement:false"`
	UserID    int64 `gorm:"not null;index:idx_addon_imports_jobs_user_id"`
	CreatedAt time.Time
	UpdatedAt time.Time
	// Status is one of the Job* statuses below.
	Status int16 `gorm:"not null;index:idx_addon_imports_jobs_status"`
	// File is the upload as it came, gzipped; nil once the job is finished.
	File []byte
	// Attempts counts the claims of the job: each run, and each run a node
	// that died left behind.
	Attempts int `gorm:"not null"`
	// ClaimedAt is when a worker last took the job; a running job claimed
	// too long ago is taken again.
	ClaimedAt  *time.Time
	FinishedAt *time.Time
	// Result is what the import brought in, as JSON counts, or why it
	// failed; empty until it is finished.
	Result string `gorm:"type:text;not null"`
}

// A job's Status. Stored, so never renumbered or reused.
const (
	JobQueued  int16 = 1
	JobRunning int16 = 2
	JobDone    int16 = 3
	JobFailed  int16 = 4
)

// Imports are an add-on: an add-on's tables are addon_<add-on>_<table>.

// TableName is the jobs' table.
func (Job) TableName() string { return "addon_imports_jobs" }
