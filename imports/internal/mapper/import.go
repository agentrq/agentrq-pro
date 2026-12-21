// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package mapper turns the imports add-on's entities into its API's JSON,
// and its stored statuses into theirs.
package mapper

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/agentrq/agentrq-pro/imports/internal/entity"
	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/agentrq/agentrq-pro/imports/internal/view"
	"github.com/mustafaturan/monoflake"
)

// The statuses as the API names them: these words never change.
const (
	StatusChecked = "checked"
	StatusQueued  = "queued"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
)

// FromJobStatusModelToEntity reads a stored status. One it does not know,
// which no release writes, reads as failed: the job is over for it.
func FromJobStatusModelToEntity(s int16) entity.JobStatus {
	switch s {
	case model.JobQueued:
		return entity.JobQueued
	case model.JobRunning:
		return entity.JobRunning
	case model.JobDone:
		return entity.JobDone
	}
	return entity.JobFailed
}

// FromJobStatusEntityToAPI names a status as the API does.
func FromJobStatusEntityToAPI(s entity.JobStatus) string {
	switch s {
	case entity.JobChecked:
		return StatusChecked
	case entity.JobQueued:
		return StatusQueued
	case entity.JobRunning:
		return StatusRunning
	case entity.JobDone:
		return StatusDone
	}
	return StatusFailed
}

func fromCountsEntityToView(c entity.Counts) view.Counts {
	return view.Counts{
		Workspaces: c.Workspaces, Tasks: c.Tasks, Messages: c.Messages, Memories: c.Memories,
		Presets: c.Presets, PanoDocs: c.PanoDocs, Settings: c.Settings, Unchanged: c.Unchanged,
		Skipped: append([]string{}, c.Skipped...),
	}
}

// FromCountsEntityToJSON is what an import brought in, as a finished job
// keeps it.
func FromCountsEntityToJSON(c entity.Counts) string {
	b, _ := json.Marshal(fromCountsEntityToView(c)) // ints only: it cannot fail
	return string(b)
}

// FromImportEntityToHTTPResponse answers an upload the server took.
func FromImportEntityToHTTPResponse(i entity.Import) []byte {
	out := view.ImportResponse{Status: FromJobStatusEntityToAPI(i.Status), Counts: fromCountsEntityToView(i.Counts)}
	if i.ID != 0 {
		out.ID = monoflake.ID(i.ID).String()
	}
	b, _ := json.Marshal(out)
	return b
}

// FromErrorToHTTPResponse answers an upload the server refused: an
// *entity.ImportError with its status, message and reasons, an account that
// is not there 404, and anything else 500, saying nothing of it.
func FromErrorToHTTPResponse(err error) ([]byte, int) {
	msg, status, reasons := "Something went wrong on our side; try again later", http.StatusInternalServerError, []string{}
	var ie *entity.ImportError
	switch {
	case errors.As(err, &ie):
		msg, status = ie.Message, ie.Status
		if len(ie.Reasons) > 0 {
			reasons = ie.Reasons
		}
	case errors.Is(err, entity.ErrNotFound):
		msg, status = "Your account was not found", http.StatusNotFound
	}
	b, _ := json.Marshal(view.ErrorResponse{Error: view.ErrorBody{Message: msg, Code: status}, Reasons: reasons}) // strings only: it cannot fail
	return b, status
}
