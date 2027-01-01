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
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/frozen"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq/backend/addon"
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
			check(db.AutoMigrate(&model.Account{}, &model.Organization{}, &model.Member{}, &model.Frozen{}, &model.Invitation{}, &model.InvitationEmails{}, &model.Guest{}))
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
		"raw":    func() error { return c.Raw().Before("gorm:raw").Register(name, f) },
	}[op]())
	return func() { on = false }
}

func TestErrorsReadAsTheirText(t *testing.T) {
	if ErrNotFound.Error() != "not found" {
		t.Error(ErrNotFound)
	}
}

// pgError is an error of Postgres'.
type pgError string

func (e pgError) Error() string { return string(e) }

func (e pgError) SQLState() string { return string(e) }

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
			s.must(s.db.Create(&p.Member).Error)
			s.must(s.db.Create(&p.Organization).Error)
		}
		// A person who joined later, under an id of the membership's own.
		s.must(s.db.Create(&model.Member{ID: 3, CreatedAt: at.Add(time.Hour), OrganizationID: p.Organization.ID, UserID: 8, Role: model.RoleMember}).Error)
		o, err := s.GetOrganization(ctx, p.Organization.ID)
		if err != nil || o.ID != p.Organization.ID || o.Name != "Personal" || o.Plan != model.PlanFree {
			t.Errorf("read %+v, %v", o, err)
		}
		members, err := s.ListMembers(ctx, p.Organization.ID)
		s.must(err)
		var who []int64
		for _, m := range members {
			who = append(who, m.UserID)
		}
		if !slices.Equal(who, []int64{7, 8}) {
			t.Errorf("its people are %v", who)
		}
		// Their default stays their own.
		if id, err := s.GetPersonalID(ctx, 8); id != q.Organization.ID || err != nil {
			t.Errorf("with a second membership, the default is %d, %v, want %d", id, err, q.Organization.ID)
		}
		if _, err := s.GetOrganization(ctx, 5); !errors.Is(err, ErrNotFound) {
			t.Errorf("one that is not there: %v", err)
		}
		for name, read := range map[string]func() error{
			"the organization": func() error { _, err := s.GetOrganization(ctx, p.Organization.ID); return err },
			"its people":       func() error { _, err := s.ListMembers(ctx, p.Organization.ID); return err },
			"the default":      func() error { _, err := s.GetPersonalID(ctx, 7); return err },
		} {
			stop := s.fail("query", 1)
			if err := read(); !errors.Is(err, errDown) {
				t.Errorf("%s not read: %v", name, err)
			}
			stop()
		}
	})
}

// A person works on the accounts of their own memberships and nobody else's,
// as the database has them now, on every instance at once. A read that failed
// is no answer.
func TestWhereAPersonWorks(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		p, q, r := personal(7), personal(8), personal(9)
		p.Organization.Name = "Acme"
		for _, o := range []model.Personal{r, q, p} {
			s.must(s.db.Create(&o.Member).Error)
			s.must(s.db.Create(&o.Organization).Error)
		}
		// 8 joined 9's before they had their own, and 7's after.
		for id, m := range map[int64]model.Member{
			3: {CreatedAt: at.Add(time.Hour), OrganizationID: p.Organization.ID, Role: model.RoleMember},
			4: {CreatedAt: at.Add(-time.Hour), OrganizationID: r.Organization.ID, Role: model.RoleAdmin},
		} {
			m.ID, m.UserID = id, 8
			s.must(s.db.Create(&m).Error)
		}
		other := s.again()
		may := func(user, account int64, want bool) {
			t.Helper()
			for _, on := range []*store{s, other} {
				if got, err := on.HasMember(ctx, user, account); got != want || err != nil {
					t.Errorf("%d works on %d: %v, %v", user, account, got, err)
				}
			}
		}
		may(7, 7, true)
		may(8, 8, true)
		may(8, 3, true)
		may(8, 4, true)
		may(8, 7, false) // the founder's account is the founder's alone
		may(8, 9, false)
		may(7, 8, false)
		may(7, 3, false) // and a member's is the member's
		may(8, 5, false) // no such account
		may(5, 7, false)
		if id, err := s.GetMembershipPlace(ctx, 8, 3); id != p.Organization.ID || err != nil {
			t.Errorf("the organization of 3: %d, %v", id, err)
		}
		for _, no := range [][2]int64{{8, 7}, {7, 3}, {8, 5}} {
			if id, err := s.GetMembershipPlace(ctx, no[0], no[1]); id != 0 || !errors.Is(err, ErrNotFound) {
				t.Errorf("the organization of %d for %d: %d, %v", no[1], no[0], id, err)
			}
		}
		for _, account := range []int64{8, 3} {
			if both, err := s.HaveGitLab(ctx, 8, 3); both || err != nil {
				t.Errorf("before %d: %v, %v", account, both, err)
			}
			s.must(s.db.Exec("INSERT INTO gitlab_connections (id, user_id) VALUES (?, ?)", account, account).Error)
		}
		if both, err := s.HaveGitLab(ctx, 8, 3); !both || err != nil {
			t.Errorf("both: %v, %v", both, err)
		}
		joined, err := s.ListJoined(ctx, 8)
		want := []model.Joined{
			{AccountID: 8, OwnerID: 8, Name: "Personal", Role: model.RoleAdmin},
			{AccountID: 4, OwnerID: 9, Name: "Personal", Role: model.RoleAdmin},
			{AccountID: 3, OwnerID: 7, Name: "Acme", Role: model.RoleMember},
		}
		if err != nil || !slices.Equal(joined, want) {
			t.Errorf("8 works on %+v, %v, want %+v", joined, err, want)
		}
		if joined, err := s.ListJoined(ctx, 5); err != nil || len(joined) != 0 {
			t.Errorf("nobody works on %+v, %v", joined, err)
		}
		s.must(s.db.Exec("DELETE FROM addon_authn_members WHERE id = 3").Error)
		may(8, 3, false)
		may(8, 4, true)
		s.fail("query", 1)
		s.fail("row", 1)
		if got, err := s.HasMember(ctx, 8, 4); got || !errors.Is(err, errDown) {
			t.Errorf("not read: %v, %v", got, err)
		}
		s.fail("query", 1)
		if got, err := s.GetMembershipPlace(ctx, 8, 4); got != 0 || !errors.Is(err, errDown) {
			t.Errorf("not read: %v, %v", got, err)
		}
		if got, err := s.ListJoined(ctx, 8); len(got) != 0 || !errors.Is(err, errDown) {
			t.Errorf("not read: %v, %v", got, err)
		}
		s.fail("query", 1)
		if both, err := s.HaveGitLab(ctx, 8, 3); both || !errors.Is(err, errDown) {
			t.Errorf("not read: %v, %v", both, err)
		}
	})
}

// Who is out leaves their account behind, one in each organization, until they
// are in again.
func TestFrozen(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.must(s.db.Create(&[]model.Member{
			{ID: 7, OrganizationID: 70, UserID: 7, Role: model.RoleAdmin},
			{ID: 90, OrganizationID: 70, UserID: 8, Role: model.RoleMember},
			{ID: 91, OrganizationID: 80, UserID: 8, Role: model.RoleMember},
		}).Error)
		frozen := func(organization, user, want int64) {
			t.Helper()
			got, err := s.GetFrozen(ctx, organization, user)
			if got != want || (want == 0) != errors.Is(err, ErrNotFound) || want != 0 && err != nil {
				t.Errorf("%d left %d in %d, %v, want %d", user, got, organization, err, want)
			}
		}
		listed := func(want ...int64) {
			t.Helper()
			if ids, err := s.ListFrozen(ctx); err != nil || !slices.Equal(ids, want) {
				t.Errorf("frozen are %v, %v, want %v", ids, err, want)
			}
		}
		listed()
		frozen(70, 8, 0)
		s.must(s.SaveFrozen(ctx, model.Frozen{ID: 92, CreatedAt: at, OrganizationID: 60, UserID: 8}))
		s.must(s.FreezeMemberships(ctx, 8))
		listed(90, 91, 92)
		frozen(70, 8, 90)
		frozen(80, 8, 91)
		frozen(70, 7, 0)
		s.must(s.DeleteFrozen(ctx, 90))
		listed(91, 92)
		frozen(70, 8, 0)

		stop := s.fail("create", 1)
		if err := s.FreezeMemberships(ctx, 8); !errors.Is(err, errDown) {
			t.Errorf("not frozen: %v", err)
		}
		stop()

		s.fail("query", 1)
		s.fail("create", 1)
		s.fail("delete", 1)
		for name, step := range map[string]func() error{
			"one not read": func() error { _, err := s.GetFrozen(ctx, 70, 8); return err },
			"not listed":   func() error { _, err := s.ListFrozen(ctx); return err },
			"none read":    func() error { return s.FreezeMemberships(ctx, 8) },
			"not saved":    func() error { return s.SaveFrozen(ctx, model.Frozen{ID: 93}) },
			"not let go":   func() error { return s.DeleteFrozen(ctx, 91) },
		} {
			if err := step(); !errors.Is(err, errDown) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

// Who listens is told of each frozen account that is not its person's own,
// and a refusal fails the freezing.
func TestAFrozenAccountIsToldOf(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		var told []int64
		var answer error
		frozen.On(func(_ *gorm.DB, id int64) error {
			told = append(told, id)
			return answer
		})
		defer frozen.On(nil)
		s.must(s.SaveFrozen(ctx, model.Frozen{ID: 92, CreatedAt: at, OrganizationID: 60, UserID: 8}))
		s.must(s.SaveFrozen(ctx, model.Frozen{ID: 7, CreatedAt: at, OrganizationID: 70, UserID: 7}))
		s.must(s.db.Create(&model.Member{ID: 93, CreatedAt: at, OrganizationID: 80, UserID: 8, Role: model.RoleMember}).Error)
		s.must(s.FreezeMemberships(ctx, 8))
		if !slices.Equal(told, []int64{92, 93}) {
			t.Errorf("told of %v", told)
		}
		answer = errDown
		if err := s.SaveFrozen(ctx, model.Frozen{ID: 94, CreatedAt: at, OrganizationID: 90, UserID: 8}); !errors.Is(err, errDown) {
			t.Errorf("a refusal: %v", err)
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

// An organization has the accounts of its members and the frozen ones, and
// each account is one person's in one organization.
func TestOrganizationAccounts(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.must(s.db.Create(&[]model.Member{
			{ID: 7, OrganizationID: 70, UserID: 7, Role: model.RoleAdmin},
			{ID: 90, OrganizationID: 70, UserID: 8, Role: model.RoleMember},
			{ID: 8, OrganizationID: 80, UserID: 8, Role: model.RoleAdmin},
		}).Error)
		s.must(s.db.Create(&[]model.Frozen{{ID: 91, OrganizationID: 70, UserID: 9}, {ID: 92, OrganizationID: 80, UserID: 7}}).Error)
		for of, want := range map[int64][]int64{70: {7, 90, 91}, 80: {8, 92}, 1: nil} {
			var ids []int64
			s.must(OrganizationAccounts(s.db, of).Scan(&ids).Error)
			slices.Sort(ids)
			if !slices.Equal(ids, want) {
				t.Errorf("organization %d has the accounts %v", of, ids)
			}
		}
		if members, err := MemberAccounts(s.db, 70); err != nil || !slices.Equal(members, []int64{7, 90}) {
			t.Errorf("the accounts of the members are %v, %v", members, err)
		}
		// Of several, and as a part of another statement.
		var ids []int64
		s.must(s.db.Model(&model.Member{}).Where("id IN (?)", OrganizationAccounts(s.db, s.db.Model(&model.Member{}).Select("organization_id").Where("id = ?", 8))).Pluck("id", &ids).Error)
		if !slices.Equal(ids, []int64{8}) {
			t.Errorf("of the organization of account 8 the members are %v", ids)
		}
		for account, want := range map[int64][2]int64{7: {7, 70}, 90: {8, 70}, 91: {9, 70}, 92: {7, 80}} {
			if person, org, err := AccountOf(s.db, account); err != nil || person != want[0] || org != want[1] {
				t.Errorf("account %d is of %d in %d, %v", account, person, org, err)
			}
		}
		if _, _, err := AccountOf(s.db, 9); !errors.Is(err, ErrNotFound) {
			t.Errorf("a person with no account of that id: %v", err)
		}
		want := []model.AccountPlace{{ID: 7, UserID: 7, OrganizationID: 70}, {ID: 90, UserID: 8, OrganizationID: 70}, {ID: 91, UserID: 9, OrganizationID: 70}}
		if got, err := AccountsOf(s.db, []int64{91, 90, 9, 7}); err != nil || !slices.Equal(got, want) {
			t.Errorf("of several: %+v, %v", got, err)
		}
		// A person's new id reaches both.
		s.must(s.SaveMemberUser(ctx, 7, 70))
		for _, account := range []int64{7, 92} {
			if person, _, err := AccountOf(s.db, account); err != nil || person != 70 {
				t.Errorf("after the move, account %d is of %d, %v", account, person, err)
			}
		}
		for nth, what := range map[int]string{2: "frozen accounts", 1: "memberships"} {
			stop := s.fail("update", nth)
			if err := s.SaveMemberUser(ctx, 8, 9); !errors.Is(err, errDown) {
				t.Errorf("%s not moved: %v", what, err)
			}
			stop()
		}
		s.fail("row", 1)
		if _, _, err := AccountOf(s.db, 7); !errors.Is(err, errDown) {
			t.Errorf("not read: %v", err)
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

// Another add-on's step runs in the transaction that makes an organization, and
// its error undoes it.
func TestTellNew(t *testing.T) {
	t.Cleanup(func() { OnNewOrganization(nil) })
	onEach(t, func(t *testing.T, s *store) {
		OnNewOrganization(nil)
		p := personal(7)
		create := func() error {
			return s.Transaction(ctx, func(r Repository) error {
				if err := r.CreateOrganization(ctx, p.Organization); err != nil {
					return err
				}
				return r.TellNew(ctx, p.Organization.ID)
			})
		}
		there := func() (n int64) { s.must(Organizations(s.db).Count(&n).Error); return n }
		OnNewOrganization(func(*gorm.DB, int64) error { return errDown })
		if err := create(); !errors.Is(err, errDown) || there() != 0 {
			t.Errorf("refused: %v, %d there", err, there())
		}
		// What is to follow the commit follows it, and nothing follows none.
		after := 0
		follow := func(refuse error) {
			OnNewOrganization(func(tx *gorm.DB, _ int64) error {
				addon.AfterCommit(tx, func(context.Context) {
					if after++; there() != 1 {
						t.Error("before the organization is there")
					}
				})
				return refuse
			})
		}
		follow(errDown)
		if err := create(); !errors.Is(err, errDown) || after != 0 {
			t.Errorf("refused: %v, and followed %d times", err, after)
		}
		follow(nil)
		if err := create(); err != nil || after != 1 {
			t.Errorf("made: %v, and followed %d times", err, after)
		}
		s.must(s.db.Exec("DELETE FROM addon_authn_organizations").Error)
		OnNewOrganization(func(tx *gorm.DB, id int64) error {
			var n int64
			if err := Organizations(tx).Where("id = ?", id).Count(&n).Error; err != nil || n != 1 || id != p.Organization.ID {
				t.Errorf("told of %d before it is there: %v", id, err)
			}
			return nil
		})
		if err := create(); err != nil || there() != 1 {
			t.Errorf("made: %v, %d there", err, there())
		}
		OnNewOrganization(nil)
		if err := s.TellNew(ctx, 1); err != nil {
			t.Errorf("nobody to tell: %v", err)
		}
	})
}
