// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package project

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
)

// postgresDB is a database of its own on the Postgres the tests are given,
// with AgentRQ's tables and the add-on's; the test is skipped without one.
// SQLite has one writer at a time, so only Postgres shows what a lock holds.
func postgresDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set AGENTRQ_TEST_POSTGRES_DSN to run on Postgres")
	}
	open := func(dsn string) *gorm.DB {
		db, err := columnstest.Open(postgres.Open(dsn), &gorm.Config{TranslateError: true, Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if sqlDB, err := db.DB(); err == nil {
				_ = sqlDB.Close()
			}
		})
		return db
	}
	admin := open(dsn)
	name := fmt.Sprintf("projects_lock_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP DATABASE " + name + " WITH (FORCE)") })
	db := open(dsn + " dbname=" + name)
	if err := teamtest.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(projectmodel.Models()...); err != nil {
		t.Fatal(err)
	}
	return db
}

// The controller counts what a project or a team has only once it holds it:
// one added by a change that holds it meanwhile is counted.
func TestACapWaitsForTheLockBeforeItIsCounted(t *testing.T) {
	ref := projectentity.ProjectRef{UserID: alice, TeamID: 1, ProjectID: 5}
	for name, c := range map[string]struct {
		team   bool // the team is held, not the project
		status projectmodel.ProjectStatus
		theirs any
		mine   func(Controller) error
		want   string
	}{
		"reopened project": {
			team:   true,
			status: projectmodel.ProjectStatusCompleted,
			theirs: &projectmodel.Project{ID: 9, TeamID: 1, Name: "theirs", Status: projectmodel.ProjectStatusOngoing, Version: 1, CreatedByUserID: alice},
			mine: func(c Controller) error {
				_, err := c.UpdateProject(context.Background(), projectentity.UpdateProjectRequest{UserID: alice, TeamID: 1, ProjectID: 5, Version: 1,
					Fields: projectentity.ProjectFields{Status: ptr("ongoing")}})
				return err
			},
			want: "limit of 1 active project",
		},
		"milestone": {
			theirs: &projectmodel.ProjectMilestone{ID: 9, TeamID: 1, ProjectID: 5, Name: "theirs", Version: 1},
			mine: func(c Controller) error {
				_, err := c.CreateMilestone(context.Background(), ref, projectentity.MilestoneFields{Name: ptr("mine")})
				return err
			},
			want: "limit of 1 milestone",
		},
		"link": {
			theirs: &projectmodel.ProjectLink{ID: 9, TeamID: 1, ProjectID: 5, Kind: projectmodel.LinkKindExternal, URL: "https://x.io/theirs", KeyHash: 9, UserID: alice},
			mine: func(c Controller) error {
				_, err := c.AddLink(context.Background(), projectentity.AddProjectLinkRequest{Ref: ref, URL: "https://x.io/mine"})
				return err
			},
			want: "limit of 1 link",
		},
	} {
		t.Run(name, func(t *testing.T) {
			db := postgresDB(t)
			if c.status == 0 {
				c.status = projectmodel.ProjectStatusOngoing
			}
			for _, row := range []any{
				&teammodel.Team{ID: 1, Name: "core", Version: 1, CreatedAt: t0},
				&teammodel.TeamMember{ID: 1, TeamID: 1, UserID: alice},
				&projectmodel.Project{ID: 5, TeamID: 1, Name: "P", Status: c.status, Version: 1, CreatedByUserID: alice},
			} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			repo := projectrepo.New(func(context.Context) *gorm.DB { return db }, caller)
			ctrl := New(Params{Repository: repo, NextID: sequence(), Events: &events{}, Caller: caller, Limiter: &limiter{n: 100},
				Caps: Caps{MaxActiveProjectsPerTeam: 1, MaxMilestonesPerProject: 1, MaxLinksPerProject: 1}, Users: accounts, Now: func() time.Time { return t0 }})

			other := db.Begin()
			defer other.Rollback()
			var held any = &projectmodel.Project{ID: 5}
			if c.team {
				held = &teammodel.Team{ID: 1}
			}
			if err := other.Model(held).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
				t.Fatal(err)
			}
			if err := other.Create(c.theirs).Error; err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- c.mine(ctrl) }()
			select {
			case err := <-done:
				t.Fatalf("changed without waiting for the lock: %v", err)
			case <-time.After(500 * time.Millisecond):
			}
			if err := other.Commit().Error; err != nil {
				t.Fatal(err)
			}
			if err := <-done; !teamErr(err, projectentity.TeamThrottled, c.want) {
				t.Errorf("one more than the cap once the other committed: %v", err)
			}
		})
	}
}
