// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

var errDown = errors.New("database unavailable")

var (
	ctx = context.Background()
	at  = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
)

// store is a repository on a database of the test's.
type store struct {
	steps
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
	return &store{t: t, db: db, again: func() *store { return storeOn(t, open) }, steps: steps{repository.New(repository.Params{
		DB:       func(context.Context) *gorm.DB { return db },
		Accounts: func(tx *gorm.DB) *gorm.DB { return tx.Table("users").Select("id").Where("deleted_at IS NULL") },
	})}}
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
	// Most servers here are made without Teams, whose tables are not there then.
	accountmove.Have("teams", accountmove.Part{})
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
			check(db.AutoMigrate(&model.Account{}, &model.Organization{}, &model.Member{}, &model.Frozen{}, &model.Invitation{}, &model.InvitationEmails{}, &model.Guest{}))
			// Teams is built in with these tests, and hears of an account that
			// is closed and kept.
			check(db.AutoMigrate(teammodel.Models()...))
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

func TestCreatePersonal(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.addAccounts(7, 8)
		s.addDeleted(9)
		if _, err := s.PersonalID(ctx, 7); !errors.Is(err, repository.ErrNotFound) {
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
		if id, err := s.PersonalID(ctx, 8); !errors.Is(err, repository.ErrNotFound) {
			t.Errorf("another account has %d, %v", id, err)
		}
		// A deleted account, or one that never was, gets none.
		for _, id := range []int64{9, 10, 0} {
			if created, err := s.CreatePersonal(ctx, personal(id)); created || !errors.Is(err, repository.ErrNotFound) {
				t.Errorf("account %d: created %v, %v", id, created, err)
			}
		}
		s.wantPeople("one created", "7:7:1:Personal 1")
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
		if c, err := s.CreateMissingPersonal(ctx, personal); err != nil || c != (entity.Counts{Accounts: 1202, Members: 1202, Organizations: 1202, Created: 1202}) {
			t.Fatalf("counted %+v, %v", c, err)
		}
		before := s.people()
		if !strings.HasPrefix(before, "1:1:1:Personal 100:100:1:Personal ") || strings.Contains(before, "50:50:") || !strings.HasSuffix(before, " 1202") {
			t.Errorf("the people are %.200s", before)
		}
		if c, err := s.CreateMissingPersonal(ctx, personal); err != nil || c != (entity.Counts{Accounts: 1202, Members: 1202, Organizations: 1202}) {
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
			if !errors.Is(err, controller.ErrCounts) || !strings.HasPrefix(err.Error(), controller.ErrCounts.Error()+": 2 accounts, 1 admins of their own") && name != "no organization" {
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
		if _, err := s.CreateMissingPersonal(ctx, personal); !errors.Is(err, controller.ErrCounts) || !strings.HasSuffix(err.Error(), "2 accounts, 2 admins of their own, 1 organizations") {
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
		"a move":  func(s *store) error { return s.MoveAccounts(ctx, []entity.Move{{OldID: 42, NewID: 1}}) },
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

func (e pgError) Error() string { return string(e) }

func (e pgError) SQLState() string { return string(e) }

// It starts over from another transaction's doing only, and not for ever.
func TestCreateMissingPersonalStartsOver(t *testing.T) {
	for _, c := range []struct {
		err   error
		times int
		tries int
	}{
		{pgError("40001"), 2, 3}, {fmt.Errorf("insert: %w", pgError("40P01")), 1, 2}, {pgError("40001"), 99, controller.Attempts},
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
		moves := []entity.Move{{OldID: 0, NewID: 1}, {OldID: 1, NewID: 1}, {OldID: 42, NewID: 43}, {OldID: 43, NewID: 1}}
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
		s.must(s.MoveAccounts(ctx, []entity.Move{{OldID: 42, NewID: 1}}))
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
			if err := s.MoveAccounts(ctx, []entity.Move{{OldID: 42, NewID: 1}}); !errors.Is(err, errDown) {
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

// steps asks what the tests ask of the controller's steps and the
// repository's together.
type steps struct{ repository.Repository }

func (s steps) PersonalID(ctx context.Context, userID int64) (int64, error) {
	return s.GetPersonalID(ctx, userID)
}

func (s steps) CreatePersonal(ctx context.Context, p model.Personal) (bool, error) {
	return controller.CreatePersonal(ctx, s.Repository, organization(p))
}

func (s steps) CreateMissingPersonal(ctx context.Context, personal func(userID int64) model.Personal) (entity.Counts, error) {
	return controller.CreateMissingPersonal(ctx, s.Repository, func(userID int64) entity.Organization { return organization(personal(userID)) })
}

func (s steps) MoveAccounts(ctx context.Context, moves []entity.Move) error {
	return controller.MoveAccounts(ctx, s.Repository, moves)
}

// organization is p as the controller has a Personal organization.
func organization(p model.Personal) entity.Organization {
	o := entity.NewPersonal(p.Organization.ID, p.Member.UserID, p.Organization.CreatedAt)
	o.Name = p.Organization.Name
	return o
}

// DeleteAccount and CheckNew are what the server's hooks do, in tx.
func DeleteAccount(tx *gorm.DB, userID int64) error {
	return controller.DeleteAccount(ctx, repository.Within(tx), userID)
}

func CheckNew(tx *gorm.DB, id int64) error {
	return controller.CheckNew(ctx, repository.Within(tx), id)
}

// mover is a controller.Mover on a database, which may be told to refuse.
type mover struct {
	DB     *gorm.DB
	Lock   func(tx *gorm.DB) error
	Refuse error
}

func (m mover) on() controller.Mover {
	return controller.NewMover(repository.NewTables(m.DB, m.Lock))
}

func (m mover) Take() (entity.Moved, error)                   { return m.on().TakeUnless(m.Refuse) }
func (m mover) TakeUnless(refuse error) (entity.Moved, error) { return m.on().TakeUnless(refuse) }
func (m mover) GiveBack() (entity.Moved, error)               { return m.on().GiveBack() }
func (m mover) HaveMoved() (bool, error)                      { return m.on().HaveMoved() }
func (m mover) Close()                                        { m.on().Close() }

func HaveMoved(db *gorm.DB) (bool, error) { return mover{DB: db}.HaveMoved() }

func hasTable(db *gorm.DB, name string) (bool, error) {
	return repository.NewTables(db, nil).HasTable(ctx, name)
}
