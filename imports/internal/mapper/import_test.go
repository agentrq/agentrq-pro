// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"errors"
	"fmt"
	"testing"

	"github.com/agentrq/agentrq-pro/imports/internal/entity"
	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/mustafaturan/monoflake"
)

// A stored status reads as its entity's, and that as the API's word; the
// words are the API's and never change.
func TestStatuses(t *testing.T) {
	for stored, want := range map[int16]string{
		model.JobQueued: "queued", model.JobRunning: "running", model.JobDone: "done", model.JobFailed: "failed", 99: "failed",
	} {
		if got := FromJobStatusEntityToAPI(FromJobStatusModelToEntity(stored)); got != want {
			t.Errorf("%d = %q, want %q", stored, got, want)
		}
	}
	if got := FromJobStatusEntityToAPI(entity.JobChecked); got != "checked" {
		t.Errorf("checked = %q", got)
	}
	if got := FromJobStatusEntityToAPI(entity.JobStatus(99)); got != "failed" {
		t.Errorf("an unknown status = %q", got)
	}
}

func TestCounts(t *testing.T) {
	c := entity.Counts{Workspaces: 1, Tasks: 2, Messages: 3, Memories: 4, Presets: 5, PanoDocs: 6, Settings: 7, Unchanged: 8, Skipped: []string{"x"}}
	want := `{"workspaces":1,"tasks":2,"messages":3,"memories":4,"presets":5,"panoDocs":6,"settings":7,"unchanged":8,"skipped":["x"]}`
	if got := FromCountsEntityToJSON(c); got != want {
		t.Errorf("counts = %s", got)
	}
	got := string(FromImportEntityToHTTPResponse(entity.Import{ID: 42, Status: entity.JobQueued, Counts: c}))
	if want := `{"id":"` + monoflake.ID(42).String() + `","status":"queued","counts":` + want + `}`; got != want {
		t.Errorf("import = %s, want %s", got, want)
	}
	// A file only checked has no job, so no id; none skipped is a list.
	got = string(FromImportEntityToHTTPResponse(entity.Import{Status: entity.JobChecked}))
	if want := `{"status":"checked","counts":{"workspaces":0,"tasks":0,"messages":0,"memories":0,"presets":0,"panoDocs":0,"settings":0,"unchanged":0,"skipped":[]}}`; got != want {
		t.Errorf("checked = %s", got)
	}
}

func TestErrors(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		body   string
	}{
		{&entity.ImportError{Status: 422, Message: "This file cannot be imported", Reasons: []string{"a", "b"}}, 422,
			`{"error":{"message":"This file cannot be imported","code":422},"reasons":["a","b"]}`},
		{fmt.Errorf("wrapped: %w", &entity.ImportError{Status: 409, Message: "busy"}), 409, `{"error":{"message":"busy","code":409},"reasons":[]}`},
		{entity.ErrNotFound, 404, `{"error":{"message":"Your account was not found","code":404},"reasons":[]}`},
		{errors.New("database down"), 500, `{"error":{"message":"Something went wrong on our side; try again later","code":500},"reasons":[]}`},
	} {
		b, status := FromErrorToHTTPResponse(c.err)
		if status != c.status || string(b) != c.body {
			t.Errorf("%v = %d %s", c.err, status, b)
		}
	}
}
