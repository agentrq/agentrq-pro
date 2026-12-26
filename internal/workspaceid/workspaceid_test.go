// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package workspaceid

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// place is a workspace on a project, once, and entry a line that may name
// one.
type place struct {
	ID              int64
	ProjectID       int64 `gorm:"uniqueIndex:uk_place,priority:1"`
	WorkspaceID     int64 `gorm:"uniqueIndex:uk_place,priority:2"`
	TeamWorkspaceID int64
	CreatedAt       time.Time
}

// workspace is the server's.
type workspace struct{ ID int64 }

func (workspace) TableName() string { return "workspaces" }

type entry struct {
	ID            int64
	ByWorkspaceID *int64
}

var errDown = errors.New("database unavailable")

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "w.db")), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&workspace{}, &place{}, &entry{}); err != nil {
		t.Fatal(err)
	}
	return db
}

// rows are the places and entries, each by its id and the workspaces it
// names.
func rows(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var ps []place
	var es []entry
	if err := errors.Join(db.Order("id").Find(&ps).Error, db.Order("id").Find(&es).Error); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, p := range ps {
		out = append(out, fmt.Sprintf("%d:%d/%d", p.ID, p.WorkspaceID, p.TeamWorkspaceID))
	}
	for _, e := range es {
		by := "none"
		if e.ByWorkspaceID != nil {
			by = fmt.Sprint(*e.ByWorkspaceID)
		}
		out = append(out, fmt.Sprintf("e%d:%s", e.ID, by))
	}
	return strings.Join(out, " ")
}

// A workspace reset twice moves to its last id, from either of the first;
// one put on the project again since keeps the place of the later id, its
// owner's last word. A team workspace of the same id, and every other row,
// stays.
func TestColumns(t *testing.T) {
	resets := []addon.WorkspaceIDReset{{OldID: 100, NewID: 101}, {OldID: 300, NewID: 301}, {OldID: 101, NewID: 102}, {OldID: 7, NewID: 8}}
	t.Run("in order", func(t *testing.T) { testColumns(t, resets) })
	// As two instances whose clocks differ log them.
	slices.Reverse(resets)
	t.Run("in another order", func(t *testing.T) { testColumns(t, resets) })
}

func testColumns(t *testing.T, resets []addon.WorkspaceIDReset) {
	db := openDB(t)
	day := func(n int) time.Time { return time.Date(2026, 12, n, 9, 0, 0, 0, time.UTC) }
	first, mid, none := int64(100), int64(101), int64(0)
	for _, r := range []any{
		&place{ID: 1, ProjectID: 1, WorkspaceID: 100, TeamWorkspaceID: 100, CreatedAt: day(1)},
		&place{ID: 2, ProjectID: 1, WorkspaceID: 102, CreatedAt: day(3)}, // again, by its new id
		&place{ID: 3, ProjectID: 2, WorkspaceID: 101, CreatedAt: day(2)},
		&place{ID: 4, ProjectID: 1, WorkspaceID: 200, CreatedAt: day(1)},
		&place{ID: 5, ProjectID: 3, WorkspaceID: 300, TeamWorkspaceID: 300, CreatedAt: day(1)},
		&place{ID: 6, ProjectID: 4, WorkspaceID: 100, CreatedAt: day(1)},
		&place{ID: 7, ProjectID: 4, WorkspaceID: 101, CreatedAt: day(2)}, // again, between the two
		&entry{ID: 1, ByWorkspaceID: &first}, &entry{ID: 2, ByWorkspaceID: &mid}, &entry{ID: 3, ByWorkspaceID: &none}, &entry{ID: 4},
	} {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
	want := "2:102/0 3:102/0 4:200/0 5:301/300 7:102/0 e1:102 e2:102 e3:0 e4:none"
	for i := range 2 {
		if err := Columns(db, resets, &place{}, &entry{}); err != nil {
			t.Fatal(err)
		}
		if all := rows(t, db); all != want {
			t.Errorf("after run %d the rows are %s, want %s", i, all, want)
		}
	}
}

// A log that goes round, which no server writes, ends all the same.
func TestLatestEnds(t *testing.T) {
	if got := Latest([]addon.WorkspaceIDReset{{OldID: 1, NewID: 2}, {OldID: 2, NewID: 1}}); len(got) != 2 {
		t.Errorf("got %v", got)
	}
}

// A model that is none, a column that cannot be read and a row that cannot
// be moved each fail it.
func TestColumnsFails(t *testing.T) {
	resets := []addon.WorkspaceIDReset{{OldID: 100, NewID: 101}}
	for name, c := range map[string]struct {
		model any
		on    func(db *gorm.DB, fail func(*gorm.DB)) error
	}{
		"no model": {1, func(*gorm.DB, func(*gorm.DB)) error { return nil }},
		"reading": {&place{}, func(db *gorm.DB, f func(*gorm.DB)) error {
			return db.Callback().Query().Before("gorm:query").Register("t:q", f)
		}},
		"moving": {&place{}, func(db *gorm.DB, f func(*gorm.DB)) error {
			return db.Callback().Update().Before("gorm:update").Register("t:u", f)
		}},
	} {
		db := openDB(t)
		if err := errors.Join(db.Create(&place{ID: 1, WorkspaceID: 100}).Error, c.on(db, func(tx *gorm.DB) { _ = tx.AddError(errDown) })); err != nil {
			t.Fatal(err)
		}
		if err := Columns(db, resets, c.model); err == nil || (name != "no model" && !errors.Is(err, errDown)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Every reset ever logged is given, in one transaction, and none when none
// is; a log that cannot be read, or rows that cannot be moved, say so and
// leave all as it was.
func TestCatchUp(t *testing.T) {
	db := openDB(t)
	if err := errors.Join(db.Create(&place{ID: 1, WorkspaceID: 100}).Error, db.Create(&workspace{ID: 101}).Error); err != nil {
		t.Fatal(err)
	}
	one := []addon.WorkspaceIDReset{{OldID: 100, NewID: 101}}
	for _, c := range []struct {
		name          string
		resets        []addon.WorkspaceIDReset
		read, move    error
		want          error
		calls, landed int64
	}{
		{"the log failing", one, errDown, nil, ErrReadResets, 0, 100},
		{"none", nil, nil, nil, nil, 0, 100},
		{"the move failing", one, nil, errDown, ErrMoveRows, 1, 100},
		{"one", one, nil, nil, nil, 1, 101},
	} {
		var calls int64
		h := addon.Host{
			DB: func(ctx context.Context) *gorm.DB { return db.WithContext(ctx) },
			WorkspaceIDResets: func(_ context.Context, since time.Time) ([]addon.WorkspaceIDReset, error) {
				if !since.IsZero() {
					t.Errorf("%s: it read the log since %v", c.name, since)
				}
				return c.resets, c.read
			},
		}
		err := CatchUp(context.Background(), h, func(tx *gorm.DB, resets []addon.WorkspaceIDReset) error {
			calls++
			return errors.Join(Columns(tx, resets, &place{}), c.move)
		})
		var p place
		if e := db.First(&p, 1).Error; e != nil {
			t.Fatal(e)
		}
		if !errors.Is(err, c.want) || (c.want != nil && !errors.Is(err, errDown)) || calls != c.calls || p.WorkspaceID != c.landed {
			t.Errorf("%s: %v after %d moves, the workspace now %d; want %v, %d, %d", c.name, err, calls, p.WorkspaceID, c.want, c.calls, c.landed)
		}
	}
}

// A workspace reset again after the log was read moves to the id of that
// reset; one deleted, to the last it had, which nothing else has. Workspaces
// that cannot be read fail it.
func TestCatchUpOnAWorkspaceThatChangesMeanwhile(t *testing.T) {
	first, second := addon.WorkspaceIDReset{OldID: 100, NewID: 101}, addon.WorkspaceIDReset{OldID: 101, NewID: 102}
	for _, c := range []struct {
		name  string
		has   int64
		logs  [][]addon.WorkspaceIDReset
		want  int64
		reads int
	}{
		{"as logged", 101, [][]addon.WorkspaceIDReset{{first}}, 101, 1},
		{"reset again", 102, [][]addon.WorkspaceIDReset{{first}, {first, second}}, 102, 2},
		{"deleted", 0, [][]addon.WorkspaceIDReset{{first}}, 101, 3},
		{"reset again and deleted", 0, [][]addon.WorkspaceIDReset{{first}, {first, second}}, 102, 4},
	} {
		db := openDB(t)
		if err := errors.Join(db.Create(&place{ID: 1, WorkspaceID: 100}).Error, db.Create(&workspace{ID: max(c.has, 1)}).Error); err != nil {
			t.Fatal(err)
		}
		reads := 0
		h := addon.Host{
			DB: func(ctx context.Context) *gorm.DB { return db.WithContext(ctx) },
			WorkspaceIDResets: func(context.Context, time.Time) ([]addon.WorkspaceIDReset, error) {
				reads++
				return c.logs[min(reads, len(c.logs))-1], nil
			},
		}
		move := func(tx *gorm.DB, resets []addon.WorkspaceIDReset) error { return Columns(tx, resets, &place{}) }
		var p place
		if err := errors.Join(CatchUp(context.Background(), h, move), db.First(&p, 1).Error); err != nil || p.WorkspaceID != c.want || reads != c.reads {
			t.Errorf("%s: %v, the place is of %d after %d reads; want %d, %d", c.name, err, p.WorkspaceID, reads, c.want, c.reads)
		}
		if err := db.Migrator().DropTable(&workspace{}); err != nil {
			t.Fatal(err)
		}
		if err := CatchUp(context.Background(), h, move); !errors.Is(err, ErrMoveRows) {
			t.Errorf("%s: without the workspaces it gave %v", c.name, err)
		}
	}
}

// On Postgres, another instance's reset of a workspace being caught up on
// waits for it, so its hooks find the rows moved; any other change to the
// workspace does not.
func TestAResetWaitsForTheCatchUp(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := servertest.Start(t, servertest.Options{Config: config})
		if s.DB().Name() != "postgres" {
			t.Skip("SQLite takes one writer at a time")
		}
		s.AddUser(10, "Ada")
		s.AddWorkspace(101, 10, "alpha")
		h := addon.Host{
			DB: func(ctx context.Context) *gorm.DB { return s.DB().WithContext(ctx) },
			WorkspaceIDResets: func(context.Context, time.Time) ([]addon.WorkspaceIDReset, error) {
				return []addon.WorkspaceIDReset{{OldID: 100, NewID: 101}}, nil
			},
		}
		change := func(column string, to any) chan error {
			done := make(chan error, 1)
			go func() { done <- s.DB().Table("workspaces").Where("id = ?", 101).UpdateColumn(column, to).Error }()
			return done
		}
		var reset chan error
		if err := CatchUp(context.Background(), h, func(*gorm.DB, []addon.WorkspaceIDReset) error {
			select {
			case err := <-change("name", "beta"):
				if err != nil {
					t.Error(err)
				}
			case <-time.After(5 * time.Second):
				t.Error("a new name waited")
			}
			reset = change("id", 102)
			select {
			case err := <-reset:
				t.Errorf("the reset did not wait: %v", err)
			case <-time.After(300 * time.Millisecond):
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := <-reset; err != nil {
			t.Errorf("the reset: %v", err)
		}
	})
}
