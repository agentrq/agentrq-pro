// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmodel

import (
	"slices"
	"strings"
	"testing"
)

// Every stored status and history action has a name of its own; an issue
// follows each status of a task but a cron's, and a task is open while it
// is not started, ongoing or blocked.
func TestIssueEnums(t *testing.T) {
	seen := map[string]bool{}
	for s := IssueStatusUnknown + 1; s <= IssueStatusRejected; s++ {
		if name := s.String(); name == "unknown" || seen[name] {
			t.Errorf("status %d is named %q", s, name)
		} else {
			seen[name] = true
		}
	}
	for a := IssueActionUnknown + 1; a <= IssueActionBlocksRemoved; a++ {
		if name := a.String(); name == "unknown" || seen[name] {
			t.Errorf("action %d is named %q", a, name)
		} else {
			seen[name] = true
		}
	}
	if (IssueStatusRejected+1).String() != "unknown" || (IssueActionBlocksRemoved+1).String() != "unknown" {
		t.Error("an unknown value has a name")
	}
	for src, want := range map[IssueLinkSource]string{IssueLinkSourceUnknown: "unknown", IssueLinkSourceManual: "manual", IssueLinkSourceAuto: "auto"} {
		if src.String() != want {
			t.Errorf("source %d is %q, want %q", src, src.String(), want)
		}
	}
	for task, want := range map[string]IssueStatus{"notstarted": IssueStatusNotStarted, "paused": IssueStatusNotStarted, "ongoing": IssueStatusOngoing, "blocked": IssueStatusBlocked,
		"completed": IssueStatusCompleted, "done": IssueStatusCompleted, "rejected": IssueStatusRejected, "cron": IssueStatusUnknown} {
		if got := IssueStatusOfTask(task); got != want {
			t.Errorf("a %s task gives its issue %v, want %v", task, got, want)
		}
		if open := OpenTaskStatus(task); open != (want == IssueStatusNotStarted || want == IssueStatusOngoing || want == IssueStatusBlocked) {
			t.Errorf("a %s task is open: %v", task, open)
		}
		if one := IssueStatusOfTasks([]string{task}); one != want {
			t.Errorf("a %s task alone gives its issue %v, want %v", task, one, want)
		}
	}
}

// A schedule that runs once is the run itself, still to be begun; one that
// comes round again makes tasks, and is none of the issue's.
func TestIssueTaskStatus(t *testing.T) {
	for _, c := range []struct{ status, schedule, want string }{
		{"ongoing", "", "ongoing"},
		{"completed", "0 9 1 1 *", "completed"},
		{"paused", "", "paused"},
		{"cron", "0 9 1 1 *", "notstarted"},
		{"paused", "30 14 24 DEC ?", "notstarted"},
		{"cron", "0 9 * * *", "cron"},
		{"paused", "0 9 * * *", "cron"},
		{"cron", "0 9 1 * *", "cron"},
		{"cron", "0 9 1 1 1", "cron"},
		{"cron", "@daily", "cron"},
	} {
		if got := IssueTaskStatus(c.status, c.schedule); got != c.want {
			t.Errorf("a %s task scheduled %q is %q to its issue, want %q", c.status, c.schedule, got, c.want)
		}
	}
}

// An issue is blocked while a task is, completed once all are, and ongoing in
// between as soon as one has started; a rejected one counts only among its
// kind, and a schedule never.
func TestIssueStatusOfTasks(t *testing.T) {
	for tasks, want := range map[string]IssueStatus{
		"":                          IssueStatusUnknown,
		"cron":                      IssueStatusUnknown,
		"notstarted paused":         IssueStatusNotStarted,
		"notstarted rejected":       IssueStatusNotStarted,
		"notstarted ongoing":        IssueStatusOngoing,
		"notstarted completed":      IssueStatusOngoing,
		"completed ongoing":         IssueStatusOngoing,
		"completed paused rejected": IssueStatusOngoing,
		"completed ongoing blocked": IssueStatusBlocked,
		"blocked notstarted":        IssueStatusBlocked,
		"completed done":            IssueStatusCompleted,
		"completed rejected cron":   IssueStatusCompleted,
		"rejected rejected":         IssueStatusRejected,
	} {
		statuses := strings.Fields(tasks)
		if got := IssueStatusOfTasks(statuses); got != want {
			t.Errorf("tasks %v give their issue %v, want %v", statuses, got, want)
		}
		slices.Reverse(statuses)
		if got := IssueStatusOfTasks(statuses); got != want {
			t.Errorf("tasks %v give their issue %v, want %v whatever their order", statuses, got, want)
		}
	}
}
