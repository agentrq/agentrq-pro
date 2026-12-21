// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package entity is what the imports add-on's controller takes and answers.
package entity

import (
	"time"

	"github.com/agentrq/agentrq/backend/addon"
)

// ErrNotFound is an account that is not there: the server's own.
var ErrNotFound = addon.ErrNotFound

// JobStatus is where an import is. The API names each in words, which never
// change; the numbers stay inside the server.
type JobStatus int

const (
	// JobChecked is a file checked and not yet approved: no job.
	JobChecked JobStatus = iota
	JobQueued
	JobRunning
	JobDone
	JobFailed
)

// Counts are what an import brings in.
type Counts = addon.AccountImport

// Import is an import that was checked and queued.
type Import struct {
	ID     int64
	Status JobStatus
	Counts Counts
}

// ImportError is an upload the server will not import now: Status is the
// HTTP status it is answered with, Message what it says, and Reasons every
// problem the file has, when it has several. RetryAt, for a daily cap
// reached, is when another import is taken.
type ImportError struct {
	Status  int
	Message string
	Reasons []string
	RetryAt time.Time
}

func (e *ImportError) Error() string { return e.Message }
