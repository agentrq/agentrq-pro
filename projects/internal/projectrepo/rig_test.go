// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

// The rig the repository's tests use: AgentRQ's real schema, Teams' tables
// among it, and a fake of the part of AgentRQ's own changes and Teams' the
// add-on follows, each running its hooks in its transaction as AgentRQ and
// Teams do.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
	"github.com/agentrq/agentrq/backend/addon"
)

type callerKey struct{}

// withCaller is ctx made by c, as AgentRQ's Host.Caller reads it.
func withCaller(ctx context.Context, c addon.Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// callerOf is Host.Caller, over withCaller.
func callerOf(ctx context.Context) addon.Caller {
	c, _ := ctx.Value(callerKey{}).(addon.Caller)
	return c
}

// told is what the hooks told the open pages of, once each change
// committed.
type told struct {
	mu     sync.Mutex
	issues []int64
	teams  []int64
}

func (n *told) IssuesChanged(_ context.Context, ids []int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.issues = append(n.issues, ids...)
}

func (n *told) PartsDropped(_ context.Context, teamID int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.teams = append(n.teams, teamID)
}

// take is what was told since the last take.
func (n *told) take() (issues, teams []int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	issues, teams = n.issues, n.teams
	n.issues, n.teams = nil, nil
	return issues, teams
}

// fakeCore is AgentRQ's changes and Teams' the add-on takes part in.
type fakeCore struct {
	db        *gorm.DB
	hooks     addon.Hooks
	teamHooks teams.Hooks
	told      *told
}

// testRepo is the fake of AgentRQ and the repository on one database.
type testRepo struct {
	fakeCore
	Repository
}

func newTestRepo(db *gorm.DB) testRepo {
	n := &told{}
	slot := &HookSlot{}
	slot.Set(HookHost{Caller: callerOf, Notify: n})
	return testRepo{
		fakeCore:   fakeCore{db: db, hooks: Hooks(slot), teamHooks: TeamHooks(slot), told: n},
		Repository: New(func(context.Context) *gorm.DB { return db }, callerOf),
	}
}

// change runs fn as AgentRQ runs a change: in a transaction, whose
// AfterCommit functions run once it commits.
func (c fakeCore) change(ctx context.Context, fn func(tx *gorm.DB) error) error {
	ctx, done := addon.WithAfterCommit(ctx)
	err := c.db.WithContext(ctx).Transaction(fn)
	done(err)
	return err
}

// bumpTeam moves the team's version on, as Teams' changes do.
func bumpTeam(tx *gorm.DB, teamID int64) error {
	return tx.Model(&teammodel.Team{}).Where("id = ?", teamID).UpdateColumn("version", gorm.Expr("version + 1")).Error
}

func (c fakeCore) CreateTeam(ctx context.Context, team teammodel.Team, first teammodel.TeamMember, a teammodel.TeamManagementActivity) error {
	if team.Version == 0 {
		team.Version = 1
	}
	return c.change(ctx, func(tx *gorm.DB) error {
		a.TeamID, a.ActorUserID, a.Action, a.Details = team.ID, first.UserID, teammodel.TeamActivityTeamCreated, "{}"
		for _, row := range []any{&team, &first, &a} {
			if err := tx.Create(row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (c fakeCore) CreateTask(ctx context.Context, t coremodel.Task) (coremodel.Task, error) {
	return t, c.db.WithContext(ctx).Create(&t).Error
}

// taskOf is the task as a hook gives it.
func taskOf(t coremodel.Task) addon.Task {
	return addon.Task{ID: t.ID, UserID: t.UserID, WorkspaceID: t.WorkspaceID, Title: t.Title, Status: t.Status, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

// CreateIssueTask creates a task working on an issue, as Host.CreateTask
// does: the task's row, then the add-on's in the same transaction.
func (c fakeCore) CreateIssueTask(ctx context.Context, t coremodel.Task, w IssueWork) (IssueWorkResult, error) {
	if t.CreatedAt.IsZero() {
		t.CreatedAt, t.UpdatedAt = teamT0, teamT0
	}
	var out IssueWorkResult
	err := c.change(ctx, func(tx *gorm.DB) error {
		if err := tx.Create(&t).Error; err != nil {
			return err
		}
		var err error
		out, err = New(func(context.Context) *gorm.DB { return tx }, callerOf).StoreIssueTask(tx.Statement.Context, tx, taskOf(t), w)
		return err
	})
	return out, err
}

// UpdateTask sets the task's status, then follows it, its row held.
func (c fakeCore) UpdateTask(ctx context.Context, t coremodel.Task) (coremodel.Task, error) {
	var out coremodel.Task
	err := c.change(ctx, func(tx *gorm.DB) error {
		var from coremodel.TaskState
		var before []string
		if err := tx.Model(&coremodel.Task{}).Where("id = ?", t.ID).Pluck("status", &before).Error; err != nil {
			return err
		}
		if len(before) == 1 {
			from = map[string]coremodel.TaskState{"notstarted": coremodel.TaskStateNotStarted, "cron": coremodel.TaskStateCron, "paused": coremodel.TaskStatePaused}[before[0]]
		}
		res := tx.Model(&coremodel.Task{}).Where("id = ?", t.ID).Updates(map[string]any{"status": t.Status, "updated_at": t.UpdatedAt})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return coredb.ErrNotFound
		}
		if err := tx.First(&out, t.ID).Error; err != nil {
			return err
		}
		// The move, with the agent that made it, as AgentRQ records it.
		if err := tx.Create(&coremodel.TaskStateTransition{ID: testIDs(), TaskID: t.ID, AgentID: callerOf(ctx).AgentID, FromState: from}).Error; err != nil {
			return err
		}
		return c.hooks.TaskChanged(tx, taskOf(out))
	})
	return out, err
}

func (c fakeCore) DeleteTask(ctx context.Context, workspaceID, taskID, userID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := c.hooks.TaskDeleting(tx, tx.Model(&coremodel.Task{}).Where("id = ? AND workspace_id = ?", taskID, workspaceID), userID, teamT0); err != nil {
			return err
		}
		if err := c.hooks.TasksDeleted(tx, []int64{taskID}); err != nil {
			return err
		}
		return tx.Delete(&coremodel.Task{}, taskID).Error
	})
}

func (c fakeCore) ArchiveWorkspace(ctx context.Context, w coremodel.Workspace) (coremodel.Workspace, error) {
	at := teamT0
	if w.ArchivedAt != nil {
		at = *w.ArchivedAt
	}
	w.ArchivedAt = &at
	return w, c.change(ctx, func(tx *gorm.DB) error {
		if err := tx.Model(&coremodel.Workspace{}).Where("id = ?", w.ID).UpdateColumn("archived_at", at).Error; err != nil {
			return err
		}
		return c.hooks.WorkspaceArchived(tx, w.ID, w.UserID, at)
	})
}

// MoveWorkspace gives the workspace to another account.
func (c fakeCore) MoveWorkspace(ctx context.Context, workspaceID, from, to int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := tx.Model(&coremodel.Workspace{}).Where("id = ? OR fork_of_id = ?", workspaceID, workspaceID).UpdateColumn("user_id", to).Error; err != nil {
			return err
		}
		return c.hooks.WorkspaceMoved(tx, workspaceID, from, to)
	})
}

// MoveAccount gives every workspace of the account to another.
func (c fakeCore) MoveAccount(ctx context.Context, from, to int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := tx.Model(&coremodel.Workspace{}).Where("user_id = ?", from).UpdateColumn("user_id", to).Error; err != nil {
			return err
		}
		return c.hooks.AccountMoved(tx, from, to)
	})
}

func (c fakeCore) DeleteWorkspace(ctx context.Context, workspaceID, userID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error { return c.deleteWorkspace(tx, workspaceID, userID) })
}

func (c fakeCore) deleteWorkspace(tx *gorm.DB, workspaceID, userID int64) error {
	if err := c.hooks.WorkspaceDeleting(tx, workspaceID, userID, teamT0); err != nil {
		return err
	}
	tasks := tx.Model(&coremodel.Task{}).Select("id").Where("workspace_id = ?", workspaceID)
	if err := c.hooks.TasksDeleted(tx, tasks); err != nil {
		return err
	}
	for _, q := range []*gorm.DB{
		tx.Where("workspace_id = ?", workspaceID).Delete(&coremodel.Task{}),
		tx.Where("workspace_id = ?", workspaceID).Delete(&teammodel.WorkspaceShare{}),
		tx.Delete(&coremodel.Workspace{}, workspaceID),
	} {
		if q.Error != nil {
			return q.Error
		}
	}
	return c.hooks.WorkspaceDeleted(tx, workspaceID)
}

// MoveTask moves the task to another workspace, as a person does.
func (c fakeCore) MoveTask(ctx context.Context, taskID, workspaceID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		var prev coremodel.Task
		if err := tx.First(&prev, taskID).Error; err != nil {
			return err
		}
		return c.moveTasks(tx, []int64{taskID}, prev.WorkspaceID, workspaceID)
	})
}

// MergeFork moves the fork's tasks to its parent, then deletes the fork, as
// a merge does.
func (c fakeCore) MergeFork(ctx context.Context, forkID, parentID, userID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		var ids []int64
		if err := tx.Model(&coremodel.Task{}).Where("workspace_id = ?", forkID).Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		if err := c.moveTasks(tx, ids, forkID, parentID); err != nil {
			return err
		}
		return c.deleteWorkspace(tx, forkID, userID)
	})
}

// moveTasks moves the tasks from one workspace to another, each followed by
// TaskMoved.
func (c fakeCore) moveTasks(tx *gorm.DB, ids []int64, from, to int64) error {
	if err := tx.Model(&coremodel.Task{}).Where("id IN ?", ids).UpdateColumn("workspace_id", to).Error; err != nil {
		return err
	}
	for _, id := range ids {
		var t coremodel.Task
		if err := tx.First(&t, id).Error; err != nil {
			return err
		}
		if err := c.hooks.TaskMoved(tx, taskOf(t), from); err != nil {
			return err
		}
	}
	return nil
}

// SetWorkspaceShare changes a share's settings; holding back its tasks,
// shared until then, unshares them.
func (c fakeCore) SetWorkspaceShare(ctx context.Context, s teammodel.WorkspaceShare) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := bumpTeam(tx, s.TeamID); err != nil {
			return err
		}
		var old teammodel.WorkspaceShare
		if err := tx.Where("team_id = ? AND workspace_id = ?", s.TeamID, s.WorkspaceID).Take(&old).Error; err != nil {
			return err
		}
		if !old.HideTasks && s.HideTasks {
			if err := c.teamHooks.WorkspaceUnshared(tx, s.TeamID, s.WorkspaceID, s.UserID, teamT0); err != nil {
				return err
			}
		}
		return tx.Model(&teammodel.WorkspaceShare{}).Where("team_id = ? AND workspace_id = ?", s.TeamID, s.WorkspaceID).
			Updates(map[string]any{"hide_tasks": s.HideTasks, "hide_memory": s.HideMemory}).Error
	})
}

func (c fakeCore) DeleteWorkspaceShare(ctx context.Context, workspaceID, teamID, userID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := bumpTeam(tx, teamID); err != nil {
			return err
		}
		if err := c.teamHooks.WorkspaceUnshared(tx, teamID, workspaceID, userID, teamT0); err != nil {
			return err
		}
		return tx.Where("workspace_id = ? AND team_id = ?", workspaceID, teamID).Delete(&teammodel.WorkspaceShare{}).Error
	})
}

// RemoveTeamMember takes userID out of the team, then their shares.
func (c fakeCore) RemoveTeamMember(ctx context.Context, teamID, callerID, userID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := bumpTeam(tx, teamID); err != nil {
			return err
		}
		if err := tx.Where("team_id = ? AND user_id = ?", teamID, userID).Delete(&teammodel.TeamMember{}).Error; err != nil {
			return err
		}
		if err := c.teamHooks.MemberLeaving(tx, teamID, callerID, userID, teamT0); err != nil {
			return err
		}
		if err := tx.Where("team_id = ? AND user_id = ?", teamID, userID).Delete(&teammodel.WorkspaceShare{}).Error; err != nil {
			return err
		}
		return tx.Where("team_id = ? AND user_id = ?", teamID, userID).Delete(&teammodel.PanoDocShare{}).Error
	})
}

func (c fakeCore) DeleteTeam(ctx context.Context, teamID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := c.teamHooks.TeamDeleting(tx, teamID); err != nil {
			return err
		}
		for _, q := range []*gorm.DB{
			tx.Where("team_id = ?", teamID).Delete(&teammodel.TeamMember{}),
			tx.Where("team_id = ?", teamID).Delete(&teammodel.WorkspaceShare{}),
			tx.Where("team_id = ?", teamID).Delete(&teammodel.PanoDocShare{}),
			tx.Delete(&teammodel.Team{}, teamID),
		} {
			if q.Error != nil {
				return q.Error
			}
		}
		return nil
	})
}

func (c fakeCore) DeletePanoDocShare(ctx context.Context, docID, teamID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := tx.Where("doc_id = ? AND team_id = ?", docID, teamID).Delete(&teammodel.PanoDocShare{}).Error; err != nil {
			return err
		}
		return c.teamHooks.PanoDocUnshared(tx, teamID, docID)
	})
}

// DeletePanoDoc deletes the doc's row, then runs PanoDocDeleted, as
// AgentRQ does: Teams', registered first, takes its shares.
func (c fakeCore) DeletePanoDoc(ctx context.Context, docID int64) error {
	return c.change(ctx, func(tx *gorm.DB) error {
		if err := tx.Delete(&coremodel.PanoDoc{}, docID).Error; err != nil {
			return err
		}
		if err := tx.Where("doc_id = ?", docID).Delete(&teammodel.PanoDocShare{}).Error; err != nil {
			return err
		}
		return c.hooks.PanoDocDeleted(tx, docID)
	})
}

// CreateEventTrigger saves a trigger, as AgentRQ saves one once the add-on's
// check passed.
func (c fakeCore) CreateEventTrigger(ctx context.Context, t coremodel.EventTrigger) (coremodel.EventTrigger, error) {
	return t, c.db.WithContext(ctx).Create(&t).Error
}

var errTeamDB = errors.New("database unavailable")

var teamT0 = time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)

func openTeamDB(t *testing.T, d gorm.Dialector) *gorm.DB {
	t.Helper()
	db, err := columnstest.Open(d, &gorm.Config{TranslateError: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

// template is a SQLite file with AgentRQ's schema and the add-on's,
// migrated once: each test copies it, since migrating AgentRQ's every
// table takes seconds.
var template struct {
	once sync.Once
	path string
	err  error
}

// migratedFile is a copy of the template, at path.
func migratedFile(t *testing.T, path string) {
	t.Helper()
	copyFile(t, templateFile(t), path)
}

// templateFile is the template's path, made on the first call.
func templateFile(t *testing.T) string {
	t.Helper()
	template.once.Do(func() {
		dir, err := os.MkdirTemp("", "projectrepo")
		if err != nil {
			template.err = err
			return
		}
		template.path = filepath.Join(dir, "template.db")
		db, err := columnstest.Open(sqlite.Open("file:"+template.path), &gorm.Config{Logger: logger.Discard})
		if err != nil {
			template.err = err
			return
		}
		if template.err = teamtest.Migrate(db); template.err == nil {
			template.err = db.AutoMigrate(projectmodel.Models()...)
		}
		if s, err := db.DB(); err == nil {
			_ = s.Close()
		}
	})
	if template.err != nil {
		t.Fatal(template.err)
	}
	return template.path
}

// copyFile copies the database file from to to.
func copyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// seededFile is a migrated SQLite file a rig was seeded on once, beside the
// template, with what seeding returned: each test that asks gets a copy,
// since under the race detector seeding a rig takes several times as long
// as copying it.
type seededFile[T any] struct {
	name string
	once sync.Once
	path string
	seed T
	err  error
}

// db is a SQLite database of its own, a copy of the seeded file, and what
// seed returned when it seeded it.
func (f *seededFile[T]) db(t *testing.T, seed func(t *testing.T, db *gorm.DB) T) (*gorm.DB, T) {
	t.Helper()
	f.once.Do(func() {
		// Left set should seed fail the test that ran it.
		f.err = fmt.Errorf("seeding %s failed", f.name)
		path := filepath.Join(filepath.Dir(templateFile(t)), f.name+".db")
		migratedFile(t, path)
		db, err := columnstest.Open(sqlite.Open("file:"+path+"?_pragma=busy_timeout(5000)"), &gorm.Config{TranslateError: true, Logger: logger.Discard})
		if err != nil {
			t.Fatal(err)
		}
		v := seed(t, db)
		if s, err := db.DB(); err == nil {
			_ = s.Close()
		}
		f.path, f.seed, f.err = path, v, nil
	})
	if f.err != nil {
		t.Fatal(f.err)
	}
	path := filepath.Join(t.TempDir(), fmt.Sprintf("m%d.db", testIDs()))
	copyFile(t, f.path, path)
	return openTeamDB(t, sqlite.Open("file:"+path+"?_pragma=busy_timeout(5000)")), f.seed
}

// TestMain removes the template once the tests are done.
func TestMain(m *testing.M) {
	code := m.Run()
	if template.path != "" {
		_ = os.RemoveAll(filepath.Dir(template.path))
	}
	os.Exit(code)
}

// teamDBs is a migrated SQLite file, with the pragmas the app opens it with,
// and a database of its own on the Postgres AGENTRQ_TEST_POSTGRES_DSN names,
// when it is set.
func teamDBs(t *testing.T) map[string]*gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agentrq.db")
	migratedFile(t, path)
	dbs := map[string]*gorm.DB{"sqlite": openTeamDB(t, sqlite.Open("file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"))}
	if dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN"); dsn != "" {
		admin := openTeamDB(t, postgres.Open(dsn))
		name := fmt.Sprintf("teams_repo_%d", time.Now().UnixNano())
		if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { admin.Exec("DROP DATABASE " + name + " WITH (FORCE)") })
		dbs["postgres"] = openTeamDB(t, postgres.Open(dsn+" dbname="+name))
	}
	if db, ok := dbs["postgres"]; ok {
		if err := teamtest.Migrate(db); err != nil {
			t.Fatalf("postgres: migrate AgentRQ: %v", err)
		}
		if err := db.AutoMigrate(projectmodel.Models()...); err != nil {
			t.Fatalf("postgres: migrate: %v", err)
		}
	}
	return dbs
}

// memDB is a migrated SQLite database of its own, for the tests that make
// many.
func memDB(t *testing.T) *gorm.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), fmt.Sprintf("m%d.db", testIDs()))
	migratedFile(t, path)
	return openTeamDB(t, sqlite.Open("file:"+path+"?_pragma=busy_timeout(5000)"))
}

// actIDs numbers the activities the tests make, so none share an id.
var actIDs atomic.Int64

// act is a new activity row, made at teamT0, as the controller makes one.
func act() teammodel.TeamManagementActivity {
	return teammodel.TeamManagementActivity{ID: 1_000_000 + actIDs.Add(1), CreatedAt: teamT0}
}

// sharedIn is the team workspace "Shared" a new share goes into, as the
// controller makes one; its id comes from the activities' sequence, as the
// activity recording its creation takes it.
func sharedIn() teammodel.TeamWorkspace {
	return teammodel.TeamWorkspace{ID: 1_000_000 + actIDs.Add(1), Name: "Shared", NameKey: "shared", CreatedAt: teamT0, UpdatedAt: teamT0}
}

// testIDs is a fresh id from the activities' sequence, as the controller's
// generator gives one.
func testIDs() int64 { return 1_000_000 + actIDs.Add(1) }

// forEachTeamDB runs fn on each database, against a repository seeded with
// one team, 1 "core" at version 1, whose only member is user 10.
func forEachTeamDB(t *testing.T, fn func(t *testing.T, db *gorm.DB, r testRepo)) {
	for name, db := range teamDBs(t) {
		t.Run(name, func(t *testing.T) {
			r := newTestRepo(db)
			first := teammodel.TeamMember{ID: 1, TeamID: 1, UserID: 10, CreatedAt: teamT0}
			a := act()
			a.ActorUserID = 10
			if err := r.CreateTeam(context.Background(), teammodel.Team{ID: 1, Name: "core", CreatedAt: teamT0}, first, a); err != nil {
				t.Fatal(err)
			}
			fn(t, db, r)
		})
	}
}

// failTeamStatement makes the statement of kind on table fail with
// errTeamDB, after letting the first `skip` of them through.
func failTeamStatement(t *testing.T, db *gorm.DB, kind, table string, skip int) {
	t.Helper()
	var seen atomic.Int64
	fail := func(tx *gorm.DB) {
		if tx.Statement.Table == table && seen.Add(1) > int64(skip) {
			_ = tx.AddError(errTeamDB)
		}
	}
	name := fmt.Sprintf("test:team-fail-%s-%s", kind, table)
	var err error
	switch kind {
	case "create":
		err = db.Callback().Create().Before("gorm:create").Register(name, fail)
	case "update":
		err = db.Callback().Update().Before("gorm:update").Register(name, fail)
	case "delete":
		err = db.Callback().Delete().Before("gorm:delete").Register(name, fail)
	case "query":
		err = db.Callback().Query().Before("gorm:query").Register(name, fail)
	case "row":
		err = db.Callback().Row().Before("gorm:row").Register(name, fail)
	case "raw":
		// Exec has no table: every one after skip fails.
		err = db.Callback().Raw().Before("gorm:raw").Register(name, func(tx *gorm.DB) {
			if seen.Add(1) > int64(skip) {
				_ = tx.AddError(errTeamDB)
			}
		})
	}
	if err != nil {
		t.Fatalf("register: %v", err)
	}
}

// teamVersion is the team's version now; 0 when it is gone.
func teamVersion(db *gorm.DB, teamID int64) int64 {
	var vs []int64
	db.Model(&teammodel.Team{}).Where("id = ?", teamID).Pluck("version", &vs)
	if len(vs) == 0 {
		return 0
	}
	return vs[0]
}

// activities is the team's activity log, oldest first, one line each:
// "action actor [target user] [target email] [target workspace] details".
func activities(db *gorm.DB, teamID int64) []string {
	var rows []teammodel.TeamManagementActivity
	db.Where("team_id = ?", teamID).Order("created_at ASC, id ASC").Find(&rows)
	out := []string{}
	for _, a := range rows {
		line := fmt.Sprintf("%s %d", a.Action, a.ActorUserID)
		if a.TargetUserID != nil {
			line += fmt.Sprintf(" user:%d", *a.TargetUserID)
		}
		if a.TargetEmail != nil {
			line += " email:" + *a.TargetEmail
		}
		if a.TargetWorkspaceID != nil {
			line += fmt.Sprintf(" ws:%d", *a.TargetWorkspaceID)
		}
		out = append(out, line+" "+a.Details)
	}
	return out
}

// lastActivity is the newest line of activities.
func lastActivity(db *gorm.DB, teamID int64) string {
	all := activities(db, teamID)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}

// isConflict reports whether err is a version conflict at current.
func isConflict(err error, current int64) bool {
	var vc *coredb.TeamVersionConflict
	return errors.As(err, &vc) && vc.Current == current
}

// setKey gives the team its issue key, as a member setting it does.
func setKey(t *testing.T, db *gorm.DB, teamID int64, key string) {
	t.Helper()
	if err := db.Create(&projectmodel.TeamKey{TeamID: teamID, IssueKey: key}).Error; err != nil {
		t.Fatal(err)
	}
}

// keyOf is the team's issue key, "" for none.
func keyOf(db *gorm.DB, teamID int64) string {
	var keys []string
	db.Model(&projectmodel.TeamKey{}).Where("team_id = ?", teamID).Pluck("issue_key", &keys)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}
