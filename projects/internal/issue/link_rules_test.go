// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
)

// linkStore is the repository inside a transaction adding a link to an
// issue: calls records what it is asked, in order, and fail names the step
// that fails.
type linkStore struct {
	projectrepo.Repository
	team    int64 // the issue's
	old     *projectmodel.IssueLink
	has     int64
	fail    string
	calls   []string
	written projectmodel.IssueLink // what was restored or created
}

func (s *linkStore) step(name string) error {
	s.calls = append(s.calls, name)
	if s.fail == name {
		return errDB
	}
	return nil
}

func (s *linkStore) GetTeamMember(context.Context, int64, int64) (teammodel.TeamMember, error) {
	return teammodel.TeamMember{}, s.step("member")
}

func (s *linkStore) LinkPanoDoc(context.Context, int64, int64, int64, time.Time, teammodel.PanoDocShare, teammodel.TeamManagementActivity) (string, bool, error) {
	return "the doc", true, s.step("doc")
}

func (s *linkStore) LockIssue(_ context.Context, id int64) (projectmodel.Issue, error) {
	return projectmodel.Issue{ID: id, TeamID: s.team}, s.step("lock")
}

func (s *linkStore) GetIssueLinkByKey(context.Context, int64, int64) (projectmodel.IssueLink, error) {
	if err := s.step("look"); err != nil {
		return projectmodel.IssueLink{}, err
	}
	if s.old == nil {
		return projectmodel.IssueLink{}, coredb.ErrNotFound
	}
	return *s.old, nil
}

func (s *linkStore) RestoreIssueLink(_ context.Context, l projectmodel.IssueLink) error {
	s.written = l
	return s.step("restore")
}

func (s *linkStore) CountIssueLinks(context.Context, int64) (int64, error) {
	return s.has, s.step("count")
}

func (s *linkStore) CreateIssueLink(_ context.Context, l projectmodel.IssueLink) (projectmodel.IssueLink, error) {
	s.written = l
	return l, s.step("create")
}

func (s *linkStore) LogIssueLinkAdded(context.Context, projectmodel.Issue, projectmodel.IssueLink, time.Time) error {
	return s.step("log")
}

func (s *linkStore) GetIssueLinkRow(context.Context, int64, int64, time.Time) (projectrepo.IssueLinkRow, error) {
	return projectrepo.IssueLinkRow{IssueLink: s.written}, s.step("read")
}

// A link is added in one transaction: a doc readied or the member checked,
// the issue held, the link looked for, and only a new one counted against
// the cap.
func TestAnIssueLinkIsDecidedUnderTheIssuesLock(t *testing.T) {
	shown := &projectmodel.IssueLink{ID: 40}
	removed := &projectmodel.IssueLink{ID: 41, RemovedAt: &t0}
	for name, c := range map[string]struct {
		doc   bool
		team  int64
		old   *projectmodel.IssueLink
		cap   int
		has   int64
		fail  string
		calls string
		err   error
		full  bool
		id    int64 // of the link written
	}{
		"new":              {cap: 3, has: 2, calls: "member lock look count create log read", id: 9},
		"a doc":            {doc: true, cap: 3, calls: "doc lock look count create log read", id: 9},
		"no cap":           {has: 9, calls: "member lock look create log read", id: 9},
		"removed before":   {old: removed, cap: 1, has: 5, calls: "member lock look restore log read", id: 41},
		"already there":    {old: shown, cap: 1, has: 1, calls: "member lock look", err: projectrepo.ErrIssueLinkExists},
		"full":             {cap: 3, has: 3, calls: "member lock look count", full: true},
		"another team's":   {team: 2, calls: "member lock", err: coredb.ErrNotFound},
		"not a member":     {fail: "member", calls: "member", err: errDB},
		"a failing doc":    {doc: true, fail: "doc", calls: "doc", err: errDB},
		"no issue":         {fail: "lock", calls: "member lock", err: errDB},
		"a failing look":   {fail: "look", calls: "member lock look", err: errDB},
		"a failing count":  {cap: 3, fail: "count", calls: "member lock look count", err: errDB},
		"a failing store":  {fail: "create", calls: "member lock look create", err: errDB},
		"a failing return": {old: removed, fail: "restore", calls: "member lock look restore", err: errDB},
		"a failing log":    {fail: "log", calls: "member lock look create log", err: errDB},
	} {
		if c.team == 0 {
			c.team = 1
		}
		tx := &linkStore{team: c.team, old: c.old, has: c.has, fail: c.fail}
		r := NewMockRepository(gomock.NewController(t))
		r.EXPECT().Transaction(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, steps func(projectrepo.Repository) error) error { return steps(tx) })
		ctrl := &controller{repo: r, caller: caller, caps: caps()}
		ctrl.caps.MaxLinksPerIssue = c.cap
		l := projectmodel.IssueLink{ID: 9, TeamID: 1, IssueID: 5, Kind: projectmodel.LinkKindExternal}
		if c.doc {
			l.Kind = projectmodel.LinkKindPano
		}
		row, err := ctrl.addLink(context.Background(), l, teammodel.PanoDocShare{}, teammodel.TeamManagementActivity{}, t0)

		var full *projectrepo.ProjectCapReached
		switch {
		case c.full:
			if !errors.As(err, &full) || full.Cap != projectrepo.CapIssueLinks || full.Limit != int64(c.cap) {
				t.Errorf("%s: %v", name, err)
			}
		case !errors.Is(err, c.err):
			t.Errorf("%s: %v, want %v", name, err, c.err)
		case err == nil && (row.ID != c.id || row.Source != projectmodel.IssueLinkSourceManual):
			t.Errorf("%s: wrote %+v", name, row.IssueLink)
		case err == nil && c.doc && row.Title != "the doc":
			t.Errorf("%s: title %q, want the doc's", name, row.Title)
		}
		if got := strings.Join(tx.calls, " "); got != c.calls {
			t.Errorf("%s: asked %q, want %q", name, got, c.calls)
		}
	}
}

// The controller counts an issue's links only once it holds the issue: one
// added by a change that holds it meanwhile is counted. SQLite has one writer
// at a time, so only Postgres shows what a lock holds.
func TestAnIssueLinkWaitsForTheIssueBeforeItIsCounted(t *testing.T) {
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
	name := fmt.Sprintf("issue_lock_%d", time.Now().UnixNano())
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
	for _, row := range []any{
		&teammodel.Team{ID: 1, Name: "core", Version: 1, CreatedAt: t0},
		&teammodel.TeamMember{ID: 1, TeamID: 1, UserID: 7},
		&projectmodel.Issue{ID: 5, TeamID: 1, ProjectID: 1, Number: 1, Title: "i", Version: 1},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := projectrepo.New(func(context.Context) *gorm.DB { return db }, caller)
	ctrl := &controller{repo: repo, caps: caps()}
	ctrl.caps.MaxLinksPerIssue = 1

	other := db.Begin()
	defer other.Rollback()
	if err := other.Model(&projectmodel.Issue{ID: 5}).UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
		t.Fatal(err)
	}
	if err := other.Create(&projectmodel.IssueLink{ID: 8, TeamID: 1, IssueID: 5, Kind: projectmodel.LinkKindExternal, KeyHash: 8, AddedByUserID: 7}).Error; err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := ctrl.addLink(context.Background(), projectmodel.IssueLink{ID: 9, TeamID: 1, IssueID: 5, Kind: projectmodel.LinkKindExternal, KeyHash: 9, AddedByUserID: 7},
			teammodel.PanoDocShare{}, teammodel.TeamManagementActivity{}, t0)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("added without waiting for the issue: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if err := other.Commit().Error; err != nil {
		t.Fatal(err)
	}
	var full *projectrepo.ProjectCapReached
	if err := <-done; !errors.As(err, &full) || full.Cap != projectrepo.CapIssueLinks {
		t.Errorf("one more than the cap once the other committed: %v", err)
	}
}
