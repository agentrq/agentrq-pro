// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"
	"testing"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
)

type triggerRepo struct {
	check   error
	deleted []int64
}

func (r *triggerRepo) CheckTrigger(context.Context, int64, int64) error { return r.check }

func (r *triggerRepo) DeleteTrigger(_ context.Context, id int64) error {
	r.deleted = append(r.deleted, id)
	return nil
}

type triggers struct {
	Triggers
	err error
}

func (t triggers) CreateTriggeredIssue(context.Context, projectentity.TriggeredIssueRequest) (projectentity.Issue, error) {
	return projectentity.Issue{}, t.err
}

func TestCheckTriggerRefusesAnArchivedProjectInItsOwnWords(t *testing.T) {
	down := errors.New("down")
	for given, want := range map[error]error{
		nil:                            nil,
		projectrepo.ErrProjectArchived: ErrTriggerArchived,
		projectentity.ErrNotFound:      projectentity.ErrNotFound,
		down:                           down,
	} {
		if err := CheckTrigger(context.Background(), &triggerRepo{check: given}, 1, 2); !errors.Is(err, want) {
			t.Errorf("CheckTrigger with %v = %v, want %v", given, err, want)
		}
	}
}

func TestFireTriggerDeletesOneThatFiresIntoNothing(t *testing.T) {
	down := errors.New("down")
	for _, c := range []struct {
		create, want error
		deleted      int
	}{
		{nil, nil, 0},
		{down, down, 0},
		{projectentity.ErrNotFound, nil, 1},
	} {
		repo := &triggerRepo{}
		err := FireTrigger(context.Background(), repo, triggers{err: c.create}, projectentity.TriggeredIssueRequest{EventTriggerID: 7})
		if !errors.Is(err, c.want) || len(repo.deleted) != c.deleted || c.deleted == 1 && repo.deleted[0] != 7 {
			t.Errorf("FireTrigger with %v = %v, deleted %v", c.create, err, repo.deleted)
		}
	}
}
