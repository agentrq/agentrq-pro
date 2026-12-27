// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"
	"testing"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

type triggerRepo struct {
	project           projectmodel.Project
	projectErr, inErr error
	deleted           []int64
}

func (r *triggerRepo) TriggerProject(context.Context, int64) (projectmodel.Project, error) {
	return r.project, r.projectErr
}

func (r *triggerRepo) GetTeamMember(context.Context, int64, int64) (teammodel.TeamMember, error) {
	return teammodel.TeamMember{}, r.inErr
}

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
	archived := projectmodel.Project{Status: projectmodel.ProjectStatusArchived}
	for _, c := range []struct {
		name string
		repo triggerRepo
		want error
	}{
		{"open", triggerRepo{}, nil},
		{"archived", triggerRepo{project: archived}, ErrTriggerArchived},
		{"gone", triggerRepo{projectErr: projectentity.ErrNotFound}, projectentity.ErrNotFound},
		{"the project cannot be read", triggerRepo{projectErr: down}, down},
		{"the owner left an archived one", triggerRepo{project: archived, inErr: projectentity.ErrNotFound}, projectentity.ErrNotFound},
		{"a failing membership read", triggerRepo{inErr: down}, down},
	} {
		if err := CheckTrigger(context.Background(), &c.repo, 1, 2); !errors.Is(err, c.want) {
			t.Errorf("CheckTrigger, %s = %v, want %v", c.name, err, c.want)
		}
	}
}

// A trigger is checked on the rows: its owner in the project's team, the
// project open.
func TestProjectEventTriggerIsCheckedForAMemberOfAnOpenProject(t *testing.T) {
	f := newFixture(t)
	repo := newRepo(f.db)
	archived := projectmodel.Project{ID: 8801, TeamID: 1, Name: "Old", NameKey: "old", Status: projectmodel.ProjectStatusArchived, Version: 1, CreatedByUserID: alice}
	// The team's row gone under a project that names it.
	orphan := projectmodel.Project{ID: 8802, TeamID: 77, Name: "orphan", NameKey: "orphan", Status: projectmodel.ProjectStatusOngoing}
	for _, p := range []*projectmodel.Project{&archived, &orphan} {
		if err := f.db.Create(p).Error; err != nil {
			t.Fatal(err)
		}
	}
	trigger := func(user, project int64) error { return CheckTrigger(f.ctx, repo, user, project) }

	if err := trigger(alice, project); err != nil {
		t.Errorf("a member of an open project: %v", err)
	}
	if err := trigger(carol, project); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("someone outside the team: %v", err)
	}
	if err := trigger(alice, 999); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("a project that is gone: %v", err)
	}
	if err := trigger(alice, archived.ID); !errors.Is(err, ErrTriggerArchived) {
		t.Errorf("an archived project: %v", err)
	}
	if err := trigger(alice, orphan.ID); !errors.Is(err, coredb.ErrNotFound) {
		t.Errorf("a project whose team is gone: %v", err)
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
