// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authz_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authz"
	"github.com/agentrq/agentrq-pro/authz/internal/controller"
	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/mapper"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq-pro/authz/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

const (
	ada, bob, stranger = int64(7), int64(8), int64(9)
	adas, bobs         = int64(70), int64(80) // their organizations
)

var ctx = context.Background()

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// onEachDatabase runs run on SQLite, and on Postgres when
// AGENTRQ_TEST_POSTGRES_DSN names one, with the server's tables, the sign-in
// add-on's and this one's, and Ada and Bob in an organization each. SQLite's
// DSN is an operator's own, without _txlock=immediate.
func onEachDatabase(t *testing.T, run func(t *testing.T, db *gorm.DB)) {
	quiet := &gorm.Config{Logger: logger.Discard, TranslateError: true}
	start := func(t *testing.T, d gorm.Dialector) {
		db, err := columnstest.Open(d, quiet)
		must(t, err)
		conns, err := db.DB()
		must(t, err)
		t.Cleanup(func() { _ = conns.Close() })
		must(t, addontest.Migrate(db), db.AutoMigrate(authn.AddOn.Models...), db.AutoMigrate(&model.Relation{}, &model.Fill{}))
		for user, org := range map[int64]int64{ada: adas, bob: bobs} {
			must(t, db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (?, ?, ?, 'Personal', 1)", org, time.Now(), time.Now()).Error,
				join(db, user, org, user))
		}
		run(t, db)
	}
	t.Run("sqlite", func(t *testing.T) {
		start(t, sqlite.Open("file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(OFF)"))
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("AGENTRQ_TEST_POSTGRES_DSN is not set")
		}
		admin, err := columnstest.Open(postgres.Open(dsn), quiet)
		must(t, err)
		name := fmt.Sprintf("authz_repo_%d", time.Now().UnixNano())
		must(t, admin.Exec("CREATE DATABASE "+name).Error)
		t.Cleanup(func() {
			admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
			conns, _ := admin.DB()
			_ = conns.Close()
		})
		start(t, postgres.Open(dsn+" dbname="+name))
	})
}

// join makes the membership id of an account in an organization.
func join(db *gorm.DB, id, org, user int64) error {
	return db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 1)", id, time.Now(), org, user).Error
}

// insert makes an object as a release without this add-on does: with no
// relation.
func insert(db *gorm.DB, k kind, id, owner int64) error {
	row := map[string]any{"id": id, "user_id": owner, "created_at": time.Now(), "updated_at": time.Now()}
	switch k.table {
	case "hooks":
		for _, c := range []string{"version", "blob_key", "manifest"} {
			row[c] = "x"
		}
		row["name"], row["sha256"], row["size_bytes"], row["abi_version"], row["enabled"] = fmt.Sprint("h", id), "x", 1, 1, true
	case "hook_registrations":
		for _, c := range []string{"name", "token_hash", "inputs", "routes"} {
			row[c] = "x"
		}
		row["hook_id"], row["enabled"] = 1, true
	case "skills", "events", "workflows":
		row["name"] = fmt.Sprint("n", id)
	}
	return db.Table(k.table).Create(row).Error
}

// kind is a type of object: the server's name for it, how its relations are
// stored, and the server's table its rows are in.
type kind struct {
	of     addon.ObjectType
	stored model.ObjectType
	table  string
}

var kinds = []kind{
	{addon.ObjectWorkspace, model.ObjectWorkspace, "workspaces"},
	{addon.ObjectMachine, model.ObjectMachine, "machines"},
	{addon.ObjectPano, model.ObjectPano, "pano_docs"},
	{addon.ObjectSkill, model.ObjectSkill, "skills"},
	{addon.ObjectEvent, model.ObjectEvent, "events"},
	{addon.ObjectWorkflow, model.ObjectWorkflow, "workflows"},
	{addon.ObjectHook, model.ObjectHook, "hooks"},
	{addon.ObjectHookRegistration, model.ObjectHookRegistration, "hook_registrations"},
}

// hooks are what the server calls in a transaction of its own.
var hooks = authz.AddOn.Hooks

// objects asks what the tests ask of the controller's steps and the
// repository's together.
type objects struct{ repository.Repository }

func (o objects) CatchUp(ctx context.Context) (entity.Counts, error) {
	return controller.RelateAll(ctx, o.Repository)
}

func (o objects) RelateOwners(ctx context.Context, t model.ObjectType, id int64) (int64, error) {
	// The controller takes the server's name for the type.
	var of entity.ObjectType
	for _, k := range kinds {
		if k.stored == t {
			of = entity.ObjectType(k.of)
		}
	}
	return controller.RelateOwners(ctx, o.Repository, of, id)
}

func (o objects) IsMember(ctx context.Context, userID int64, t model.ObjectType, id int64) (bool, error) {
	return o.GetMembership(ctx, userID, userID, t, id)
}

func (o objects) IsOwners(ctx context.Context, userID int64, t model.ObjectType, id int64) (bool, error) {
	n, err := o.CountOwned(ctx, userID, userID, t, id)
	return n > 0, err
}

func repo(db *gorm.DB) objects {
	return objects{repository.New(func(context.Context) *gorm.DB { return db })}
}

// Every type of the server's is known, under a number of its own that never
// changes.
func TestEveryTypeIsKnown(t *testing.T) {
	want := map[addon.ObjectType]model.ObjectType{
		"workspace": 1, "machine": 2, "pano": 3, "skill": 4, "event": 5, "workflow": 6, "hook": 7, "hookRegistration": 8,
	}
	if len(entity.ObjectTypes) != len(want) || len(addon.ObjectTypes()) != len(want) || len(kinds) != len(want) {
		t.Errorf("%d types for the server's %d, and %d are expected", len(entity.ObjectTypes), len(addon.ObjectTypes()), len(want))
	}
	for _, of := range addon.ObjectTypes() {
		stored := mapper.ObjectTypeToModel(entity.ObjectType(of))
		if stored != want[of] || !slices.Contains(entity.ObjectTypes, entity.ObjectType(of)) || !slices.Contains(kinds, kind{of, stored, stored.Table()}) {
			t.Errorf("%s is stored as %d, in %q", of, stored, stored.Table())
		}
	}
}

// relations are every relation, as "type:object:organization", by type and
// object.
func relations(t testing.TB, db *gorm.DB) []string {
	t.Helper()
	var rows []model.Relation
	must(t, db.Order("object_type, object_id").Find(&rows).Error)
	out := make([]string, len(rows))
	for i, r := range rows {
		if r.ID == 0 || r.CreatedAt.IsZero() {
			t.Errorf("a relation without an id or a time: %+v", r)
		}
		out[i] = fmt.Sprintf("%d:%d:%d", r.ObjectType, r.ObjectID, r.OrganizationID)
	}
	return out
}

func wantRelations(t testing.TB, db *gorm.DB, want ...string) {
	t.Helper()
	if got := relations(t, db); !slices.Equal(got, want) {
		t.Errorf("the relations are %q, want %q", got, want)
	}
}

func TestAnUnknownType(t *testing.T) {
	r := repo(nil)
	_, member := r.IsMember(ctx, ada, 9, 1)
	_, relate := r.RelateOwners(ctx, 9, 1)
	_, owners := r.IsOwners(ctx, ada, 9, 1)
	if !errors.Is(member, repository.ErrObjectType) || !errors.Is(relate, repository.ErrObjectType) || !errors.Is(owners, repository.ErrObjectType) {
		t.Errorf("%v; %v", member, relate)
	}
	if err := hooks.ObjectCreated(&gorm.DB{Statement: &gorm.Statement{Context: ctx}}, addon.Object{Type: "project", ID: 1, UserID: ada}); err != nil {
		t.Errorf("an object of a type of a later release could not be made: %v", err)
	}
}

func TestIsMember(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		// Ada's account in Bob's organization, apart from her own.
		const atBobs = int64(557)
		for _, k := range kinds {
			must(t, insert(db, k, 100, atBobs), db.Create(&model.Relation{CreatedAt: time.Now(), OrganizationID: bobs, ObjectType: k.stored, ObjectID: 100}).Error)
		}
		must(t, join(db, 555, bobs, stranger), join(db, 556, adas, bob))
		// No account in it until she joins: that she is in another is nothing.
		for _, k := range kinds {
			for _, user := range []int64{ada, bob, stranger} {
				if got, err := repo(db).GetMembership(ctx, user, atBobs, k.stored, 100); got || !errors.Is(err, repository.ErrNotFound) {
					t.Errorf("%s, of an account in no organization, for %d: %v, %v", k.of, user, got, err)
				}
			}
		}
		must(t, join(db, atBobs, bobs, ada))
		for _, k := range kinds {
			for user, want := range map[int64]bool{ada: true, bob: false, stranger: false, 1234: false} {
				if got, err := repo(db).GetMembership(ctx, user, atBobs, k.stored, 100); got != want || err != nil {
					t.Errorf("%s, account %d: %v, %v", k.of, user, got, err)
				}
			}
			if _, err := repo(db).GetMembership(ctx, ada, atBobs, k.stored, 101); !errors.Is(err, repository.ErrNotFound) {
				t.Errorf("%s with no relation: %v", k.of, err)
			}
		}
		// From her own account it is not to be had.
		for _, k := range kinds {
			if got, err := repo(db).GetMembership(ctx, ada, ada, k.stored, 100); got || err != nil {
				t.Errorf("%s, from another account of hers: %v, %v", k.of, got, err)
			}
		}
		// The same id is another object under another type.
		must(t, db.Model(&model.Relation{}).Where("object_type = ?", model.ObjectMachine).Update("organization_id", adas).Error)
		for of, want := range map[model.ObjectType]bool{model.ObjectWorkspace: true, model.ObjectMachine: false, model.ObjectPano: true} {
			got, err := repo(db).GetMembership(ctx, ada, atBobs, of, 100)
			if got != want || (err != nil) == want {
				t.Errorf("Ada and the %d with the machine's id: %v, %v", of, got, err)
			}
		}
	})
}

// Without a relation an object is its owner's: not of who else is in their
// organization.
func TestIsOwners(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, join(db, 555, bobs, ada), join(db, 556, adas, stranger))
		for _, k := range kinds {
			must(t, insert(db, k, 100, ada), insert(db, k, 101, 1234))
			for user, want := range map[int64]bool{ada: true, bob: false, stranger: false, 1234: false} {
				if got, err := repo(db).IsOwners(ctx, user, k.stored, 100); got != want || err != nil {
					t.Errorf("%s, account %d: %v, %v", k.of, user, got, err)
				}
			}
			for user, want := range map[int64]bool{1234: true, ada: false} {
				if got, err := repo(db).IsOwners(ctx, user, k.stored, 101); got != want || err != nil {
					t.Errorf("%s of a person without an organization, account %d: %v, %v", k.of, user, got, err)
				}
			}
			if got, err := repo(db).IsOwners(ctx, ada, k.stored, 102); got || err != nil {
				t.Errorf("%s that is not there: %v, %v", k.of, got, err)
			}
		}
	})
}

// The owner's objects get their Personal organization, not another they are
// in, and nobody else's objects get any.
func TestRelateOwners(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, join(db, 555, bobs, ada), join(db, 556, adas, stranger))
		for _, k := range kinds {
			must(t, insert(db, k, 100, ada), insert(db, k, 200, bob))
		}
		must(t, insert(db, kinds[0], 300, stranger), insert(db, kinds[6], 400, 0))
		if n, err := repo(db).RelateOwners(ctx, model.ObjectPano, 100); n != 8 || err != nil {
			t.Fatalf("made %d, %v", n, err)
		}
		want := []string{"1:100:70", "2:100:70", "3:100:70", "4:100:70", "5:100:70", "6:100:70", "7:100:70", "8:100:70"}
		wantRelations(t, db, want...)
		if n, err := repo(db).RelateOwners(ctx, model.ObjectPano, 100); n != 0 || err != nil {
			t.Errorf("again: made %d, %v", n, err)
		}
		// A person with none of their own, whose things are not another's they
		// are in; one that is gone; and nobody.
		if n, err := repo(db).RelateOwners(ctx, model.ObjectWorkspace, 300); n != 0 || err != nil {
			t.Errorf("no organization: made %d, %v", n, err)
		}
		for what, id := range map[string]int64{"not there": 999, "built in": 400, "no id": 0} {
			if _, err := repo(db).RelateOwners(ctx, model.ObjectHook, id); !errors.Is(err, controller.ErrNoObject) {
				t.Errorf("%s: %v", what, err)
			}
		}
		wantRelations(t, db, want...)
	})
}

// What is not there is refused as another's is, so an answer never tells the
// two apart. A built-in, which is nobody's, is everybody's to ask about.
func TestCheckOfWhatIsNotThere(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		c := controller.New(controller.Params{Repository: repo(db).Repository, Now: time.Now,
			Count: func(context.Context, addon.Count) {}})
		check := func(user int64, k kind, id int64) bool {
			got, err := c.Check(ctx, entity.Request{UserID: user, ObjectType: entity.ObjectType(k.of), ObjectID: id})
			must(t, err)
			return got
		}
		for _, k := range kinds {
			must(t, insert(db, k, 100, ada))
			if !check(ada, k, 100) || check(bob, k, 100) {
				t.Errorf("%s: Ada's is not hers alone", k.of)
			}
			for _, id := range []int64{0, 999} {
				if check(ada, k, id) || check(bob, k, id) {
					t.Errorf("%s %d, which is not there, is not refused", k.of, id)
				}
			}
		}
		must(t, db.Table("sessions").Create(map[string]any{"id": 1, "user_id": ada, "machine_id": 100, "workspace_id": 998,
			"kind": "claude-code", "status": "exited", "created_at": time.Now(), "updated_at": time.Now()}).Error)
		if !check(ada, kinds[0], 998) || check(bob, kinds[0], 998) {
			t.Error("a workspace gone, with a session of Ada's, is not hers alone")
		}
		must(t, insert(db, kinds[6], 400, 0))
		if !check(bob, kinds[6], 400) {
			t.Error("a built-in hook is refused")
		}
	})
}

// The first start fills the table, and a later one repairs what an older
// release did meanwhile: made, deleted, a workspace's id reset. What is right
// stays as it is.
func TestCatchUp(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for _, k := range kinds {
			must(t, insert(db, k, 100, ada), insert(db, k, 200, bob))
		}
		// Of nobody with an organization: a deleted account's, and a built-in.
		must(t, insert(db, kinds[0], 300, stranger), insert(db, kinds[6], 400, 0))
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 16, Related: 16, Created: 16, First: true}) {
			t.Fatalf("%+v, %v", c, err)
		}
		first := relations(t, db)
		if len(first) != 16 || first[0] != "1:100:70" || first[1] != "1:200:80" || first[15] != "8:200:80" {
			t.Fatalf("the relations are %q", first)
		}
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 16, Related: 16}) {
			t.Errorf("again: %+v, %v", c, err)
		}
		wantRelations(t, db, first...)

		// One of Ada's names Bob's organization, which she has joined since: her
		// own account is not in it.
		must(t, join(db, 555, bobs, ada), db.Exec("UPDATE addon_authz_relations SET organization_id = 80 WHERE object_type = 2 AND object_id = 100").Error,
			db.Exec("UPDATE workspaces SET id = 101 WHERE id = 100").Error,
			db.Exec("DELETE FROM machines WHERE id = 200").Error,
			insert(db, kinds[1], 201, bob),
			// Its organization is not there.
			db.Exec("UPDATE addon_authz_relations SET organization_id = 71 WHERE object_type = 3 AND object_id = 100").Error)
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 16, Related: 16, Created: 4, Deleted: 4}) {
			t.Errorf("after an older release: %+v, %v", c, err)
		}
		want := slices.Clone(first)
		want[0], want[3] = "1:101:70", "2:201:80"
		wantRelations(t, db, want...)
	})
}

// failNth fails the nth statement of kind op from now with err, once.
func failNth(t *testing.T, db *gorm.DB, op string, n int, err error) {
	t.Helper()
	fail := func(tx *gorm.DB) {
		if !tx.DryRun {
			if n--; n == 0 {
				_ = tx.AddError(err)
			}
		}
	}
	const name = "authz:fail"
	on := db.Callback()
	switch op {
	case "raw":
		must(t, on.Raw().Before("gorm:raw").Register(name, fail))
		t.Cleanup(func() { _ = on.Raw().Remove(name) })
	case "delete":
		must(t, on.Delete().Before("gorm:delete").Register(name, fail))
		t.Cleanup(func() { _ = on.Delete().Remove(name) })
	case "row":
		must(t, on.Row().Before("gorm:row").Register(name, fail))
		t.Cleanup(func() { _ = on.Row().Remove(name) })
	case "create":
		must(t, on.Create().Before("gorm:create").Register(name, fail))
		t.Cleanup(func() { _ = on.Create().Remove(name) })
	default:
		must(t, on.Query().Before("gorm:query").Register(name, fail))
		t.Cleanup(func() { _ = on.Query().Remove(name) })
	}
}

// conflict is how Postgres says that another transaction was first.
type conflict string

func (c conflict) Error() string    { return "SQLSTATE " + string(c) }
func (c conflict) SQLState() string { return string(c) }

// A CatchUp that fails anywhere changes nothing; one that only met another
// instance's writes starts over.
func TestCatchUpFails(t *testing.T) {
	down := errors.New("down")
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for _, k := range kinds {
			must(t, insert(db, k, 100, ada))
		}
		// Of a type of a later release, which none of this is about.
		must(t, db.Create(&model.Relation{CreatedAt: time.Now(), OrganizationID: 71, ObjectType: 9, ObjectID: 5}).Error)
		for _, f := range []struct {
			op string
			n  int
		}{{"query", 1}, {"delete", 1}, {"delete", 3}, {"raw", 2}, {"row", 2}, {"create", 1}} {
			t.Run(fmt.Sprint(f.op, f.n), func(t *testing.T) {
				failNth(t, db, f.op, f.n, down)
				if c, err := repo(db).CatchUp(ctx); !errors.Is(err, down) || c.First == errors.Is(err, controller.ErrFillUnread) || errors.Is(err, controller.ErrFillUnread) != (f.op == "query" && f.n == 1) {
					t.Errorf("%+v, %v", c, err)
				}
			})
			wantRelations(t, db, "9:5:71")
		}
		for _, code := range []string{"40001", "40P01"} {
			t.Run(code, func(t *testing.T) {
				failNth(t, db, "raw", 8, conflict(code))
				if c, err := repo(db).CatchUp(ctx); err != nil || c.Related != 8 {
					t.Errorf("%+v, %v", c, err)
				}
			})
			must(t, db.Exec("DELETE FROM addon_authz_relations").Error)
		}
		t.Run("another code", func(t *testing.T) {
			failNth(t, db, "raw", 1, conflict("42501"))
			if c, err := repo(db).CatchUp(ctx); err == nil || c.First {
				t.Errorf("%+v, %v: started over for an error that stays, or as the first", c, err)
			}
		})
	})
}

// swallow has the database drop each new relation of a machine's without a
// word, as an operator's trigger might.
func swallow(t *testing.T, db *gorm.DB) {
	t.Helper()
	if db.Name() == "postgres" {
		must(t, db.Exec("CREATE FUNCTION swallow() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN IF NEW.object_type = 2 THEN RETURN NULL; END IF; RETURN NEW; END'").Error,
			db.Exec("CREATE TRIGGER swallow BEFORE INSERT ON addon_authz_relations FOR EACH ROW EXECUTE FUNCTION swallow()").Error)
		return
	}
	must(t, db.Exec("CREATE TRIGGER swallow BEFORE INSERT ON addon_authz_relations WHEN NEW.object_type = 2 BEGIN SELECT RAISE(IGNORE); END").Error)
}

// unswallow takes swallow's trigger away.
func unswallow(t *testing.T, db *gorm.DB) {
	t.Helper()
	on := ""
	if db.Name() == "postgres" {
		on = " ON addon_authz_relations"
	}
	must(t, db.Exec("DROP TRIGGER swallow"+on).Error)
}

// A count that does not match leaves nothing of the first fill behind, and
// names what is missing. The next one is still the first, though a hook wrote
// a relation before.
func TestFirstCatchUpCounts(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, insert(db, kinds[0], 100, ada), insert(db, kinds[1], 100, ada), insert(db, kinds[1], 101, bob),
			insert(db, kinds[0], 102, bob), hooks.ObjectCreated(db, addon.Object{Type: addon.ObjectWorkspace, ID: 102, UserID: bob}))
		swallow(t, db)
		for range 2 {
			if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || !strings.Contains(err.Error(), "of 2 machines, 0 have one") || !c.First {
				t.Errorf("%+v, %v", c, err)
			}
			wantRelations(t, db, "1:102:80")
		}
		unswallow(t, db)
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 4, Related: 4, Created: 3, First: true}) {
			t.Errorf("%+v, %v", c, err)
		}
	})
}

// A first fill that is cut off at any of its statements, its connection and
// all, leaves nothing behind, and the next one is still the first.
func TestFirstCatchUpCutOff(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for _, k := range kinds {
			must(t, insert(db, k, 100, ada))
		}
		for _, at := range []struct {
			op string
			n  int
		}{{"raw", 5}, {"create", 1}} {
			t.Run(at.op, func(t *testing.T) {
				gone, cancel := context.WithCancel(ctx)
				defer cancel()
				n := 0
				cut := func(tx *gorm.DB) {
					if n++; n == at.n {
						cancel()
					}
				}
				on := db.Callback()
				if at.op == "raw" {
					must(t, on.Raw().After("gorm:raw").Register("authz:cut", cut))
					defer func() { _ = on.Raw().Remove("authz:cut") }()
				} else {
					must(t, on.Create().After("gorm:create").Register("authz:cut", cut))
					defer func() { _ = on.Create().Remove("authz:cut") }()
				}
				if c, err := repo(db).CatchUp(gone); err == nil || !c.First {
					t.Errorf("%+v, %v", c, err)
				}
				wantRelations(t, db)
			})
		}
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 8, Related: 8, Created: 8, First: true}) {
			t.Errorf("%+v, %v", c, err)
		}
		if c, err := repo(db).CatchUp(ctx); err != nil || c.First {
			t.Errorf("the next is the first too: %+v, %v", c, err)
		}
	})
}

// A later start repairs each odd row there may be, and leaves the others.
func TestLaterCatchUpRepairs(t *testing.T) {
	const relation = "INSERT INTO addon_authz_relations (created_at, organization_id, object_type, object_id) VALUES (CURRENT_TIMESTAMP, ?, ?, ?)"
	for name, c := range map[string]struct {
		odd  func(db *gorm.DB) error
		want entity.Counts
	}{
		"a missing row": {func(db *gorm.DB) error {
			return db.Exec("DELETE FROM addon_authz_relations WHERE object_type = 2 AND object_id = 100").Error
		}, entity.Counts{Objects: 4, Related: 4, Created: 1}},
		"a row too many": {func(db *gorm.DB) error { return db.Exec(relation, adas, 2, 999).Error }, entity.Counts{Objects: 4, Related: 4, Deleted: 1}},
		"a row of nobody's object": {func(db *gorm.DB) error {
			return errors.Join(insert(db, kinds[6], 400, 0), db.Exec(relation, adas, 7, 400).Error)
		}, entity.Counts{Objects: 4, Related: 4, Deleted: 1}},
		"a wrong owner": {func(db *gorm.DB) error {
			return db.Exec("UPDATE addon_authz_relations SET organization_id = ? WHERE object_type = 2 AND object_id = 100", bobs).Error
		}, entity.Counts{Objects: 4, Related: 4, Created: 1, Deleted: 1}},
		"a row of a deleted object": {func(db *gorm.DB) error {
			return errors.Join(insert(db, kinds[1], 500, bob), hooks.ObjectCreated(db, addon.Object{Type: addon.ObjectMachine, ID: 500, UserID: bob}),
				db.Exec("DELETE FROM machines WHERE id = 500").Error)
		}, entity.Counts{Objects: 4, Related: 4, Deleted: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
				for _, k := range kinds[:2] {
					must(t, insert(db, k, 100, ada), insert(db, k, 200, bob))
				}
				_, err := repo(db).CatchUp(ctx)
				must(t, err, c.odd(db))
				if got, err := repo(db).CatchUp(ctx); err != nil || got != c.want {
					t.Errorf("%+v, %v", got, err)
				}
				wantRelations(t, db, "1:100:70", "1:200:80", "2:100:70", "2:200:80")
			})
		})
	}
}

// A later start that cannot settle a row keeps what it could repair, and says
// what is missing. The object is its owner's all the same, and nobody else's.
func TestLaterCatchUpCounts(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, insert(db, kinds[0], 100, ada), insert(db, kinds[1], 100, ada), insert(db, kinds[1], 101, bob))
		_, err := repo(db).CatchUp(ctx)
		must(t, err)
		swallow(t, db)
		must(t, insert(db, kinds[0], 102, ada), db.Exec("UPDATE addon_authz_relations SET organization_id = ? WHERE object_type = 2 AND object_id = 100", bobs).Error)
		for user := range map[int64]bool{ada: true, bob: true} { // before a start repairs it
			if _, err := repo(db).IsMember(ctx, user, model.ObjectMachine, 100); !errors.Is(err, repository.ErrNotFound) {
				t.Errorf("account %d: %v", user, err)
			}
		}
		if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || !strings.Contains(err.Error(), "of 2 machines, 1 have one") || c != (entity.Counts{Objects: 4, Related: 3, Created: 1, Deleted: 1}) {
			t.Errorf("%+v, %v", c, err)
		}
		wantRelations(t, db, "1:100:70", "1:102:70", "2:101:80")
		for user, want := range map[int64]bool{ada: true, bob: false} {
			if got, err := repo(db).IsOwners(ctx, user, model.ObjectMachine, 100); got != want || err != nil {
				t.Errorf("account %d: %v, %v", user, got, err)
			}
		}
	})
}

// A wrong row that the database does not let go is counted as missing.
func TestLaterCatchUpCannotDelete(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, insert(db, kinds[0], 100, ada), insert(db, kinds[0], 101, bob))
		_, err := repo(db).CatchUp(ctx)
		must(t, err, db.Exec("UPDATE addon_authz_relations SET organization_id = ? WHERE object_id = 100", bobs).Error)
		if db.Name() == "postgres" {
			must(t, db.Exec("CREATE RULE keep AS ON DELETE TO addon_authz_relations DO INSTEAD NOTHING").Error)
		} else {
			must(t, db.Exec("CREATE TRIGGER keep BEFORE DELETE ON addon_authz_relations BEGIN SELECT RAISE(IGNORE); END").Error)
		}
		if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || !strings.Contains(err.Error(), "of 2 workspaces, 1 have one") || c != (entity.Counts{Objects: 2, Related: 1}) {
			t.Errorf("%+v, %v", c, err)
		}
	})
}

// More than a batch is given to all, the first time and later. A later one is
// committed batch by batch: what fails leaves the batches before it, and the
// other kinds.
func TestCatchUpInBatches(t *testing.T) {
	smallBatches(t)
	down := errors.New("down")
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for id := range int64(7) {
			must(t, insert(db, kinds[0], 100+id, ada), insert(db, kinds[1], 100+id, ada), insert(db, kinds[2], 100+id, bob))
		}
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 21, Related: 21, Created: 21, First: true}) {
			t.Errorf("%+v, %v", c, err)
		}
		must(t, db.Exec("DELETE FROM addon_authz_relations").Error)
		t.Run("one fails", func(t *testing.T) {
			failNth(t, db, "row", 2, down) // the machines' count, their relations written
			if c, err := repo(db).CatchUp(ctx); !errors.Is(err, down) || c.Created != 21 || c.First {
				t.Errorf("%+v, %v", c, err)
			}
		})
		must(t, db.Exec("DELETE FROM addon_authz_relations").Error)
		t.Run("one is not read", func(t *testing.T) {
			failNth(t, db, "query", 7, down) // the count of the fills, the workspaces' four and none, the machines' first
			if c, err := repo(db).CatchUp(ctx); !errors.Is(err, down) || c.Created != 14 {
				t.Errorf("%+v, %v", c, err)
			}
		})
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 21, Related: 21, Created: 7}) {
			t.Errorf("%+v, %v", c, err)
		}
	})
}

func smallBatches(t *testing.T) {
	t.Helper()
	was := controller.Batch
	controller.Batch = 2
	t.Cleanup(func() { controller.Batch = was })
}

// refuse has the database fail each new relation of an object whose id is of a
// hundred and three, as an operator's constraint might.
func refuse(t *testing.T, db *gorm.DB) {
	t.Helper()
	if db.Name() == "postgres" {
		must(t, db.Exec("ALTER TABLE addon_authz_relations ADD CONSTRAINT odd CHECK (object_id % 100 <> 3) NOT VALID").Error)
		return
	}
	must(t, db.Exec("CREATE TRIGGER odd BEFORE INSERT ON addon_authz_relations WHEN NEW.object_id % 100 = 3 BEGIN SELECT RAISE(ABORT, 'odd'); END").Error)
}

// What the database refuses, or drops, keeps none of the others back, in its
// batch or after it. When it refuses all there is, a start gives up.
func TestLaterCatchUpGoesAroundTheOdd(t *testing.T) {
	smallBatches(t)
	controller.Batch = 8
	long := controller.AroundFor
	t.Cleanup(func() { controller.AroundFor = long })
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, err := repo(db).CatchUp(ctx)
		must(t, err)
		for id := range int64(30) {
			must(t, insert(db, kinds[0], 100+id, ada), insert(db, kinds[1], 100+id, ada))
		}
		refuse(t, db)
		swallow(t, db) // of every machine
		c, err := repo(db).CatchUp(ctx)
		if !errors.Is(err, controller.ErrCounts) || c != (entity.Counts{Objects: 60, Related: 29, Created: 29}) || !strings.Contains(err.Error(), "of 30 workspaces, 29 have one") || !strings.Contains(err.Error(), "odd") {
			t.Errorf("%+v, %v", c, err)
		}
		unswallow(t, db)
		if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || c != (entity.Counts{Objects: 60, Related: 58, Created: 29}) {
			t.Errorf("%+v, %v", c, err)
		}
		// The rest of a kind is left once refusals took too long, and that of
		// every kind after it.
		controller.AroundFor = time.Nanosecond
		must(t, insert(db, kinds[0], 1, ada), insert(db, kinds[0], 900, ada), insert(db, kinds[2], 1, ada), insert(db, kinds[2], 903, ada), insert(db, kinds[3], 1, ada))
		if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || c.Created != 1 {
			t.Errorf("it did not give up: %+v, %v", c, err)
		}
		controller.AroundFor = time.Minute
		if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || c.Created != 3 {
			t.Errorf("a longer one: %+v, %v", c, err)
		}
	})
}

// One object among many that the database refuses is found by halves.
func TestLaterCatchUpFindsTheOddFast(t *testing.T) {
	was := controller.Batch
	controller.Batch = 64
	t.Cleanup(func() { controller.Batch = was })
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, err := repo(db).CatchUp(ctx)
		must(t, err)
		for id := range int64(90) {
			must(t, insert(db, kinds[0], 1+id, ada))
		}
		refuse(t, db)
		writes := 0
		must(t, db.Callback().Raw().Before("gorm:raw").Register("authz:count", func(*gorm.DB) { writes++ }))
		defer func() { _ = db.Callback().Raw().Remove("authz:count") }()
		// Seven are refused, 64 down to 1; two before it are not, nor the rest.
		if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || c.Created != 89 || writes > 12 {
			t.Errorf("%d writes: %+v, %v", writes, c, err)
		}
	})
}

// It is the time of all refusals together that ends a start's way around them,
// so a locked database does not hold it for long.
func TestLaterCatchUpGivesUpInAll(t *testing.T) {
	was, long := controller.Batch, controller.AroundFor
	controller.Batch, controller.AroundFor = 1, 200*time.Millisecond
	t.Cleanup(func() { controller.Batch, controller.AroundFor = was, long })
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, err := repo(db).CatchUp(ctx)
		must(t, err)
		for id := range int64(10) {
			must(t, insert(db, kinds[0], id*100+3, ada))
		}
		must(t, insert(db, kinds[0], 1000, ada))
		refuse(t, db)
		must(t, db.Callback().Raw().Before("gorm:raw").Register("authz:slow", func(*gorm.DB) { time.Sleep(25 * time.Millisecond) }))
		defer func() { _ = db.Callback().Raw().Remove("authz:slow") }()
		if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || c.Created != 0 {
			t.Errorf("%+v, %v", c, err)
		}
	})
}

// A refusal that goes away does not leave the batches small.
func TestLaterCatchUpRefusedOnce(t *testing.T) {
	was := controller.Batch
	controller.Batch = 8
	t.Cleanup(func() { controller.Batch = was })
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, err := repo(db).CatchUp(ctx)
		must(t, err)
		for id := range int64(64) {
			must(t, insert(db, kinds[0], 100+id, ada))
		}
		failNth(t, db, "raw", 1, errors.New("once"))
		writes := 0
		must(t, db.Callback().Raw().After("gorm:raw").Register("authz:count", func(*gorm.DB) { writes++ }))
		defer func() { _ = db.Callback().Raw().Remove("authz:count") }()
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 64, Related: 64, Created: 64}) || writes != 1+2+7 {
			t.Errorf("%d writes: %+v, %v", writes, c, err)
		}
	})
}

// The first fill ends at the first refusal, says which, and leaves nothing.
func TestFirstCatchUpIsRefused(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, insert(db, kinds[0], 102, ada), insert(db, kinds[0], 103, ada))
		refuse(t, db)
		if c, err := repo(db).CatchUp(ctx); err == nil || !strings.Contains(err.Error(), "odd") || strings.Contains(err.Error(), "aborted") || !c.First {
			t.Errorf("%+v, %v", c, err)
		}
		wantRelations(t, db)
	})
}

// An odd row ends a start as soon beside a server on which people make
// objects all the time.
func TestLaterCatchUpEndsBesideOthers(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		_, err := repo(db).CatchUp(ctx)
		must(t, err, insert(db, kinds[0], 100, ada))
		must(t, db.Exec("UPDATE workspaces SET id = 3 WHERE id = 100").Error)
		counts := 0
		must(t, db.Callback().Row().Before("gorm:row").Register("authz:busy", func(tx *gorm.DB) {
			if counts++; counts > 100 {
				_ = tx.AddError(errors.New("it goes on for ever"))
				return
			}
			s := tx.Session(&gorm.Session{NewDB: true})
			id := int64(1000 + counts)
			_ = tx.AddError(errors.Join(insert(s, kinds[0], id, bob), hooks.ObjectCreated(s, addon.Object{Type: addon.ObjectWorkspace, ID: id, UserID: bob})))
		}))
		defer func() { _ = db.Callback().Row().Remove("authz:busy") }()
		swallowOne(t, db)
		if c, err := repo(db).CatchUp(ctx); !errors.Is(err, controller.ErrCounts) || counts > controller.Attempts+len(kinds) {
			t.Errorf("after %d counts: %+v, %v", counts, c, err)
		}
	})
}

// swallowOne has the database drop the relation of object 3 without a word.
func swallowOne(t *testing.T, db *gorm.DB) {
	t.Helper()
	if db.Name() == "postgres" {
		must(t, db.Exec("CREATE RULE one AS ON INSERT TO addon_authz_relations WHERE NEW.object_id = 3 DO INSTEAD NOTHING").Error)
		return
	}
	must(t, db.Exec("CREATE TRIGGER one BEFORE INSERT ON addon_authz_relations WHEN NEW.object_id = 3 BEGIN SELECT RAISE(IGNORE); END").Error)
}

// A request about an object in an organization its owner is not in puts it, and
// the owner's others, right; nobody else's.
func TestRelateOwnersRepairs(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, insert(db, kinds[0], 100, ada), insert(db, kinds[1], 100, ada), insert(db, kinds[0], 200, bob), insert(db, kinds[0], 300, stranger),
			db.Create(&[]model.Relation{{CreatedAt: time.Now(), OrganizationID: bobs, ObjectType: 1, ObjectID: 100}, {CreatedAt: time.Now(), OrganizationID: bobs, ObjectType: 2, ObjectID: 100},
				{CreatedAt: time.Now(), OrganizationID: adas, ObjectType: 1, ObjectID: 200}}).Error)
		if n, err := repo(db).RelateOwners(ctx, model.ObjectWorkspace, 100); n != 2 || err != nil {
			t.Errorf("made %d, %v", n, err)
		}
		wantRelations(t, db, "1:100:70", "1:200:70", "2:100:70")
		// What one statement is refused keeps none of the others back.
		must(t, insert(db, kinds[0], 201, bob), insert(db, kinds[1], 201, bob))
		t.Run("the delete fails", func(t *testing.T) {
			down := errors.New("down")
			failNth(t, db, "delete", 1, down)
			if n, err := repo(db).RelateOwners(ctx, model.ObjectWorkspace, 201); n != 2 || !errors.Is(err, down) {
				t.Errorf("made %d, %v", n, err)
			}
			wantRelations(t, db, "1:100:70", "1:200:70", "1:201:80", "2:100:70", "2:201:80")
		})
		// The one asked about is in the first batch, whatever its id.
		smallBatches(t)
		for id := range int64(5) {
			must(t, insert(db, kinds[4], 300+id, ada))
		}
		if n, err := repo(db).RelateOwners(ctx, model.ObjectEvent, 304); n != 3 || err != nil {
			t.Errorf("made %d, %v", n, err)
		}
		if _, err := repo(db).IsMember(ctx, ada, model.ObjectEvent, 304); err != nil {
			t.Error(err)
		}
	})
}

// An older release that makes an object between the fill and its count is no
// mismatch.
func TestCatchUpCountsAgain(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		made := false
		must(t, db.Callback().Row().Before("gorm:row").Register("authz:made", func(tx *gorm.DB) {
			if !made { // the workspaces' count
				made = true
				_ = tx.AddError(insert(tx.Session(&gorm.Session{NewDB: true}), kinds[0], 101, bob))
			}
		}))
		defer func() { _ = db.Callback().Row().Remove("authz:made") }()
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 1, Related: 1, Created: 1, First: true}) {
			t.Errorf("%+v, %v", c, err)
		}
	})
}

func TestReadsFail(t *testing.T) {
	down := errors.New("down")
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, insert(db, kinds[0], 100, ada))
		t.Run("the relation", func(t *testing.T) {
			failNth(t, db, "row", 1, down)
			if member, err := repo(db).IsMember(ctx, ada, model.ObjectWorkspace, 100); member || !errors.Is(err, down) || errors.Is(err, repository.ErrNotFound) {
				t.Errorf("%v, %v", member, err)
			}
		})
		t.Run("the owner", func(t *testing.T) {
			failNth(t, db, "query", 1, down)
			if _, err := repo(db).RelateOwners(ctx, model.ObjectWorkspace, 100); !errors.Is(err, down) || errors.Is(err, controller.ErrNoObject) {
				t.Errorf("%v", err)
			}
		})
		wantRelations(t, db)
		t.Run("the write", func(t *testing.T) {
			failNth(t, db, "raw", 2, down)
			if _, err := repo(db).RelateOwners(ctx, model.ObjectWorkspace, 100); !errors.Is(err, down) {
				t.Errorf("%v", err)
			}
		})
		wantRelations(t, db, "1:100:70") // by the write before the one that failed
	})
}

// The hooks follow each change, in its transaction.
func TestHooks(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for _, k := range kinds {
			// Another without a relation, which is not this change's.
			must(t, insert(db, k, 100, ada), insert(db, k, 101, ada), hooks.ObjectCreated(db, addon.Object{Type: k.of, ID: 100, UserID: ada}))
		}
		all := []string{"1:100:70", "2:100:70", "3:100:70", "4:100:70", "5:100:70", "6:100:70", "7:100:70", "8:100:70"}
		wantRelations(t, db, all...)

		must(t, db.Table(kinds[0].table).Where("id = ?", 100).Update("user_id", bob).Error, hooks.WorkspaceMoved(db, 100, ada, bob))
		all[0] = "1:100:80"
		wantRelations(t, db, all...)
		// Merged, the one that stays has the relation it had.
		must(t, insert(db, kinds[0], 120, bob), hooks.ObjectCreated(db, addon.Object{Type: addon.ObjectWorkspace, ID: 120, UserID: bob}),
			hooks.WorkspaceMerged(db, bob, 100, 120))
		wantRelations(t, db, all...)
		must(t, hooks.WorkspaceIDReset(db, bob, 100, 150))
		all[0] = "1:150:80"
		wantRelations(t, db, all...)
		must(t, hooks.WorkspaceDeleted(db, 150), hooks.PanoDocDeleted(db, 100))
		wantRelations(t, db, "2:100:70", "4:100:70", "5:100:70", "6:100:70", "7:100:70", "8:100:70")

		must(t, insert(db, kinds[0], 200, bob), hooks.ObjectCreated(db, addon.Object{Type: addon.ObjectWorkspace, ID: 200, UserID: bob}),
			db.Exec("DELETE FROM addon_authn_organizations WHERE id = ?", adas).Error, hooks.AccountDeleted(db, ada, time.Now()))
		wantRelations(t, db, "1:200:80")

		// Before anyone has an organization there is none to give.
		must(t, insert(db, kinds[0], 300, stranger), hooks.ObjectCreated(db, addon.Object{Type: addon.ObjectWorkspace, ID: 300, UserID: stranger}))
		wantRelations(t, db, "1:200:80")
	})
}

// Everything of an account that moved is the other organization's, in as many
// statements as it takes.
func TestAccountMovedRelatesAll(t *testing.T) {
	batch := controller.Batch
	controller.Batch = 2
	t.Cleanup(func() { controller.Batch = batch })
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		want := []string{}
		for i, k := range kinds {
			for id := int64(100); id < 103; id++ {
				must(t, insert(db, k, id, ada), hooks.ObjectCreated(db, addon.Object{Type: k.of, ID: id, UserID: ada}))
				want = append(want, fmt.Sprintf("%d:%d:80", i+1, id))
			}
			must(t, db.Table(k.table).Where("user_id = ?", ada).Update("user_id", bob).Error)
		}
		must(t, hooks.AccountMoved(db, ada, bob))
		wantRelations(t, db, want...)
	})
}

// logged reads what the process has logged since s started. The process's
// logger is set once, by the first test server, and a server's scheduler goes
// on reading it after its test is over: a test that sets it again races.
type logged struct{ s *servertest.Server }

func (l logged) String() string { return fmt.Sprint(l.s.Log()) }

// What the database refuses this add-on keeps nobody from making, moving or
// deleting what is theirs: it is logged, and the next start repairs it.
func TestHooksAreRefused(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		out := logged{servertest.Start(t, servertest.Options{})}

		create := func(k kind, id int64) error {
			return db.Transaction(func(tx *gorm.DB) error {
				if err := insert(tx, k, id, ada); err != nil {
					return err
				}
				return hooks.ObjectCreated(tx, addon.Object{Type: k.of, ID: id, UserID: ada})
			})
		}
		must(t, create(kinds[0], 100), create(kinds[2], 200))
		if db.Name() == "postgres" {
			must(t, db.Exec("CREATE FUNCTION odd() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'odd'; END $$").Error,
				db.Exec("CREATE TRIGGER odd BEFORE INSERT OR UPDATE OR DELETE ON addon_authz_relations FOR EACH ROW EXECUTE FUNCTION odd()").Error)
		} else {
			for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
				must(t, db.Exec("CREATE TRIGGER no_"+op+" BEFORE "+op+" ON addon_authz_relations BEGIN SELECT RAISE(ABORT, 'odd'); END").Error)
			}
		}

		for _, k := range kinds {
			must(t, create(k, 300))
			var n int64
			if must(t, db.Table(k.table).Where("id = 300").Count(&n).Error); n != 1 {
				t.Errorf("%s: %d rows of the object made, want 1", k.table, n)
			}
		}
		// Each with a change of the person's own, which has to stay.
		for i, hook := range []func(tx *gorm.DB) error{
			func(tx *gorm.DB) error { return hooks.WorkspaceIDReset(tx, ada, 100, 101) },
			func(tx *gorm.DB) error { return hooks.WorkspaceDeleted(tx, 100) },
			func(tx *gorm.DB) error { return hooks.PanoDocDeleted(tx, 200) },
			func(tx *gorm.DB) error {
				if err := tx.Exec("DELETE FROM addon_authn_organizations WHERE id = ?", adas).Error; err != nil {
					return err
				}
				return hooks.AccountDeleted(tx, ada, time.Now())
			},
		} {
			id := int64(400 + i)
			must(t, db.Transaction(func(tx *gorm.DB) error { return errors.Join(insert(tx, kinds[0], id, bob), hook(tx)) }))
			var n int64
			if must(t, db.Table(kinds[0].table).Where("id = ?", id).Count(&n).Error); n != 1 {
				t.Errorf("hook %d took the person's own change with it", i)
			}
		}
		if got, want := strings.Count(out.String(), "odd"), len(kinds)+4; got != want {
			t.Errorf("%d refusals logged, want %d: %s", got, want, out.String())
		}

		// A request that is over is no refusal: its change is not kept.
		over, cancel := context.WithCancel(ctx)
		err := db.WithContext(over).Transaction(func(tx *gorm.DB) error {
			cancel()
			return hooks.WorkspaceDeleted(tx, 100)
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("a request that is over: %v", err)
		}
	})
}

// A database that gives up the whole transaction, not the one statement, stops
// the change: what the server writes next would be outside of it, and stay.
func TestHooksOfALostTransaction(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		if db.Name() == "postgres" {
			must(t, db.Exec("CREATE FUNCTION lose() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_terminate_backend(pg_backend_pid()); RETURN NEW; END $$").Error,
				db.Exec("CREATE TRIGGER lose BEFORE INSERT ON addon_authz_relations FOR EACH ROW EXECUTE FUNCTION lose()").Error)
		} else {
			must(t, db.Exec("CREATE TRIGGER lose BEFORE INSERT ON addon_authz_relations BEGIN SELECT RAISE(ROLLBACK, 'lost'); END").Error)
		}
		var hook error
		err := db.Transaction(func(tx *gorm.DB) error {
			must(t, insert(tx, kinds[0], 100, ada))
			if hook = hooks.ObjectCreated(tx, addon.Object{Type: addon.ObjectWorkspace, ID: 100, UserID: ada}); hook != nil {
				return hook
			}
			return insert(tx, kinds[0], 101, ada)
		})
		if hook == nil || err == nil {
			t.Errorf("the hook answered %v, the change %v", hook, err)
		}
		var n int64
		if must(t, db.Table(kinds[0].table).Count(&n).Error); n != 0 {
			t.Errorf("%d rows of a change that failed were kept", n)
		}
	})
}

// Another transaction's doing is no refusal: the hook passes it on, and the
// server makes the change again where it does so for its own statements.
func TestHooksPassOnAnotherTransactionsDoing(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for _, state := range []conflict{"40001", "40P01"} {
			t.Run(string(state), func(t *testing.T) {
				failNth(t, db, "delete", 1, state)
				err := db.Transaction(func(tx *gorm.DB) error { return hooks.WorkspaceDeleted(tx, 100) })
				if !errors.Is(err, state) {
					t.Errorf("the hook answered %v", err)
				}
			})
		}
		if db.Name() != "postgres" {
			return
		}
		// As two accounts deleted at once meet one gone organization.
		must(t, db.Create(&model.Relation{OrganizationID: 999, ObjectType: model.ObjectPano, ObjectID: 1}).Error)
		tx := db.Begin(&sql.TxOptions{Isolation: sql.LevelRepeatableRead})
		defer tx.Rollback()
		var n int64
		must(t, tx.Model(&model.Relation{}).Count(&n).Error, db.Where("organization_id = ?", 999).Delete(&model.Relation{}).Error)
		if err := hooks.AccountDeleted(tx, ada, time.Now()); !repository.WrittenMeanwhile(err) {
			t.Errorf("a relation deleted meanwhile: %v", err)
		}
	})
}

// A change that makes or deletes much leaves no savepoint open for each: past
// 64 of them Postgres gets slower for everyone.
func TestHooksLeaveNoSavepoint(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		var all []string
		must(t, db.Session(&gorm.Session{Logger: sqlLog{logger.Discard, &all}}).Transaction(func(tx *gorm.DB) error {
			return errors.Join(insert(tx, kinds[0], 100, ada),
				hooks.ObjectCreated(tx, addon.Object{Type: addon.ObjectWorkspace, ID: 100, UserID: ada}), hooks.WorkspaceDeleted(tx, 100))
		}))
		var opened, released []string
		for _, s := range all {
			if name, ok := strings.CutPrefix(s, "SAVEPOINT "); ok {
				opened = append(opened, name)
			}
			if name, ok := strings.CutPrefix(s, "RELEASE SAVEPOINT "); ok {
				released = append(released, name)
			}
		}
		if len(opened) != 2 || !slices.Equal(opened, released) {
			t.Errorf("opened %q, released %q", opened, released)
		}
	})
}

// Two first starts at once both succeed, and record one fill.
func TestTwoFirstCatchUps(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for id := range int64(300) {
			must(t, insert(db, kinds[id%3], 1000+id, ada))
		}
		var wg sync.WaitGroup
		var errs [2]error
		var counts [2]entity.Counts
		for i := range errs {
			wg.Go(func() { counts[i], errs[i] = repo(db).CatchUp(ctx) })
		}
		wg.Wait()
		if must(t, errs[:]...); counts[0].Created+counts[1].Created != 300 || counts[0].Related != 300 || counts[1].Related != 300 {
			t.Errorf("%+v", counts)
		}
		var fills int64
		if must(t, db.Model(&model.Fill{}).Count(&fills).Error); fills != 1 || len(relations(t, db)) != 300 {
			t.Errorf("%d fills, %d relations", fills, len(relations(t, db)))
		}
	})
}

// Several starts at once, beside requests that make and delete objects: each
// start succeeds, and in the end every object has one relation.
func TestCatchUpBesideOthers(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		for id := range int64(500) {
			must(t, insert(db, kinds[id%2], 1000+id, ada))
		}
		var wg sync.WaitGroup
		errs := make(chan error, 200)
		for range 4 {
			wg.Go(func() {
				for range 5 {
					_, err := repo(db).CatchUp(ctx)
					errs <- err
				}
			})
		}
		for w := range int64(3) {
			wg.Go(func() {
				for i := range int64(30) {
					id := 5000 + w*100 + i
					errs <- db.Transaction(func(tx *gorm.DB) error {
						return errors.Join(insert(tx, kinds[0], id, bob), hooks.ObjectCreated(tx, addon.Object{Type: addon.ObjectWorkspace, ID: id, UserID: bob}))
					})
					if i%3 == 0 {
						errs <- db.Transaction(func(tx *gorm.DB) error {
							return errors.Join(tx.Exec("DELETE FROM workspaces WHERE id = ?", id).Error, hooks.WorkspaceDeleted(tx, id))
						})
					}
				}
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Error(err)
			}
		}
		if got := len(relations(t, db)); got != 500+3*20 {
			t.Errorf("%d relations", got)
		}
		if c, err := repo(db).CatchUp(ctx); err != nil || c != (entity.Counts{Objects: 560, Related: 560}) {
			t.Errorf("a last start: %+v, %v", c, err)
		}
	})
}

// A delete the database refuses keeps none of the later start's other repairs
// back, and is said.
func TestLaterCatchUpRefusedDelete(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, insert(db, kinds[0], 100, ada))
		_, err := repo(db).CatchUp(ctx)
		must(t, err, insert(db, kinds[0], 101, ada),
			db.Exec("UPDATE addon_authz_relations SET organization_id = ? WHERE object_id = 100", bobs).Error)
		if db.Name() == "postgres" {
			must(t, db.Exec("CREATE FUNCTION keep() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'keep'; END $$").Error,
				db.Exec("CREATE TRIGGER keep BEFORE DELETE ON addon_authz_relations FOR EACH ROW EXECUTE FUNCTION keep()").Error)
		} else {
			must(t, db.Exec("CREATE TRIGGER keep BEFORE DELETE ON addon_authz_relations BEGIN SELECT RAISE(ABORT, 'keep'); END").Error)
		}
		c, err := repo(db).CatchUp(ctx)
		if !errors.Is(err, controller.ErrCounts) || !strings.Contains(err.Error(), "keep") || c != (entity.Counts{Objects: 2, Related: 1, Created: 1}) {
			t.Errorf("%+v, %v", c, err)
		}
		wantRelations(t, db, "1:100:80", "1:101:70")
		// Also when no object is left without: the row of one that is gone.
		must(t, db.Exec("DELETE FROM workspaces WHERE id = 100").Error)
		if c, err := repo(db).CatchUp(ctx); err == nil || !strings.Contains(err.Error(), "keep") || c != (entity.Counts{Objects: 1, Related: 1}) {
			t.Errorf("%+v, %v", c, err)
		}
	})
}

// sqlLog keeps every statement.
type sqlLog struct {
	logger.Interface
	all *[]string
}

func (l sqlLog) Trace(_ context.Context, _ time.Time, sql func() (string, int64), _ error) {
	s, _ := sql()
	*l.all = append(*l.all, s)
}
