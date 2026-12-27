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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
)

const errDown err = "database unavailable"

var (
	ctx = context.Background()
	at  = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
)

// store is a repository on a database of the test's.
type store struct {
	Repository
	t  *testing.T
	db *gorm.DB
	// again opens the same database as another instance does.
	again func() *store
	// dsn opens it from another process.
	dsn string
}

func storeOn(t *testing.T, open func() gorm.Dialector) *store {
	t.Helper()
	db, err := columnstest.Open(open(), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if conns, err := db.DB(); err == nil {
			_ = conns.Close()
		}
	})
	return &store{t: t, db: db, again: func() *store { return storeOn(t, open) }, Repository: New(Params{
		DB:       func(context.Context) *gorm.DB { return db },
		Accounts: func(tx *gorm.DB) *gorm.DB { return tx.Table("users").Select("id").Where("deleted_at IS NULL") },
	})}
}

// migratedSQLite and migratedPostgres are databases with the server's tables
// and the add-on's, made once, which each test has a copy of: a file, and one
// AGENTRQ_TEST_POSTGRES_DSN's server has, "" without that.
var (
	migratedSQLite   []byte
	migratedPostgres string
	postgresDSN      = os.Getenv("AGENTRQ_TEST_POSTGRES_DSN")
	postgresAdmin    *gorm.DB
)

func TestMain(m *testing.M) {
	os.Exit(func() int {
		check := func(err error) {
			if err != nil {
				panic(err)
			}
		}
		migrate := func(d gorm.Dialector) {
			db, err := columnstest.Open(d, &gorm.Config{Logger: logger.Discard})
			check(err)
			check(peopletest.Migrate(db))
			check(db.AutoMigrate(&model.Account{}, &model.Organization{}, &model.Member{}))
			conns, err := db.DB()
			check(err)
			check(conns.Close())
		}
		dir, err := os.MkdirTemp("", "authn")
		check(err)
		defer os.RemoveAll(dir)
		file := filepath.Join(dir, "a.db")
		migrate(sqlite.Open("file:" + file))
		migratedSQLite, err = os.ReadFile(file)
		check(err)
		if postgresDSN != "" {
			postgresAdmin, err = columnstest.Open(postgres.Open(postgresDSN), &gorm.Config{})
			check(err)
			migratedPostgres = fmt.Sprintf("authn_%d", time.Now().UnixNano())
			check(postgresAdmin.Exec("CREATE DATABASE " + migratedPostgres).Error)
			defer postgresAdmin.Exec("DROP DATABASE " + migratedPostgres + " WITH (FORCE)")
			migrate(postgres.Open(postgresDSN + " dbname=" + migratedPostgres))
		}
		return m.Run()
	}())
}

// newSQLite opens a new SQLite database, as the server does.
func newSQLite(t *testing.T) *store {
	t.Helper()
	return newSQLiteOn(t, "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate")
}

// newSQLiteOn opens a new SQLite database with a DSN's options.
func newSQLiteOn(t *testing.T, options string) *store {
	t.Helper()
	dir, err := os.MkdirTemp("", "authn") // not t.TempDir: its # would end the DSN's path
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	file := filepath.Join(dir, "a.db")
	if err := os.WriteFile(file, migratedSQLite, 0o600); err != nil {
		t.Fatal(err)
	}
	s := storeOn(t, func() gorm.Dialector {
		return sqlite.Open("file:" + file + options)
	})
	s.dsn = "file:" + file + options
	return s
}

// onEach runs run on a new SQLite database, and on a new Postgres one when
// AGENTRQ_TEST_POSTGRES_DSN names a server.
func onEach(t *testing.T, run func(t *testing.T, s *store)) {
	t.Run("sqlite", func(t *testing.T) { run(t, newSQLite(t)) })
	if postgresDSN == "" {
		return
	}
	t.Run("postgres", func(t *testing.T) {
		name := fmt.Sprintf("%s_%d", migratedPostgres, ids.Add(1))
		if err := postgresAdmin.Exec("CREATE DATABASE " + name + " TEMPLATE " + migratedPostgres).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { postgresAdmin.Exec("DROP DATABASE " + name + " WITH (FORCE)") })
		s := storeOn(t, func() gorm.Dialector { return postgres.Open(postgresDSN + " dbname=" + name) })
		s.dsn = postgresDSN + " dbname=" + name
		run(t, s)
	})
}

func (s *store) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

// addAccounts makes accounts, and addDeleted one that was deleted.
func (s *store) addAccounts(ids ...int64) {
	s.t.Helper()
	rows := make([]map[string]any, len(ids))
	for i, id := range ids {
		rows[i] = map[string]any{"id": id, "email": fmt.Sprint(id, "@example.com")}
	}
	s.must(s.db.Table("users").CreateInBatches(rows, 500).Error)
}

func (s *store) addDeleted(id int64) {
	s.t.Helper()
	s.must(s.db.Table("users").Create(map[string]any{"id": id, "email": fmt.Sprint(id, "@deleted"), "deleted_at": at}).Error)
}

var ids atomic.Int64

// personal is a Personal organization for the account, its id a new one.
func personal(userID int64) model.Personal {
	id := 1_000_000 + ids.Add(1)
	return model.Personal{
		Organization: model.Organization{ID: id, CreatedAt: at, UpdatedAt: at, Name: "Personal", Plan: model.PlanFree},
		Member:       model.Member{ID: userID, CreatedAt: at, OrganizationID: id, UserID: userID, Role: model.RoleAdmin},
	}
}

// people are who is in an organization as "membership:account:role:name of
// the organization", by membership, and then how many organizations there are.
func (s *store) people() string {
	s.t.Helper()
	var rows []string
	var organizations int64
	s.must(s.db.Table("addon_authn_members AS m").Joins("LEFT JOIN addon_authn_organizations AS o ON o.id = m.organization_id").
		Order("m.id").Select("CONCAT(m.id, ':', m.user_id, ':', m.role, ':', o.name)").Scan(&rows).Error)
	s.must(s.db.Model(&model.Organization{}).Count(&organizations).Error)
	return strings.Join(append(rows, fmt.Sprint(organizations)), " ")
}

func (s *store) wantPeople(when, want string) {
	s.t.Helper()
	if got := s.people(); got != want {
		s.t.Errorf("%s, the people are %.200q, want %.200q", when, got, want)
	}
}

// fail makes the nth statement of a kind from now on fail, and those after.
func (s *store) fail(op string, nth int) (stop func()) {
	s.t.Helper()
	seen, on := 0, true
	f := func(tx *gorm.DB) {
		if !on || tx.DryRun { // a subquery's is made for its text alone
			return
		}
		if seen++; seen >= nth {
			_ = tx.AddError(errDown)
		}
	}
	name := fmt.Sprint("test:fail", ids.Add(1))
	c := s.db.Callback()
	s.must(map[string]func() error{
		"create": func() error { return c.Create().Before("gorm:create").Register(name, f) },
		"query":  func() error { return c.Query().Before("gorm:query").Register(name, f) },
		"row":    func() error { return c.Row().Before("gorm:row").Register(name, f) },
		"update": func() error { return c.Update().Before("gorm:update").Register(name, f) },
		"delete": func() error { return c.Delete().Before("gorm:delete").Register(name, f) },
	}[op]())
	return func() { on = false }
}

func TestErrorsReadAsTheirText(t *testing.T) {
	if ErrNotFound.Error() != "not found" {
		t.Error(ErrNotFound)
	}
}

func TestCreatePersonal(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(7, 8)
		s.addDeleted(9)
		if _, err := s.PersonalID(ctx, 7); !errors.Is(err, ErrNotFound) {
			t.Errorf("an account with none has %v", err)
		}
		p := personal(7)
		if created, err := s.CreatePersonal(ctx, p); !created || err != nil {
			t.Errorf("created %v, %v", created, err)
		}
		// A second changes nothing, and the first stays.
		if created, err := s.CreatePersonal(ctx, personal(7)); created || err != nil {
			t.Errorf("created %v again, %v", created, err)
		}
		if id, err := s.PersonalID(ctx, 7); id != p.Organization.ID || err != nil {
			t.Errorf("found %d, %v, want %d", id, err, p.Organization.ID)
		}
		// Nobody else has it.
		if id, err := s.PersonalID(ctx, 8); !errors.Is(err, ErrNotFound) {
			t.Errorf("another account has %d, %v", id, err)
		}
		// A deleted account, or one that never was, gets none.
		for _, id := range []int64{9, 10, 0} {
			if created, err := s.CreatePersonal(ctx, personal(id)); created || !errors.Is(err, ErrNotFound) {
				t.Errorf("account %d: created %v, %v", id, created, err)
			}
		}
		s.wantPeople("one created", "7:7:1:Personal 1")
	})
}

// Another add-on hears of an organization in the transaction that makes it,
// once, and its error undoes it. Those that a start makes are not told.
func TestOnNewOrganization(t *testing.T) {
	t.Cleanup(func() { OnNewOrganization(nil) })
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(7, 8)
		p := personal(7)
		var told []int64
		OnNewOrganization(func(_ *gorm.DB, id int64) error {
			told = append(told, id)
			return errDown
		})
		if created, err := s.CreatePersonal(ctx, p); created || !errors.Is(err, errDown) {
			t.Errorf("refused: created %v, %v", created, err)
		}
		s.wantPeople("one refused", "0")
		OnNewOrganization(func(tx *gorm.DB, id int64) error {
			told = append(told, id)
			var n int64
			if err := Organizations(tx).Where("id = ?", id).Count(&n).Error; err != nil || n != 1 {
				t.Errorf("told before it is there: %d, %v", n, err)
			}
			return nil
		})
		for range 2 {
			if _, err := s.CreatePersonal(ctx, p); err != nil {
				t.Error(err)
			}
		}
		if want := []int64{p.Organization.ID, p.Organization.ID}; !slices.Equal(told, want) {
			t.Errorf("told %v, want %v", told, want)
		}
		if c, err := s.CreateMissingPersonal(ctx, personal); err != nil || c.Created != 1 || len(told) != 2 {
			t.Errorf("a start: %+v, %v, told %v", c, err, told)
		}
	})
}

func TestCreatePersonalFails(t *testing.T) {
	for _, c := range []struct {
		op  string
		nth int
	}{{"create", 1}, {"query", 1}, {"create", 2}} {
		onEach(t, func(t *testing.T, s *store) {
			s.addAccounts(7)
			stop := s.fail(c.op, c.nth)
			if created, err := s.CreatePersonal(ctx, personal(7)); created || !errors.Is(err, errDown) {
				t.Errorf("%s %d failing: created %v, %v", c.op, c.nth, created, err)
			}
			stop()
			s.wantPeople("after "+c.op, "0")
		})
	}
}

// Many first requests of one person at once, on two instances, make one
// organization.
func TestCreatePersonalAtOnce(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(7)
		instances := []*store{s, s.again()}
		var created atomic.Int64
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				ok, err := instances[i%2].CreatePersonal(ctx, personal(7))
				if err != nil {
					t.Error(err)
				}
				if ok {
					created.Add(1)
				}
			})
		}
		wg.Wait()
		if created.Load() != 1 {
			t.Errorf("%d of them created it", created.Load())
		}
		s.wantPeople("20 at once", "7:7:1:Personal 1")
	})
}

// An upgrade gives every account its own organization, root's too and a
// deleted one's not. Again, it changes nothing but for accounts made since.
func TestCreateMissingPersonal(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		many := make([]int64, 1201) // more than two batches
		for i := range many {
			many[i] = int64(100 + i)
		}
		s.addAccounts(append(many, 1)...)
		s.addDeleted(50)
		if c, err := s.CreateMissingPersonal(ctx, personal); err != nil || c != (model.Counts{Accounts: 1202, Members: 1202, Organizations: 1202, Created: 1202}) {
			t.Fatalf("counted %+v, %v", c, err)
		}
		before := s.people()
		if !strings.HasPrefix(before, "1:1:1:Personal 100:100:1:Personal ") || strings.Contains(before, "50:50:") || !strings.HasSuffix(before, " 1202") {
			t.Errorf("the people are %.200s", before)
		}
		if c, err := s.CreateMissingPersonal(ctx, personal); err != nil || c != (model.Counts{Accounts: 1202, Members: 1202, Organizations: 1202}) {
			t.Errorf("again, counted %+v, %v", c, err)
		}
		s.wantPeople("again", before)
		s.addAccounts(5000)
		if c, err := s.CreateMissingPersonal(ctx, personal); err != nil || c.Created != 1 || c.Accounts != 1203 {
			t.Errorf("with one more account, counted %+v, %v", c, err)
		}
	})
}

// A membership that is not of the person's own organization as its admin
// stops it, with nothing written for the others.
func TestCreateMissingPersonalMismatch(t *testing.T) {
	for name, wrong := range map[string]func(p *model.Personal, s *store){
		"no organization": func(p *model.Personal, s *store) { s.must(s.db.Create(&p.Member).Error) },
		"no admin": func(p *model.Personal, s *store) {
			p.Member.Role = model.RoleMember
			s.must(errors.Join(s.db.Create(&p.Member).Error, s.db.Create(&p.Organization).Error))
		},
		"another's membership": func(p *model.Personal, s *store) {
			p.Member.UserID = 8
			s.must(errors.Join(s.db.Create(&p.Member).Error, s.db.Create(&p.Organization).Error))
		},
	} {
		onEach(t, func(t *testing.T, s *store) {
			s.addAccounts(7, 8)
			p := personal(7)
			wrong(&p, s)
			before := s.people()
			_, err := s.CreateMissingPersonal(ctx, personal)
			if !errors.Is(err, ErrCounts) || !strings.HasPrefix(err.Error(), ErrCounts.Error()+": 2 accounts, 1 admins of their own") && name != "no organization" {
				t.Errorf("%s: %v", name, err)
			}
			s.wantPeople(name, before)
		})
	}
	// Two people in one Personal organization is one too few.
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(7, 8)
		p, q := personal(7), personal(8)
		q.Member.OrganizationID = p.Organization.ID
		s.must(errors.Join(s.db.Create(&p.Member).Error, s.db.Create(&q.Member).Error, s.db.Create(&p.Organization).Error))
		if _, err := s.CreateMissingPersonal(ctx, personal); !errors.Is(err, ErrCounts) || !strings.HasSuffix(err.Error(), "2 accounts, 2 admins of their own, 1 organizations") {
			t.Errorf("shared: %v", err)
		}
	})
}

// An error half way leaves nothing behind.
func TestCreateMissingPersonalFails(t *testing.T) {
	for _, c := range []struct {
		op  string
		nth int
	}{
		{"update", 1}, {"query", 1}, {"create", 1}, {"create", 2}, // the second batch of memberships
		{"create", 3}, {"create", 4}, // and of organizations
		{"row", 1}, // the counts
	} {
		onEach(t, func(t *testing.T, s *store) {
			many := make([]int64, 600)
			for i := range many {
				many[i] = int64(100 + i)
			}
			s.addAccounts(many...)
			stop := s.fail(c.op, c.nth)
			if _, err := s.CreateMissingPersonal(ctx, personal); !errors.Is(err, errDown) {
				t.Errorf("%s %d failing: %v", c.op, c.nth, err)
			}
			stop()
			s.wantPeople(fmt.Sprint("after ", c.op, " ", c.nth), "0")
			// The next start does it all.
			if n, err := s.CreateMissingPersonal(ctx, personal); err != nil || n.Created != 600 {
				t.Errorf("the next start: %+v, %v", n, err)
			}
		})
	}
}

// A SQLite DSN of an operator's own may leave _txlock=immediate out. A write
// that comes after a transaction's first read then waits for it, and does not
// fail it.
func TestAWriteMeanwhileOnAnOperatorsDSN(t *testing.T) {
	for name, do := range map[string]func(s *store) error{
		"a start": func(s *store) error { _, err := s.CreateMissingPersonal(ctx, personal); return err },
		"a move":  func(s *store) error { return s.MoveAccounts(ctx, []model.Move{{OldID: 42, NewID: 1}}) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newSQLiteOn(t, "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
			s.addAccounts(42)
			if _, err := s.CreatePersonal(ctx, personal(42)); err != nil {
				t.Fatal(err)
			}
			s.addAccounts(43)
			other, once, wrote := s.again(), sync.Once{}, make(chan error, 1)
			s.must(s.db.Callback().Query().After("gorm:query").Register("test:meanwhile", func(tx *gorm.DB) {
				if tx.DryRun {
					return
				}
				once.Do(func() {
					done := make(chan struct{})
					go func() {
						defer close(done)
						wrote <- other.db.Exec("UPDATE users SET name = 'x' WHERE id = 43").Error
					}()
					select {
					case <-done:
					case <-time.After(300 * time.Millisecond): // it waits for the transaction
					}
				})
			}))
			if err := do(s); err != nil {
				t.Errorf("failed: %v", err)
			}
			if err := <-wrote; err != nil {
				t.Errorf("the other write failed: %v", err)
			}
		})
	}
}

// Instances starting together, with people signing in meanwhile, give each
// account one organization, and all start.
func TestCreateMissingPersonalAtOnce(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		many := make([]int64, 1500)
		for i := range many {
			many[i] = int64(100 + i)
		}
		s.addAccounts(many...)
		var created atomic.Int64
		var wg sync.WaitGroup
		for range 4 {
			other := s.again()
			wg.Go(func() {
				c, err := other.CreateMissingPersonal(ctx, personal)
				if err != nil {
					t.Error(err)
				}
				created.Add(c.Created)
			})
		}
		wg.Go(func() {
			for i := range 20 {
				ok, err := s.CreatePersonal(ctx, personal(many[len(many)-1-i*7]))
				if err != nil {
					t.Error(err)
				}
				if ok {
					created.Add(1)
				}
			}
		})
		wg.Wait()
		if created.Load() != 1500 {
			t.Errorf("created %d between them", created.Load())
		}
		if got := s.people(); !strings.HasSuffix(got, " 1500") || strings.Count(got, ":Personal") != 1500 {
			t.Errorf("%d memberships of a Personal organization: %.100s", strings.Count(got, ":Personal"), got)
		}
	})
}

// pgError is an error of Postgres'.
type pgError string

func (e pgError) Error() string    { return string(e) }
func (e pgError) SQLState() string { return string(e) }

// It starts over from another transaction's doing only, and not for ever.
func TestCreateMissingPersonalStartsOver(t *testing.T) {
	for _, c := range []struct {
		err   error
		times int
		tries int
	}{
		{pgError("40001"), 2, 3}, {fmt.Errorf("insert: %w", pgError("40P01")), 1, 2}, {pgError("40001"), 99, attempts},
		{pgError("23505"), 99, 1}, {errDown, 99, 1},
	} {
		s := newSQLite(t)
		s.addAccounts(7)
		tries := 0
		s.must(s.db.Callback().Create().Before("gorm:create").Register("test:busy", func(tx *gorm.DB) {
			if tx.Statement.Table != "addon_authn_members" {
				return
			}
			if tries++; tries <= c.times {
				_ = tx.AddError(c.err)
			}
		}))
		_, err := s.CreateMissingPersonal(ctx, personal)
		if tries != c.tries || (err == nil) != (c.times < c.tries) {
			t.Errorf("%v, %d times: tried %d times, want %d: %v", c.err, c.times, tries, c.tries, err)
		}
	}
}

// On Postgres every count is of one moment; SQLite needs no asking.
func TestSnapshot(t *testing.T) {
	pg := &gorm.DB{Config: &gorm.Config{Dialector: postgres.Dialector{}}}
	if o := snapshot(pg); len(o) != 1 || o[0].Isolation.String() != "Repeatable Read" {
		t.Errorf("on Postgres: %v", o)
	}
	if o := snapshot(&gorm.DB{Config: &gorm.Config{Dialector: sqlite.Dialector{}}}); o != nil {
		t.Errorf("on SQLite: %v", o)
	}
}

func TestOrganization(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(7, 8)
		p, q := personal(7), personal(8)
		for _, p := range []model.Personal{p, q} {
			if _, err := s.CreatePersonal(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		// A person who joined later, under an id of the membership's own.
		s.must(s.db.Create(&model.Member{ID: 3, CreatedAt: at.Add(time.Hour), OrganizationID: p.Organization.ID, UserID: 8, Role: model.RoleMember}).Error)
		o, members, err := s.Organization(ctx, p.Organization.ID)
		if err != nil || o.ID != p.Organization.ID || o.Name != "Personal" || o.Plan != model.PlanFree {
			t.Errorf("read %+v, %v", o, err)
		}
		var who []int64
		for _, m := range members {
			who = append(who, m.UserID)
		}
		if !slices.Equal(who, []int64{7, 8}) {
			t.Errorf("its people are %v", who)
		}
		// Their default stays their own.
		if id, err := s.PersonalID(ctx, 8); id != q.Organization.ID || err != nil {
			t.Errorf("with a second membership, the default is %d, %v, want %d", id, err, q.Organization.ID)
		}
		if _, _, err := s.Organization(ctx, 5); !errors.Is(err, ErrNotFound) {
			t.Errorf("one that is not there: %v", err)
		}
		for nth := range 2 {
			stop := s.fail("query", nth+1)
			if _, _, err := s.Organization(ctx, p.Organization.ID); !errors.Is(err, errDown) {
				t.Errorf("read %d failing: %v", nth+1, err)
			}
			stop()
		}
		stop := s.fail("query", 1)
		defer stop()
		if _, err := s.PersonalID(ctx, 7); !errors.Is(err, errDown) {
			t.Errorf("the default not read: %v", err)
		}
	})
}

// An account's new id moves its memberships, the Personal one's id with it,
// and no other id of the same number. Again, nothing changes.
func TestMoveAccounts(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(42, 7)
		mine, theirs := personal(42), personal(7)
		// An organization whose own id is the account's old one stays.
		theirs.Organization.ID, theirs.Member.OrganizationID = 42, 42
		for _, p := range []model.Personal{mine, theirs} {
			if _, err := s.CreatePersonal(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		s.must(s.db.Create(&model.Member{ID: 900, CreatedAt: at, OrganizationID: 42, UserID: 42, Role: model.RoleMember}).Error)
		moves := []model.Move{{OldID: 0, NewID: 1}, {OldID: 1, NewID: 1}, {OldID: 42, NewID: 43}, {OldID: 43, NewID: 1}}
		for range 2 {
			s.must(s.MoveAccounts(ctx, moves))
			s.wantPeople("moved", "1:1:1:Personal 7:7:1:Personal 900:1:2:Personal 2")
		}
		if id, err := s.PersonalID(ctx, 1); id != mine.Organization.ID || err != nil {
			t.Errorf("the default is %d, %v, want %d", id, err, mine.Organization.ID)
		}
	})
}

// Two Personal organizations, of the old id and of the new, become one.
func TestMoveAccountOntoAnother(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(42, 1)
		old, now := personal(42), personal(1)
		for _, p := range []model.Personal{old, now} {
			if _, err := s.CreatePersonal(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		s.must(s.MoveAccounts(ctx, []model.Move{{OldID: 42, NewID: 1}}))
		s.wantPeople("moved onto another", "1:1:1:Personal 1")
		if id, _ := s.PersonalID(ctx, 1); id != now.Organization.ID {
			t.Errorf("%d stayed, want %d", id, now.Organization.ID)
		}
	})
}

// A failure moves nothing.
func TestMoveAccountsFails(t *testing.T) {
	for _, c := range []struct {
		op    string
		nth   int
		taken bool
	}{{"query", 1, false}, {"update", 1, false}, {"update", 2, false}, {"update", 3, false}, {"query", 2, true}, {"delete", 1, true}, {"delete", 2, true}} {
		onEach(t, func(t *testing.T, s *store) {
			s.addAccounts(42, 1)
			accounts := []int64{42}
			if c.taken {
				accounts = append(accounts, 1)
			}
			for _, id := range accounts {
				if _, err := s.CreatePersonal(ctx, personal(id)); err != nil {
					t.Fatal(err)
				}
			}
			before := s.people()
			stop := s.fail(c.op, c.nth)
			if err := s.MoveAccounts(ctx, []model.Move{{OldID: 42, NewID: 1}}); !errors.Is(err, errDown) {
				t.Errorf("%s %d failing: %v", c.op, c.nth, err)
			}
			stop()
			s.wantPeople(fmt.Sprint("after ", c.op, " ", c.nth), before)
		})
	}
}

// A deleted account's organization goes with everyone's membership of it, and
// so do its own memberships elsewhere; nobody else's.
func TestDeleteAccount(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(7, 8)
		p, q := personal(7), personal(8)
		for _, p := range []model.Personal{p, q} {
			if _, err := s.CreatePersonal(ctx, p); err != nil {
				t.Fatal(err)
			}
		}
		s.must(s.db.Create(&[]model.Member{
			{ID: 900, CreatedAt: at, OrganizationID: q.Organization.ID, UserID: 7, Role: model.RoleMember},
			{ID: 901, CreatedAt: at, OrganizationID: p.Organization.ID, UserID: 8, Role: model.RoleMember},
		}).Error)
		for _, op := range []string{"query", "delete"} {
			stop := s.fail(op, 1)
			if err := s.db.Transaction(func(tx *gorm.DB) error { return DeleteAccount(tx, 7) }); !errors.Is(err, errDown) {
				t.Errorf("%s failing: %v", op, err)
			}
			stop()
		}
		for range 2 {
			s.must(s.db.Transaction(func(tx *gorm.DB) error { return DeleteAccount(tx, 7) }))
			s.wantPeople("deleted", "8:8:1:Personal 1")
		}
	})
}

// What another add-on reads the organizations by.
func TestMembershipsAndOrganizations(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		p := personal(7)
		s.must(s.db.Create(&p.Member).Error)
		s.must(s.db.Create(&p.Organization).Error)
		var members []model.Member
		s.must(Memberships(s.db).Scan(&members).Error)
		if len(members) != 1 || members[0] != (model.Member{ID: 7, OrganizationID: p.Organization.ID, UserID: 7}) {
			t.Errorf("the memberships are %+v", members)
		}
		var ids []int64
		s.must(Organizations(s.db).Scan(&ids).Error)
		if len(ids) != 1 || ids[0] != p.Organization.ID {
			t.Errorf("the organizations are %v", ids)
		}
		var named model.Organization
		s.must(OrganizationNames(s.db).Scan(&named).Error)
		if named.ID != p.Organization.ID || named.Name != p.Organization.Name || named.Name == "" {
			t.Errorf("it is called %+v", named)
		}
		s.must(s.db.Create(&model.Member{ID: 9, OrganizationID: p.Organization.ID, UserID: 8, Role: model.RoleMember}).Error)
		var admins []model.Member
		s.must(Admins(s.db).Scan(&admins).Error)
		if len(admins) != 1 || admins[0] != (model.Member{OrganizationID: p.Organization.ID, UserID: 7}) {
			t.Errorf("the admins are %+v", admins)
		}
	})
}

// Only who has an organization holds one, and holding it changes nothing.
func TestHoldPersonal(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		p := personal(7)
		s.must(s.db.Create(&p.Member).Error)
		s.must(s.db.Create(&p.Organization).Error)
		var before, after model.Organization
		s.must(s.db.Take(&before).Error)
		for user, want := range map[int64]bool{7: true, 8: false} {
			if held, err := HoldPersonal(s.db, user); held != want || err != nil {
				t.Errorf("held for %d: %v, %v", user, held, err)
			}
		}
		s.must(s.db.Take(&after).Error)
		if after != before {
			t.Errorf("holding made %+v of %+v", after, before)
		}
	})
}
