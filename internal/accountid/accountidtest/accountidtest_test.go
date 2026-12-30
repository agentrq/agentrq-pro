// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountidtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// thing is a table with a column of every kind.
type thing struct {
	ID         int64 `gorm:"primaryKey;autoIncrement:false"`
	TeamID     int64 `gorm:"uniqueIndex:uk_things"`
	OwnerID    int64
	UserID     int64  `gorm:"uniqueIndex:uk_things"`
	InvitedBy  *int64 `gorm:"index"`
	Note       string
	Body       []byte
	Count      int
	Off        bool
	Status     uint8
	Rank       float64
	CreatedAt  time.Time
	EndedAt    *time.Time
	KeepUserID int64 `gorm:"-"`
}

func (thing) TableName() string { return "things" }

// named is what thing's columns hold.
func named() Columns {
	return Columns{
		Accounts: []string{"things.user_id", "things.invited_by"},
		Unique:   []string{"things.user_id"},
		Others:   map[string]string{"things.id": "its own", "things.team_id": "a team", "things.owner_id": "a company", "things.note": "a person's words", "things.body": "a file"},
	}
}

// Every id and text of a model is named, or is a problem: one that is not,
// one named that is not there or is moved by its name, and an account not
// listed, or not as unique.
func TestProblems(t *testing.T) {
	models := []any{&thing{}}
	if got := Problems(models, named()); len(got) != 0 {
		t.Errorf("all named, the problems are %q", got)
	}
	for name, c := range map[string]struct {
		change func(c *Columns)
		want   string
	}{
		"an id nobody named":          {func(c *Columns) { delete(c.Others, "things.owner_id") }, "things.owner_id may name an account"},
		"a text nobody named":         {func(c *Columns) { delete(c.Others, "things.note") }, "things.note may name an account"},
		"bytes nobody named":          {func(c *Columns) { delete(c.Others, "things.body") }, "things.body may name an account"},
		"a column that is not there":  {func(c *Columns) { c.Others["things.gone"] = "nothing" }, "things.gone is no id or text"},
		"an account named another id": {func(c *Columns) { c.Others["things.user_id"] = "a robot" }, "things.user_id is no id or text"},
		"an account not listed":       {func(c *Columns) { c.Accounts = c.Accounts[:1] }, `the accounts are ["things.invited_by" "things.user_id"], want ["things.user_id"]`},
		"a unique one not listed":     {func(c *Columns) { c.Unique = nil }, "the accounts in a unique index are"},
	} {
		c0 := named()
		c.change(&c0)
		if got := Problems(models, c0); len(got) != 1 || !strings.HasPrefix(got[0], c.want) {
			t.Errorf("%s: the problems are %q, want %q", name, got, c.want)
		}
	}
	if got := Problems([]any{7}, Columns{}); len(got) != 1 {
		t.Errorf("no model at all: the problems are %q", got)
	}
}

// An account id is one whatever its type: one that would not move says so.
// Nor may an account be in a unique index over some rows only.
func TestProblemsOfAnAccountThatWouldNotMoveRight(t *testing.T) {
	type odd struct {
		ID          int64  `gorm:"primaryKey;autoIncrement:false"`
		OwnerUserID int    `gorm:"column:owner_user_id"`
		SeenBy      uint32 `gorm:"column:seen_by"`
		UserID      int64  `gorm:"uniqueIndex:uk_odd,where:ended = false"`
		TeamID      int64  `gorm:"uniqueIndex:uk_odd"`
		Ended       bool
	}
	got := Problems([]any{&odd{}}, Columns{
		Accounts: []string{"odds.user_id"}, Unique: []string{"odds.user_id"},
		Others: map[string]string{"odds.id": "its own", "odds.team_id": "a team"},
	})
	want := []string{"odds.owner_user_id may name an account", "odds.seen_by may name an account", "odds.user_id is in a unique index over some rows only"}
	if len(got) != len(want) {
		t.Fatalf("the problems are %q, want %q", got, want)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("the problem is %q, want %q", got[i], want[i])
		}
	}
}

// Two servers started on one database are one server started again.
func TestOnEachDatabaseKeepsItsRowsBetweenServers(t *testing.T) {
	OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		t.Run("first", func(t *testing.T) { AddUser(t, servertest.Start(t, servertest.Options{Config: config}), 7, "Ada") })
		t.Run("again", func(t *testing.T) {
			var name string
			if err := servertest.Start(t, servertest.Options{Config: config}).DB().Table("users").Where("id = 7").Pluck("name", &name).Error; err != nil || name != "Ada" {
				t.Errorf("started again, account 7 is %q, %v", name, err)
			}
		})
	})
}

// Without a Postgres to test on, only SQLite is run.
func TestOnEachDatabaseWithoutPostgres(t *testing.T) {
	t.Setenv(postgresEnv, "")
	ran := 0
	OnEachDatabase(t, func(*testing.T, map[string]string) { ran++ })
	if ran != 1 {
		t.Errorf("ran %d times", ran)
	}
}

// dry is a database that runs no statement.
type dry struct{ gorm.Dialector }

func (d dry) Initialize(db *gorm.DB) error {
	db.DryRun = true
	return d.Dialector.Initialize(db)
}

// With a Postgres, each test has a new database on it.
func TestOnEachDatabaseMakesAPostgresOfItsOwn(t *testing.T) {
	real := openPostgres
	t.Cleanup(func() { openPostgres = real })
	openPostgres = func(string) gorm.Dialector { return dry{sqlite.Open(":memory:")} }
	t.Setenv(postgresEnv, "host=db")
	var got []string
	OnEachDatabase(t, func(_ *testing.T, config map[string]string) { got = append(got, config["postgres"]) })
	if len(got) != 2 || got[0] != "" || !strings.HasPrefix(got[1], `enabled: true
dsn: "host=db dbname=accountid_`) {
		t.Errorf("the Postgres configs are %q", got)
	}
}

// failed is a test that records its failure.
type failed struct {
	testing.TB
	with []any
}

func (f *failed) Helper()           {}
func (f *failed) Fatal(args ...any) { f.with = args }

func TestMust(t *testing.T) {
	f := &failed{}
	must(f, nil)
	if f.with != nil {
		t.Errorf("no error failed the test with %v", f.with)
	}
	boom := errors.New("boom")
	if must(f, boom); len(f.with) != 1 || f.with[0] != boom {
		t.Errorf("an error failed the test with %v", f.with)
	}
}

// A reset moves the server's own rows, logs itself and runs the hooks, or
// does nothing at all.
func TestResetAccount(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	must(t, err)
	sqlDB, err := db.DB()
	must(t, err)
	sqlDB.SetMaxOpenConns(1)
	must(t, peopletest.Migrate(db))
	must(t, db.Exec("CREATE TABLE addon_x_things (user_id integer)").Error)
	must(t, db.Exec("INSERT INTO addon_x_things VALUES (42)").Error)
	must(t, db.Exec("CREATE TABLE notes (author_user_id integer, chat_user_id text)").Error)
	must(t, db.Exec("INSERT INTO notes VALUES (42, '42')").Error)
	must(t, db.Table("users").Create(map[string]any{"id": 42, "email": "root@example.com"}).Error)
	must(t, db.Table("workspaces").Create(map[string]any{"id": 5, "user_id": 42}).Error)
	state := func() []int64 {
		var user, owner, logged int64
		must(t, errors.Join(db.Table("users").Select("id").Scan(&user).Error, db.Table("workspaces").Select("user_id").Scan(&owner).Error,
			db.Table("account_id_resets").Count(&logged).Error))
		return []int64{user, owner, logged}
	}
	refused := errors.New("refused")
	hook := func(err error) addon.Hooks {
		return addon.Hooks{AccountIDReset: func(*gorm.DB, int64, int64) error { return err }}
	}
	if err := ResetAccount(db, 42, 1, hook(nil), hook(refused)); !errors.Is(err, refused) || !slices.Equal(state(), []int64{42, 42, 0}) {
		t.Errorf("a hook refusing: %v, and the server's rows are %v", err, state())
	}
	// An add-on with no hook has nothing to move.
	must(t, ResetAccount(db, 42, 1, hook(nil), addon.Hooks{}))
	if !slices.Equal(state(), []int64{1, 1, 1}) {
		t.Errorf("reset, the server's rows are %v", state())
	}
	var author, addOns int64
	var chat string
	must(t, errors.Join(db.Table("notes").Select("author_user_id").Scan(&author).Error, db.Table("notes").Select("chat_user_id").Scan(&chat).Error,
		db.Table("addon_x_things").Select("user_id").Scan(&addOns).Error))
	if author != 1 || chat != "42" || addOns != 42 {
		t.Errorf("a column ending _user_id names %d, another service's text %q, and the add-on's, which its hook moves, %d", author, chat, addOns)
	}
	// Where an add-on keeps the accounts there is no users table to move.
	must(t, db.Migrator().DropTable("users"))
	must(t, ResetAccount(db, 1, 42))
	var owner int64
	if err := db.Table("workspaces").Select("user_id").Scan(&owner).Error; err != nil || owner != 42 {
		t.Errorf("without a users table the workspace is %d's, %v", owner, err)
	}
}

// Rows and Diff tell every change of a row, and nothing else.
func TestDiff(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open("file:"+t.TempDir()+"/d.db"), &gorm.Config{Logger: logger.Discard})
	must(t, err)
	must(t, db.AutoMigrate(&thing{}))
	must(t, db.Create(&[]thing{{ID: 1, UserID: 42}, {ID: 2, UserID: 7}}).Error)
	models := []any{&thing{}}
	before, err := Rows(db, models)
	must(t, err)
	must(t, db.Exec("UPDATE things SET note = 'x' WHERE id = 1").Error)
	after, err := Rows(db, models)
	must(t, err)
	if d := Diff(before, before); len(d) != 0 {
		t.Errorf("nothing changed, and the difference is %q", d)
	}
	if d := Diff(before, after); len(d) != 2 || !strings.HasPrefix(d[0], "+ things ") || !strings.HasPrefix(d[1], "- things ") {
		t.Errorf("one row changed, and the difference is %q", d)
	}
}

// A reset is seen by an add-on on, off, without a license and not linked:
// its hook runs in the first three, and the log is there for the last.
func TestSigningIn(t *testing.T) {
	names := func(addOns []addon.AddOn) (out []string) {
		for _, a := range addOns {
			out = append(out, a.Name)
		}
		return out
	}
	x, signs := addon.AddOn{Name: "x"}, addon.AddOn{Name: "signs", SignsIn: true}
	for _, c := range []struct{ given, want []addon.AddOn }{
		{nil, []addon.AddOn{addontest.SignInAddOn()}},
		{[]addon.AddOn{x}, []addon.AddOn{x, addontest.SignInAddOn()}},
		{[]addon.AddOn{x, signs}, []addon.AddOn{x, signs}},
	} {
		if got := names(SigningIn(c.given...)); !slices.Equal(got, names(c.want)) {
			t.Errorf("%v: the server's add-ons are %v", names(c.given), got)
		}
	}
}

func TestOnEveryServer(t *testing.T) {
	var heard, starts []string
	on := addon.AddOn{
		Name: "x", Block: "x", Models: []any{&xThing{}},
		Hooks: addon.Hooks{AccountIDReset: func(_ *gorm.DB, oldID, newID int64) error {
			heard = append(heard, fmt.Sprint(oldID, newID))
			return nil
		}},
		Build: func(h addon.Host) (addon.Parts, error) {
			return addon.Parts{Start: func(ctx context.Context) error {
				resets, err := h.AccountIDResets(ctx, time.Time{})
				starts = append(starts, fmt.Sprint(len(resets)))
				return err
			}}, nil
		},
	}
	needs := addon.AddOn{Name: "y", Block: "y", Hooks: on.Hooks, Build: func(addon.Host) (addon.Parts, error) { return addon.Parts{}, nil }}
	t.Setenv(postgresEnv, "")
	var got []string
	Reset{AddOn: on, Needs: []addon.AddOn{needs}, Root: 42,
		Before: func(t *testing.T, s *servertest.Server, dir string) {
			heard, starts = nil, nil
			AddUser(t, s, 42, "Root")
			if _, err := os.Stat(filepath.Join(dir, "agentrq.db")); err != nil || !s.DB().Migrator().HasTable("addon_x_things") {
				t.Errorf("the server's folder: %v, and the add-on's table is not there", err)
			}
		},
		After: func(t *testing.T, s *servertest.Server) {
			var users []int64
			must(t, s.DB().Table("account_id_resets").Pluck("new_id", &users).Error)
			got = append(got, fmt.Sprint(users, heard, starts))
		}}.OnEveryServer(t)
	if want := []string{"[1] [42 1 42 1] [1 1]", "[1] [42 1 42 1] [1]", "[1] [42 1 42 1] [1]", "[1] [] [1]"}; !slices.Equal(got, want) {
		t.Errorf("the servers saw %q, want %q", got, want)
	}
}

// A workspace is reset on a server with the add-on on, off and not linked: its
// hook runs in the first two, and it is on in the servers before and after.
func TestWorkspaceResetOnEveryServer(t *testing.T) {
	var heard, starts int
	on := addon.AddOn{
		Name: "x", Block: "x",
		Hooks: addon.Hooks{WorkspaceIDReset: func(*gorm.DB, int64, int64, int64) error { heard++; return nil }},
		Build: func(addon.Host) (addon.Parts, error) { starts++; return addon.Parts{}, nil },
	}
	t.Setenv(postgresEnv, "")
	var got []string
	WorkspaceReset{AddOns: []addon.AddOn{on}, User: 42, Workspace: 100,
		Before: func(t *testing.T, s *servertest.Server) {
			heard, starts = 0, 1 // this server's
			s.AddUser(42, "Ada")
			s.AddWorkspace(100, 42, "alpha")
		},
		After: func(t *testing.T, s *servertest.Server, now int64) {
			var ids []int64
			must(t, s.DB().Table("workspaces").Pluck("id", &ids).Error)
			got = append(got, fmt.Sprint(slices.Equal(ids, []int64{now}) && now != 100, heard, starts))
		}}.OnEveryServer(t)
	if want := []string{"true 1 3", "true 1 2", "true 0 2"}; !slices.Equal(got, want) {
		t.Errorf("the servers saw %q, want %q", got, want)
	}
	if _, err := newID(500, "down"); err == nil || !strings.Contains(err.Error(), "500 down") {
		t.Errorf("a reset that failed gave %v", err)
	}
}

type xThing struct {
	ID int64
}

func (xThing) TableName() string { return "addon_x_things" }
