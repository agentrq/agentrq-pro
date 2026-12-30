// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmodel

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Every stored status and history action has a name of its own; an issue
// follows each status of a task, and a task is open while it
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
		"completed": IssueStatusCompleted, "done": IssueStatusCompleted, "rejected": IssueStatusRejected, "cron": IssueStatusNotStarted, "other": IssueStatusUnknown} {
		if got := IssueStatusOfTask(task); got != want {
			t.Errorf("a %s task gives its issue %v, want %v", task, got, want)
		}
		if open := OpenTaskStatus(task); open != (task != "cron" && (want == IssueStatusNotStarted || want == IssueStatusOngoing || want == IssueStatusBlocked)) {
			t.Errorf("a %s task is open: %v", task, open)
		}
		if one := IssueStatusOfTasks([]string{task}); one != want {
			t.Errorf("a %s task alone gives its issue %v, want %v", task, one, want)
		}
	}
}

// An issue is blocked while a task is, completed once all are, and ongoing in
// between as soon as one has started; a rejected one counts only among its
// kind, and a schedule is still to be begun.
func TestIssueStatusOfTasks(t *testing.T) {
	for tasks, want := range map[string]IssueStatus{
		"":                          IssueStatusUnknown,
		"cron":                      IssueStatusNotStarted,
		"other":                     IssueStatusUnknown,
		"notstarted paused":         IssueStatusNotStarted,
		"notstarted rejected":       IssueStatusNotStarted,
		"notstarted ongoing":        IssueStatusOngoing,
		"notstarted completed":      IssueStatusOngoing,
		"completed ongoing":         IssueStatusOngoing,
		"completed paused rejected": IssueStatusOngoing,
		"completed ongoing blocked": IssueStatusBlocked,
		"blocked notstarted":        IssueStatusBlocked,
		"completed done":            IssueStatusCompleted,
		"completed rejected":        IssueStatusCompleted,
		"completed cron":            IssueStatusOngoing,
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

// An issue follows its open task, else the one changed last, and a task that
// expired still counts as completed.
func TestTheTasksOfAnIssue(t *testing.T) {
	at := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	task := func(id int64, status string, after time.Duration) TaskOnIssue {
		return TaskOnIssue{ID: id, Status: status, UpdatedAt: at.Add(after)}
	}
	for name, c := range map[string]struct {
		tasks   []TaskOnIssue
		expired int64
		current int64
		status  IssueStatus
	}{
		"none":                    {nil, 1, 0, IssueStatusUnknown},
		"the open one":            {[]TaskOnIssue{task(1, "ongoing", 0), task(2, "rejected", time.Hour)}, 0, 1, IssueStatusOngoing},
		"the last completed":      {[]TaskOnIssue{task(1, "completed", time.Hour), task(2, "completed", 0)}, 0, 1, IssueStatusCompleted},
		"two at once":             {[]TaskOnIssue{task(1, "rejected", 0), task(2, "completed", 0)}, 0, 2, IssueStatusCompleted},
		"one begun, one expired":  {[]TaskOnIssue{task(1, "notstarted", 0)}, 1, 1, IssueStatusOngoing},
		"the last of three to go": {[]TaskOnIssue{task(1, "blocked", 0), task(2, "blocked", 2), task(3, "blocked", 1)}, 0, 2, IssueStatusBlocked},
	} {
		cur, ok := CurrentTask(c.tasks)
		if cur.ID != c.current || ok != (len(c.tasks) > 0) {
			t.Errorf("%s: follows %d, %v, want %d", name, cur.ID, ok, c.current)
		}
		if got := (Issue{ExpiredTasks: c.expired}).StatusOfTasks(c.tasks); got != c.status {
			t.Errorf("%s: is %v, want %v", name, got, c.status)
		}
	}
}
