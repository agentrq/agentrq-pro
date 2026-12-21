// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package model

import "testing"

// The add-on's table is addon_imports_<table>, as AgentRQ requires.
func TestTableName(t *testing.T) {
	if n := (Job{}).TableName(); n != "addon_imports_jobs" {
		t.Error(n)
	}
}

// A status is stored: its numbers never change.
func TestStatusesAreStored(t *testing.T) {
	if JobQueued != 1 || JobRunning != 2 || JobDone != 3 || JobFailed != 4 {
		t.Errorf("statuses = %d %d %d %d", JobQueued, JobRunning, JobDone, JobFailed)
	}
}
