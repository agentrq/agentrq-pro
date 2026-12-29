// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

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
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

const (
	ada, bob, stranger = int64(7), int64(8), int64(9)
	adas, bobs         = int64(70), int64(80) // their organizations
	ws, doc            = model.ObjectWorkspace, model.ObjectPano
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
// add-on's and this one's, Ada and Bob in an organization each, and their
// workspaces: 100 and 101 are Ada's, 102 Bob's, 103 of somebody without one.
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
		for id, owner := range map[int64]int64{100: ada, 101: ada, 102: bob, 103: stranger} {
			must(t, db.Table("workspaces").Create(map[string]any{"id": id, "user_id": owner, "created_at": time.Now(), "updated_at": time.Now()}).Error)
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
		name := fmt.Sprintf("authz_steps_%d", time.Now().UnixNano())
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

func repo(db *gorm.DB) Repository { return New(func(context.Context) *gorm.DB { return db }) }

// wantRelations checks every relation, as "type:object:organization".
func wantRelations(t testing.TB, db *gorm.DB, want ...string) {
	t.Helper()
	var rows []model.Relation
	must(t, db.Order("object_type, object_id").Find(&rows).Error)
	got := []string{}
	for _, r := range rows {
		got = append(got, fmt.Sprintf("%d:%d:%d", r.ObjectType, r.ObjectID, r.OrganizationID))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the relations are %q, want %q", got, want)
	}
}

// relate writes a relation, right or wrong.
func relate(t testing.TB, db *gorm.DB, of model.ObjectType, id, org int64) {
	t.Helper()
	must(t, db.Create(&model.Relation{CreatedAt: time.Now(), OrganizationID: org, ObjectType: of, ObjectID: id}).Error)
}

func TestAnUnknownType(t *testing.T) {
	r := repo(nil)
	for name, step := range map[string]func() error{
		"GetMembership": func() error { _, err := r.GetMembership(ctx, ada, ada, 9, 1); return err },
		"CountOwned":    func() error { _, err := r.CountOwned(ctx, ada, ada, 9, 1); return err },
		"GetOwner":      func() error { _, err := r.GetOwner(ctx, 9, 1); return err },
		"CountNobodys":  func() error { _, err := r.CountNobodys(ctx, 9, 1); return err },
		"CountObjects":  func() error { _, err := r.CountObjects(ctx, 9); return err },
		"ListUnrelated": func() error { _, err := r.ListUnrelated(ctx, 9, 0, 1); return err },
		"CreateRelation": func() error {
			_, err := r.CreateRelation(ctx, 9, 1, 1)
			return err
		},
		"DeleteStrayRelations": func() error { _, err := r.DeleteStrayRelations(ctx, 9); return err },
	} {
		if err := step(); !errors.Is(err, ErrObjectType) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A transaction does all of its steps or none, and a savepoint takes back what
// came after it.
func TestTransaction(t *testing.T) {
	down := errors.New("down")
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		err := repo(db).Transaction(ctx, func(r Repository) error {
			must(t, r.CreateFill(ctx, model.Fill{ID: model.FillID, CreatedAt: time.Now()}))
			return down
		})
		if n, counted := repo(db).CountFills(ctx); !errors.Is(err, down) || n != 0 || counted != nil {
			t.Errorf("%v, %d fills, %v", err, n, counted)
		}
		must(t, repo(db).Transaction(ctx, func(r Repository) error {
			_, first := r.CreateRelation(ctx, ws, 100, 10)
			must(t, first, r.Savepoint(ctx))
			_, second := r.CreateRelation(ctx, ws, 101, 10)
			return errors.Join(second, r.RollbackToSavepoint(ctx), r.ReleaseSavepoint(ctx))
		}))
		wantRelations(t, db, "1:100:70")

		// In a transaction of the server's the steps are part of it, with no
		// point of their own to go back to.
		must(t, db.Transaction(func(tx *gorm.DB) error {
			if ContextOf(tx) != tx.Statement.Context {
				t.Error("not the transaction's context")
			}
			err := Within(tx).Transaction(ctx, func(r Repository) error {
				_, err := r.CreateRelation(ctx, ws, 101, 10)
				must(t, err)
				return down
			})
			if !errors.Is(err, down) {
				t.Errorf("%v", err)
			}
			return nil
		}))
		wantRelations(t, db, "1:100:70", "1:101:70")
		// A transaction that runs already, and is not said to be the server's,
		// takes back its own steps alone when they fail.
		must(t, db.Transaction(func(tx *gorm.DB) error {
			err := repo(tx).Transaction(ctx, func(r Repository) error {
				_, err := r.CreateRelation(ctx, ws, 102, 10)
				must(t, err)
				return down
			})
			if !errors.Is(err, down) {
				t.Errorf("%v", err)
			}
			return nil
		}))
		wantRelations(t, db, "1:100:70", "1:101:70")
		for name, step := range map[string]func(context.Context) error{"back": repo(db).RollbackToSavepoint, "forget": repo(db).ReleaseSavepoint} {
			if err := step(ctx); err == nil {
				t.Errorf("%s without a savepoint", name)
			}
		}
	})
}

func TestReads(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		relate(t, db, ws, 100, adas)
		relate(t, db, ws, 101, bobs) // Ada is not in it

		for user, want := range map[int64]bool{ada: true, bob: false} {
			if got, err := r.GetMembership(ctx, user, user, ws, 100); got != want || err != nil {
				t.Errorf("membership of %d: %v, %v", user, got, err)
			}
			n, err := r.CountOwned(ctx, user, user, ws, 100)
			if (n == 1) != want || err != nil {
				t.Errorf("owned by %d: %d, %v", user, n, err)
			}
		}
		if _, err := r.GetMembership(ctx, ada, ada, ws, 101); !errors.Is(err, ErrNotFound) {
			t.Errorf("a relation that does not count: %v", err)
		}
		if owner, err := r.GetOwner(ctx, ws, 102); owner != bob || err != nil {
			t.Errorf("owner %d, %v", owner, err)
		}
		if _, err := r.GetOwner(ctx, ws, 999); !errors.Is(err, ErrNotFound) {
			t.Errorf("no object: %v", err)
		}
		must(t, db.Table("workspaces").Create(map[string]any{"id": 104, "user_id": 0, "created_at": time.Now(), "updated_at": time.Now()}).Error)
		for id, want := range map[int64]int64{104: 1, 102: 0, 999: 0} {
			if n, err := r.CountNobodys(ctx, ws, id); n != want || err != nil {
				t.Errorf("%d of nobody: %d, %v", id, n, err)
			}
		}
		must(t, db.Table("sessions").Create(map[string]any{"id": 1, "user_id": ada, "machine_id": 1, "workspace_id": 998,
			"kind": "claude-code", "status": "exited", "created_at": time.Now(), "updated_at": time.Now()}).Error)
		for user, want := range map[int64]int64{ada: 1, bob: 0} {
			if n, err := r.CountSessions(ctx, user, user, 998); n != want || err != nil {
				t.Errorf("sessions of %d: %d, %v", user, n, err)
			}
		}
		if n, err := r.CountObjects(ctx, ws); n != (model.Counts{Objects: 3, Related: 1}) || err != nil {
			t.Errorf("%+v, %v", n, err)
		}
		for _, c := range []struct {
			after int64
			most  int
			want  []int64
		}{{0, 10, []int64{102}}, {102, 10, []int64{}}, {0, 0, []int64{}}} {
			if got, err := r.ListUnrelated(ctx, ws, c.after, c.most); !slices.Equal(got, c.want) || err != nil {
				t.Errorf("after %d, %d: %v, %v", c.after, c.most, got, err)
			}
		}

		must(t, db.Exec("DROP TABLE addon_authz_relations").Error, db.Exec("DROP TABLE workspaces").Error)
		if _, err := r.GetMembership(ctx, ada, ada, ws, 100); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("membership without the table: %v", err)
		}
		if _, err := r.GetOwner(ctx, ws, 100); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("owner without the table: %v", err)
		}
	})
}

func TestCreates(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		for _, c := range []struct {
			name   string
			create func() (int64, error)
			n      int64
		}{
			{"one", func() (int64, error) { return r.CreateRelation(ctx, ws, 101, 10) }, 1},
			{"again", func() (int64, error) { return r.CreateRelation(ctx, ws, 101, 10) }, 0},
			{"of nobody with an organization", func() (int64, error) { return r.CreateRelation(ctx, ws, 103, 10) }, 0},
			{"between, the first not in it", func() (int64, error) { return r.CreateRelationsBetween(ctx, ws, 100, 101, 10) }, 0},
			{"of an owner", func() (int64, error) { return r.CreateRelationsOfOwner(ctx, ws, ada, 10) }, 1},
			{"between, the last in it", func() (int64, error) { return r.CreateRelationsBetween(ctx, ws, 101, 102, 10) }, 1},
		} {
			if n, err := c.create(); n != c.n || err != nil {
				t.Errorf("%s: %d, %v", c.name, n, err)
			}
		}
		wantRelations(t, db, "1:100:70", "1:101:70", "1:102:80")
		must(t, db.Exec("DELETE FROM addon_authz_relations").Error)
		if n, err := r.CreateRelationsBetween(ctx, ws, 0, 200, 2); n != 2 || err != nil {
			t.Errorf("up to 2: %d, %v", n, err)
		}
		wantRelations(t, db, "1:100:70", "1:101:70")

		fill := model.Fill{ID: model.FillID, CreatedAt: time.Now()}
		must(t, r.CreateFill(ctx, fill), r.CreateFill(ctx, fill))
		if n, err := r.CountFills(ctx); n != 1 || err != nil {
			t.Errorf("%d fills, %v", n, err)
		}
	})
}

func TestDeletesAndMoves(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		r := repo(db)
		relate(t, db, ws, 100, adas)
		relate(t, db, ws, 101, bobs) // of another than the owner's
		relate(t, db, ws, 102, adas) // the same, of Bob's
		relate(t, db, ws, 999, adas) // of nothing
		relate(t, db, doc, 5, adas)  // of another type

		if n, err := r.DeleteStrayRelationsOfOwner(ctx, ws, ada); n != 1 || err != nil {
			t.Errorf("of Ada's: %d, %v", n, err)
		}
		wantRelations(t, db, "1:100:70", "1:102:70", "1:999:70", "3:5:70")
		if n, err := r.DeleteStrayRelations(ctx, ws); n != 2 || err != nil {
			t.Errorf("of the type: %d, %v", n, err)
		}
		wantRelations(t, db, "1:100:70", "3:5:70")

		must(t, r.SaveRelationObject(ctx, ws, 100, 150))
		wantRelations(t, db, "1:150:70", "3:5:70")
		must(t, r.DeleteRelation(ctx, doc, 5))
		wantRelations(t, db, "1:150:70")

		relate(t, db, doc, 6, 999)
		if n, err := r.DeleteRelationsWithoutOrganization(ctx); n != 1 || err != nil {
			t.Errorf("without an organization: %d, %v", n, err)
		}
		wantRelations(t, db, "1:150:70")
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

// The relations of gone organizations are found by an anti-join. NOT IN makes
// Postgres compare each relation with each organization once their ids are
// more than it hashes in memory, which stopped starts for minutes and more.
func TestGoneOrganizationsAreAnAntiJoin(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		var all []string
		_, err := repo(db.Session(&gorm.Session{Logger: sqlLog{logger.Discard, &all}})).DeleteRelationsWithoutOrganization(ctx)
		if err != nil || len(all) != 1 || !strings.Contains(all[0], "NOT EXISTS") || strings.Contains(all[0], "NOT IN") {
			t.Errorf("%v, by %q", err, all)
		}
	})
}

type state string

func (s state) Error() string    { return "SQLSTATE " + string(s) }
func (s state) SQLState() string { return string(s) }

func TestWrittenMeanwhile(t *testing.T) {
	for err, want := range map[error]bool{state("40001"): true, fmt.Errorf("in it: %w", state("40P01")): true, state("42501"): false, errors.New("40001"): false} {
		if WrittenMeanwhile(err) != want {
			t.Errorf("%v: %v", err, !want)
		}
	}
}

func TestErrors(t *testing.T) {
	if ErrNotFound.Error() != "not found" || ErrObjectType.Error() != "no such type of object" {
		t.Errorf("%v; %v", ErrNotFound, ErrObjectType)
	}
}

// What is made on a person's account in an organization they joined is that
// organization's, and a first start counts it so. Out of it, the account is
// frozen: its relations are stray.
func TestAnAccountInAnOrganization(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		const atBobs, its = int64(31), int64(104)
		must(t, join(db, atBobs, bobs, ada),
			db.Table("workspaces").Create(map[string]any{"id": its, "user_id": atBobs, "created_at": time.Now(), "updated_at": time.Now()}).Error)
		r := repo(db)
		if owner, err := r.GetOwner(ctx, model.ObjectWorkspace, its); err != nil || owner != atBobs {
			t.Fatal("its owner is", owner, err)
		}
		if n, err := r.CreateRelationsOfOwner(ctx, model.ObjectWorkspace, atBobs, 10); err != nil || n != 1 {
			t.Fatal(n, "relations,", err)
		}
		wantRelations(t, db, fmt.Sprintf("%d:%d:%d", model.ObjectWorkspace, its, bobs))
		if n, err := r.CountObjects(ctx, model.ObjectWorkspace); err != nil || n != (model.Counts{Objects: 4, Related: 1}) {
			t.Error("counted", n, err)
		}
		if member, err := r.GetMembership(ctx, ada, atBobs, model.ObjectWorkspace, its); err != nil || !member {
			t.Error("Ada, whose account it is:", member, err)
		}
		if n, err := r.CountOwned(ctx, ada, atBobs, model.ObjectWorkspace, its); err != nil || n != 1 {
			t.Error("Ada owns", n, err)
		}
		// Not on another account of hers, nor anybody else on that one.
		for _, on := range [][2]int64{{ada, ada}, {bob, atBobs}} {
			if member, err := r.GetMembership(ctx, on[0], on[1], model.ObjectWorkspace, its); err != nil || member {
				t.Error("on another:", on, member, err)
			}
			if n, err := r.CountOwned(ctx, on[0], on[1], model.ObjectWorkspace, its); err != nil || n != 0 {
				t.Error("owned on another:", on, n, err)
			}
		}
		if n, err := r.DeleteStrayRelations(ctx, model.ObjectWorkspace); err != nil || n != 0 {
			t.Error("deleted", n, err)
		}

		must(t, db.Exec("DELETE FROM addon_authn_members WHERE id = ?", atBobs).Error)
		if _, err := r.GetMembership(ctx, ada, atBobs, model.ObjectWorkspace, its); !errors.Is(err, ErrNotFound) {
			t.Error("out of it:", err)
		}
		if n, err := r.CountOwned(ctx, ada, atBobs, model.ObjectWorkspace, its); err != nil || n != 0 {
			t.Error("out of it, Ada owns", n, err)
		}
		if n, err := r.DeleteStrayRelations(ctx, model.ObjectWorkspace); err != nil || n != 1 {
			t.Error("deleted", n, err)
		}
	})
}

// An admin is one of the organization asked about, and no other.
func TestIsAdmin(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, db *gorm.DB) {
		must(t, join(db, 31, adas, bob),
			db.Table("addon_authn_members").Where("id = ?", 31).Update("role", 2).Error)
		r := repo(db)
		for _, c := range []struct {
			user, organization int64
			want               bool
		}{{ada, adas, true}, {bob, adas, false}, {ada, bobs, false}} {
			if got, err := r.IsAdmin(ctx, c.user, c.organization); got != c.want || err != nil {
				t.Errorf("%d in %d: %v, %v", c.user, c.organization, got, err)
			}
		}
	})
}
