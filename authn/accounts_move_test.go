// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq/backend/addon"
)

func (s *store) addAccount(id int64, email string, deletedAt *time.Time) {
	s.t.Helper()
	s.must(repository.Accounts{}.Create(s.db, addon.Account{ID: id, CreatedAt: at, UpdatedAt: at, Email: email, DeletedAt: deletedAt}))
}

// A sign-up beside the add-on's accounts is refused; root's never.
func TestCheckNew(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		check := func(when string, id int64, want error) {
			t.Helper()
			if err := s.db.Transaction(func(tx *gorm.DB) error { return CheckNew(tx, id) }); !errors.Is(err, want) || want == nil && err != nil {
				t.Errorf("%s: %v, want %v", when, err, want)
			}
		}
		check("nobody moved", 9, nil)
		s.addAccount(7, "a", &at)
		check("one that is there", 7, nil)
		check("one that is not", 9, controller.ErrAccountsElsewhere)
		check("root", 1, nil)
		stop := s.fail("query", 2)
		check("others not read", 9, errDown)
		stop()
	})
}

// lock stands in for the server's Host.LockAccounts, with its keys: the
// server's own is tried in the add-on's server tests.
func lock(tx *gorm.DB) error {
	if tx.Name() == "postgres" {
		return tx.Exec("SELECT pg_advisory_xact_lock(7018690069353554787)").Error
	}
	return repository.Within(tx).HoldWrites(ctx)
}

func (s *store) mover() mover { return mover{DB: s.db, Lock: lock} }

// fillUsers puts root and accounts of every kind in the server's table, as
// its releases wrote them, n of them besides the odd ones.
func (s *store) fillUsers(n int) {
	s.t.Helper()
	cleared := at.Add(time.Hour)
	rows := []map[string]any{
		{"id": 1, "created_at": at, "updated_at": at, "email": repository.RootEmail, "name": repository.RootName, "picture": ""},
		{"id": 20, "created_at": at, "updated_at": at, "email": "Ada@example.com", "name": "Ada", "picture": "https://x/a.png"},
		{"id": 21, "created_at": at, "updated_at": at, "email": "ada@example.com", "name": "", "picture": ""},
		{"id": 22, "created_at": at.Add(123456 * time.Microsecond), "updated_at": at.In(time.FixedZone("", 5*3600)), "email": "é'\"\\%_@example.com", "name": "Zoë 🙂\n", "picture": strings.Repeat("p", 5000)},
		{"id": 23, "email": "nothing-else@example.com"},
		{"id": 24},
		{"id": 25, "created_at": at, "updated_at": cleared, "email": "25@deleted", "deleted_at": at},
		{"id": 9007199254740993, "created_at": at, "updated_at": cleared, "email": "26@deleted", "name": "", "picture": "", "deleted_at": at, "cleared_at": cleared},
	}
	for i := range n {
		rows = append(rows, map[string]any{"id": 1000 + i, "created_at": at, "updated_at": at, "email": fmt.Sprint(i, "@example.com"), "name": fmt.Sprint("P", i)})
	}
	for _, r := range rows { // one by one: they have not the same columns
		s.must(s.db.Table("users").Create(r).Error)
	}
}

// dump is every value of a table's accounts but root's, as the database keeps
// it; "" when there is no such table.
func (s *store) dump(table string) string {
	s.t.Helper()
	there, err := hasTable(s.db, table)
	s.must(err)
	if !there {
		return ""
	}
	var parts []string
	for _, c := range strings.Split(model.AccountColumns, ", ") {
		text := "CAST(" + c + " AS TEXT)"
		if s.db.Name() == "sqlite" {
			text = "typeof(" + c + ") || " + text
		}
		parts = append(parts, "COALESCE("+text+", 'NULL')")
	}
	var rows []string
	s.must(s.db.Raw("SELECT " + strings.Join(parts, " || '|' || ") + " FROM " + table + " WHERE id <> 1 ORDER BY id").Scan(&rows).Error)
	return table + ":\n" + strings.Join(rows, "\n")
}

func (s *store) tables() string { return s.dump("users") + "\n" + s.dump(model.AccountsTable) }

func in(table, dump string) string { return table + dump[strings.Index(dump, ":"):] }

// Every row but root's is moved as it was, and again nothing changes; put
// back, they are as they were, with root's; and they can be moved again.
func TestTakeAndGiveBack(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(1200)
		before := s.dump("users")
		schema := s.usersSchema()
		if m, err := s.mover().Take(); err != nil || m != (entity.Moved{Accounts: 1207, Deleted: 2, Done: true}) {
			t.Fatalf("moved %+v, %v", m, err)
		}
		for range 2 {
			if s.dump("users") != "" || s.dump(model.AccountsTable) != in(model.AccountsTable, before) {
				t.Fatal("the accounts are not what they were")
			}
			if m, err := s.mover().Take(); err != nil || m != (entity.Moved{}) {
				t.Fatalf("again, moved %+v, %v", m, err)
			}
		}
		// Someone signs up, someone deletes their account.
		s.addAccount(5000, "new@example.com", nil)
		s.must(repository.Accounts{}.MarkDeleted(s.db, addon.Account{ID: 1000, Email: "1000@deleted", UpdatedAt: at, DeletedAt: &at}))
		since := s.dump(model.AccountsTable)

		// As the server does while there is no users table.
		made := at.Add(-24 * time.Hour)
		s.must(s.db.Exec("INSERT INTO root_accounts VALUES (1, ?)", made).Error)
		if m, err := s.mover().GiveBack(); err != nil || m != (entity.Moved{Accounts: 1208, Deleted: 3, Done: true}) {
			t.Fatalf("put back %+v, %v", m, err)
		}
		if s.dump(model.AccountsTable) != "" || s.dump("users") != in("users", since) {
			t.Error("put back, the accounts are not what they were")
		}
		if got := s.usersSchema(); got != schema {
			t.Errorf("the users table is made as\n%s\nwant\n%s", got, schema)
		}
		var root model.ServerAccount
		s.must(s.db.First(&root, 1).Error)
		if root.Email != repository.RootEmail || root.Name != repository.RootName || !root.CreatedAt.Equal(made) {
			t.Errorf("root is %+v", root)
		}
		s.must(authn.MakeTables(s.db, &model.Account{})) // as the next start does
		if m, err := s.mover().GiveBack(); err != nil || m != (entity.Moved{}) {
			t.Errorf("again, put back %+v, %v", m, err)
		}
		if m, err := s.mover().Take(); err != nil || m.Accounts != 1208 || s.dump(model.AccountsTable) != since {
			t.Errorf("moved again: %+v, %v", m, err)
		}
	})
}

// usersSchema is how the users table and its indexes are made.
func (s *store) usersSchema() string {
	s.t.Helper()
	query := "SELECT sql FROM sqlite_master WHERE tbl_name = 'users' ORDER BY name"
	if s.db.Name() == "postgres" {
		query = `SELECT concat(column_name, ' ', data_type, ' ', character_maximum_length, ' ', is_nullable, ' ', column_default) FROM information_schema.columns WHERE table_name = 'users'
			UNION ALL SELECT indexdef FROM pg_indexes WHERE tablename = 'users' ORDER BY 1`
	}
	var rows []string
	s.must(s.db.Raw(query).Scan(&rows).Error)
	return strings.Join(rows, "\n")
}

// A new server has nobody to move, and root alone is nobody.
func TestTakeNobody(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.must(s.db.Table("users").Create(map[string]any{"id": 1, "email": repository.RootEmail}).Error)
		if m, err := s.mover().Take(); err != nil || m != (entity.Moved{Done: true}) || s.tables() != "\naddon_authn_users:\n" {
			t.Errorf("moved %+v, %v: %q", m, err, s.tables())
		}
		if m, err := s.mover().GiveBack(); err != nil || m != (entity.Moved{Done: true}) || s.tables() != "users:\n\n" {
			t.Errorf("put back %+v, %v: %q", m, err, s.tables())
		}
	})
}

// After an older release ran on moved accounts, the people it signed up stop
// both ways, by id alone; a users table with nobody but root in it does not.
func TestAnOlderReleaseRan(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(0)
		_, err := s.mover().Take()
		s.must(err)
		moved := s.dump(model.AccountsTable)
		older := func(people int) {
			s.must(s.db.Migrator().CreateTable(&model.ServerAccount{}))
			s.must(s.db.Table("users").Create(map[string]any{"id": 1, "email": repository.RootEmail, "name": "kept"}).Error)
			for i := range people {
				s.must(s.db.Table("users").Create(map[string]any{"id": 700 + i, "email": fmt.Sprint(i, "secret@example.com")}).Error)
			}
		}
		older(30)
		before := s.tables()
		for _, do := range []func() (entity.Moved, error){s.mover().Take, s.mover().GiveBack} {
			m, err := do()
			if m != (entity.Moved{}) || !errors.Is(err, controller.ErrBothTables) || !strings.Contains(err.Error(), "30 there, the first ids: [700 701") ||
				strings.Contains(err.Error(), "720") || strings.Contains(err.Error(), "secret") {
				t.Errorf("%+v, %v", m, err)
			}
			var ran bool
			stop := s.failOnce("query", 3, &ran) // the ids, after both counts
			if _, err := do(); !errors.Is(err, errDown) {
				t.Errorf("the ids not read: %v", err)
			}
			stop()
			if s.tables() != before {
				t.Error("something was changed")
			}
		}
		s.must(s.db.Exec("DROP TABLE users").Error)
		older(0)
		if m, err := s.mover().Take(); err != nil || m != (entity.Moved{DroppedEmpty: true}) || s.dump("users") != "" || s.dump(model.AccountsTable) != moved {
			t.Errorf("with nobody in it: %+v, %v", m, err)
		}
		// The older release was started before the accounts were put back.
		older(0)
		if m, err := s.mover().GiveBack(); err != nil || !m.Done || s.dump("users") != in("users", moved) {
			t.Errorf("put back into a table there already: %+v, %v", m, err)
		}
		var name string
		s.must(s.db.Raw("SELECT name FROM users WHERE id = 1").Scan(&name).Error)
		if name != "kept" {
			t.Errorf("root's row was replaced: %q", name)
		}
	})
}

// A mover that may not move changes nothing, but still drops what an older
// release left beside accounts moved before.
func TestARefusedMove(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(3)
		before, m := s.tables(), s.mover()
		m.Refuse = errors.New("not today")
		if got, err := m.Take(); got != (entity.Moved{}) || !errors.Is(err, m.Refuse) || s.tables() != before {
			t.Fatalf("%+v, %v", got, err)
		}
		_, err := s.mover().Take()
		s.must(err)
		s.must(authn.MakeTables(s.db, &model.ServerAccount{}))
		for _, want := range []entity.Moved{{DroppedEmpty: true}, {}} {
			if got, err := m.Take(); got != want || err != nil {
				t.Errorf("%+v, %v, want %+v", got, err, want)
			}
		}
	})
}

// What the controller calls: the same moves, on the mover's own database, which
// it closes.
func TestTheMoversOwnDatabase(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(3)
		before, m, refuse := s.tables(), s.mover(), errors.New("not today")
		if got, err := m.TakeUnless(refuse); got != (entity.Moved{}) || !errors.Is(err, refuse) || s.tables() != before {
			t.Fatalf("%+v, %v", got, err)
		}
		if moved, err := m.HaveMoved(); moved || err != nil {
			t.Errorf("before: moved %v, %v", moved, err)
		}
		if got, err := m.TakeUnless(nil); !got.Done || err != nil {
			t.Errorf("%+v, %v", got, err)
		}
		if moved, err := m.HaveMoved(); !moved || err != nil {
			t.Errorf("after: moved %v, %v", moved, err)
		}
		m.Close()
		if conns, err := s.db.DB(); err != nil || conns.Ping() == nil {
			t.Error("the database was left open")
		}
	})
}

// A view an operator made under the old name, for reports of their own, is not
// the server's table.
func TestAViewNamedUsersIsNoTable(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(0)
		if moved, err := HaveMoved(s.db); moved || err != nil {
			t.Errorf("before: moved %v, %v", moved, err)
		}
		_, err := s.mover().Take()
		s.must(err)
		s.must(s.db.Exec("CREATE VIEW users AS SELECT * FROM addon_authn_users").Error)
		if m, err := s.mover().Take(); err != nil || m != (entity.Moved{}) {
			t.Errorf("the next start: %+v, %v", m, err)
		}
		if moved, err := HaveMoved(s.db); !moved || err != nil {
			t.Errorf("moved %v, %v", moved, err)
		}
		before := s.dump(model.AccountsTable)
		if _, err := s.mover().GiveBack(); !errors.Is(err, repository.ErrInUse) || !strings.HasSuffix(err.Error(), "users, by: view users") || s.dump(model.AccountsTable) != before {
			t.Errorf("put back: %v", err)
		}
		// An older release's, with root alone and then with somebody else.
		s.must(s.db.Exec("DROP VIEW users").Error)
		s.must(authn.MakeTables(s.db, &model.ServerAccount{}))
		s.must(s.db.Exec("INSERT INTO users (id, email) VALUES (500, ?)", repository.RootEmail).Error)
		if moved, err := HaveMoved(s.db); !moved || err != nil {
			t.Errorf("beside root's: moved %v, %v", moved, err)
		}
		s.must(s.db.Exec("INSERT INTO users (id, email) VALUES (501, 'a@example.com')").Error)
		if _, err := HaveMoved(s.db); !errors.Is(err, controller.ErrBothTables) {
			t.Errorf("beside somebody's: %v", err)
		}
	})
}

// readmeSQL is the nth SQL block of the README.
func (s *store) readmeSQL(nth int) string {
	s.t.Helper()
	readme, err := os.ReadFile("README.md")
	s.must(err)
	blocks := regexp.MustCompile("(?s)```sql\n(.*?)```").FindAllStringSubmatch(string(readme), -1)
	if len(blocks) != 2 {
		s.t.Fatalf("the README has %d SQL blocks, want 2", len(blocks))
	}
	return blocks[nth][1]
}

func TestTheReadmeSettlesWhatAnOlderReleaseLeft(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(3)
		_, err := s.mover().Take()
		s.must(err)
		moved := s.dump(model.AccountsTable)

		s.must(authn.MakeTables(s.db, &model.ServerAccount{}))
		for id, email := range map[int]string{1: repository.RootEmail, 500: "Ada@example.com", 501: "newcomer@example.com"} {
			s.must(s.db.Table("users").Create(map[string]any{"id": id, "created_at": at, "updated_at": at, "email": email}).Error)
		}
		if _, err := s.mover().Take(); !errors.Is(err, controller.ErrBothTables) {
			t.Fatalf("both tables have people: %v", err)
		}

		var who []struct {
			Email  string
			HadOne int64
		}
		s.must(s.db.Raw(strings.TrimSuffix(strings.TrimSpace(s.readmeSQL(0)), ";") + " ORDER BY u.id").Scan(&who).Error)
		if got := fmt.Sprint(who); got != "[{Ada@example.com 20} {newcomer@example.com 0}]" {
			t.Fatalf("who signed in to the older release: %s", got)
		}

		s.must(s.db.Transaction(func(tx *gorm.DB) error {
			for q := range strings.SplitSeq(s.readmeSQL(1), ";") {
				if q = strings.TrimSpace(q); q == "" || q == "BEGIN" || q == "COMMIT" {
					continue
				}
				if err := tx.Exec(q).Error; err != nil {
					return err
				}
			}
			return nil
		}))
		if got, err := s.mover().Take(); err != nil || got != (entity.Moved{}) {
			t.Fatalf("the next start: %+v, %v", got, err)
		}
		s.must(s.db.Table("users_of_older_release").Where("id = 500").Take(&map[string]any{}).Error)

		// Back and forth goes on as before, with the newcomer.
		_, err = s.mover().GiveBack()
		s.must(err)
		s.must(authn.MakeTables(s.db, &model.Account{}))
		_, err = s.mover().Take()
		s.must(err)
		s.must(s.db.Exec("DELETE FROM " + model.AccountsTable + " WHERE id = 501 AND email = 'newcomer@example.com'").Error)
		if got := s.dump(model.AccountsTable); got != moved {
			t.Errorf("the accounts moved before are not the same:\n%s\nwant\n%s", got, moved)
		}
	})
}

// spoil has the database change what is written to a table: each column of an
// account, or a row left out.
func (s *store) spoil(table, column string) {
	s.t.Helper()
	value := map[string]string{
		"id": "id + 1000000", "created_at": "'2001-01-01 00:00:00+00:00'", "updated_at": "NULL", "email": "email || ' '",
		"name": "NULL", "picture": "'x'", "deleted_at": "'2001-01-01 00:00:00+00:00'", "cleared_at": "'2001-01-01 00:00:00+00:00'",
	}[column]
	if s.db.Name() == "postgres" {
		do := "IF NEW.id = 21 THEN NEW." + column + " := " + strings.Replace(strings.Replace(value, "id +", "NEW.id +", 1), "email ||", "NEW.email ||", 1) + "; END IF; RETURN NEW;"
		if column == "row" {
			do = "IF NEW.id = 21 THEN RETURN NULL; END IF; RETURN NEW;"
		}
		s.must(s.db.Exec("CREATE FUNCTION spoil() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN " + do + " END $$").Error)
		s.must(s.db.Exec("CREATE TRIGGER spoil BEFORE INSERT ON " + table + " FOR EACH ROW EXECUTE FUNCTION spoil()").Error)
		return
	}
	if column == "row" {
		s.must(s.db.Exec("CREATE TRIGGER spoil BEFORE INSERT ON " + table + " WHEN NEW.id = 21 BEGIN SELECT RAISE(IGNORE); END").Error)
		return
	}
	s.must(s.db.Exec("CREATE TRIGGER spoil AFTER INSERT ON " + table + " WHEN NEW.id = 21 BEGIN UPDATE " + table + " SET " + column + " = " + value + " WHERE id = 21; END").Error)
}

// A row that is not what it was, in any column, or is not there, undoes the
// move, and the reason names its id and nothing of the person.
func TestAMoveThatChangesAnAccountIsUndone(t *testing.T) {
	for _, column := range append(strings.Split(model.AccountColumns, ", "), "row") {
		t.Run(column, func(t *testing.T) {
			onEach(t, func(t *testing.T, s *store) {
				s.fillUsers(3)
				s.spoil(model.AccountsTable, column)
				before := s.tables()
				m, err := s.mover().Take()
				if m != (entity.Moved{}) || !errors.Is(err, controller.ErrNotTheSame) || !strings.HasSuffix(err.Error(), "the first ids that differ: [21]") || strings.Contains(err.Error(), "@") {
					t.Errorf("%+v, %v", m, err)
				}
				if s.tables() != before {
					t.Error("it was not undone")
				}
			})
		})
	}
}

// A row more than there was undoes it too.
func TestAMoveThatAddsAnAccountIsUndone(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(0)
		if s.db.Name() == "postgres" {
			s.must(s.db.Exec("CREATE FUNCTION more() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.id = 21 THEN INSERT INTO addon_authn_users (id) VALUES (77); END IF; RETURN NEW; END $$").Error)
			s.must(s.db.Exec("CREATE TRIGGER more BEFORE INSERT ON addon_authn_users FOR EACH ROW EXECUTE FUNCTION more()").Error)
		} else {
			s.must(s.db.Exec("CREATE TRIGGER more AFTER INSERT ON addon_authn_users WHEN NEW.id = 21 BEGIN INSERT INTO addon_authn_users (id) VALUES (77); END").Error)
		}
		before := s.tables()
		if _, err := s.mover().Take(); !errors.Is(err, controller.ErrNotTheSame) || !strings.Contains(err.Error(), "7 accounts, 2 of them deleted, became 8 and 2") {
			t.Errorf("%v", err)
		}
		if s.tables() != before {
			t.Error("it was not undone")
		}
	})
}

// A column no release made is not dropped with the table.
func TestAColumnNobodyKnowsStopsTheMove(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(0)
		s.must(s.db.Exec("ALTER TABLE users ADD COLUMN badge text").Error)
		before := s.tables()
		if _, err := s.mover().Take(); !errors.Is(err, controller.ErrColumns) || !strings.HasSuffix(err.Error(), ": badge") {
			t.Errorf("%v", err)
		}
		if s.tables() != before {
			t.Error("something was changed")
		}
	})
}

// What an operator made on a table is neither dropped with it nor left broken,
// on either way, and is named.
func TestWhatUsesTheTableStopsTheMove(t *testing.T) {
	common := func(table string, trigger [2]string) map[string][2]string {
		return map[string][2]string{
			"view people":   {"CREATE VIEW people AS SELECT id FROM " + strings.ToUpper(table), "DROP VIEW people"},
			"table badges":  {"CREATE TABLE badges (id BIGINT PRIMARY KEY, user_id BIGINT REFERENCES " + table + "(id) ON DELETE CASCADE)", "DROP TABLE badges"},
			"trigger audit": trigger,
		}
	}
	made := func(s *store, table string) map[string][2]string {
		trigger := [2]string{"CREATE TRIGGER audit AFTER UPDATE ON " + table + " BEGIN SELECT 1; END", "DROP TRIGGER audit"}
		if s.db.Name() == "postgres" {
			s.must(s.db.Exec("CREATE OR REPLACE FUNCTION nothing() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$").Error)
			trigger = [2]string{"CREATE TRIGGER audit AFTER UPDATE ON " + table + " FOR EACH ROW EXECUTE FUNCTION nothing()", "DROP TRIGGER audit ON " + table}
		}
		if s.db.Name() == "postgres" {
			all := map[string][2]string{
				"policy own on " + table:                                 {"CREATE POLICY own ON " + table + " USING (true)", "DROP POLICY own ON " + table},
				"policy p on addon_authn_organizations":                  {"CREATE POLICY p ON addon_authn_organizations USING (id IN (SELECT id FROM " + table + "))", "DROP POLICY p ON addon_authn_organizations"},
				"function maker(" + table + ") depends on type " + table: {"CREATE FUNCTION maker(" + table + ") RETURNS int LANGUAGE sql AS 'SELECT 1'", "DROP FUNCTION maker(" + table + ")"},
				"rule log on " + table:                                   {"CREATE RULE log AS ON DELETE TO " + table + " DO ALSO NOTHING", "DROP RULE log ON " + table},
				"publication pub":                                        {"CREATE PUBLICATION pub FOR TABLE " + table, "DROP PUBLICATION pub"},
			}
			maps.Copy(all, common(table, trigger))
			return all
		}
		all := common(table, trigger)
		all["view theirs"] = [2]string{"CREATE VIEW theirs AS SELECT of_their_own(email) FROM " + table, "DROP VIEW theirs"}
		all["table search"] = [2]string{"CREATE VIRTUAL TABLE search USING fts5(email, content='" + table + "', content_rowid='id')", "DROP TABLE search"}
		all["trigger both, view both_too"] = [2]string{"CREATE TRIGGER both AFTER INSERT ON addon_authn_members BEGIN DELETE FROM " + table + "; END; CREATE VIEW both_too AS SELECT id FROM " + table, "DROP TRIGGER both; DROP VIEW both_too"}
		all["trigger far"] = [2]string{"CREATE TRIGGER far AFTER INSERT ON addon_authn_members BEGIN UPDATE OR IGNORE " + table + " SET name = 'x'; END", "DROP TRIGGER far"}
		return all
	}
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(0)
		// Not on the table, so in nobody's way.
		s.must(s.db.Exec("CREATE VIEW elsewhere AS SELECT 1 AS users, 2 AS addon_authn_users").Error)
		if s.db.Name() == "sqlite" {
			s.must(s.db.Exec("CREATE VIEW broken AS SELECT * FROM nowhere").Error)
		}
		for _, way := range []struct {
			table string
			move  func() (entity.Moved, error)
		}{{"users", s.mover().Take}, {model.AccountsTable, s.mover().GiveBack}} {
			before := s.tables()
			var all []string
			for name, q := range made(s, way.table) {
				s.must(s.db.Exec(q[0]).Error)
				all = append(all, name)
				_, err := way.move()
				if !errors.Is(err, repository.ErrInUse) || !strings.HasSuffix(err.Error(), ": "+way.table+", by: "+name) || s.tables() != before {
					t.Errorf("%s on %s: %v", name, way.table, err)
				}
				s.must(s.db.Exec(q[1]).Error)
			}
			if m, err := way.move(); err != nil || !m.Done || len(all) < 3 {
				t.Fatalf("without them: %+v, %v", m, err)
			}
		}
	})
}

// A table of another database user's can't be dropped, and the error says so.
func TestATableOfAnotherOwnerStopsTheMove(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		if s.db.Name() != "postgres" {
			t.Skip("SQLite has no owners")
		}
		s.fillUsers(0)
		role := fmt.Sprintf("mover_%d", time.Now().UnixNano())
		s.must(s.db.Exec("CREATE ROLE " + role).Error)
		t.Cleanup(func() { s.db.Exec("DROP OWNED BY " + role); s.db.Exec("DROP ROLE " + role) })
		s.must(s.db.Exec("GRANT ALL ON ALL TABLES IN SCHEMA public TO " + role).Error)
		before := s.tables()
		m := s.mover()
		m.Lock = func(tx *gorm.DB) error { return errors.Join(lock(tx), tx.Exec("SET LOCAL ROLE "+role).Error) }
		if _, err := m.Take(); !errors.Is(err, repository.ErrNotOwner) || !strings.Contains(err.Error(), "must be owner of table users") || s.tables() != before {
			t.Errorf("%v", err)
		}
	})
}

// An error at any statement, or at the commit, leaves everything as it was,
// and the next start does it all.
func TestAMoveThatFailsIsUndone(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(3)
		ways := map[string]func() (entity.Moved, error){"take": s.mover().Take, "give back": s.mover().GiveBack}
		for _, way := range []string{"take", "give back"} {
			before, failed := s.tables(), 0
			for _, op := range []string{"raw", "row", "query", "create", "update"} {
				for nth := 1; ; nth++ {
					ran := false
					stop := s.failOnce(op, nth, &ran)
					m, err := ways[way]()
					stop()
					if !ran {
						// Past the last of them: that one went through.
						if err != nil {
							t.Fatalf("%s: %v", way, err)
						}
						s.reset(way)
						break
					}
					failed++
					if m != (entity.Moved{}) || !errors.Is(err, errDown) {
						t.Errorf("%s, %s %d failing: %+v, %v", way, op, nth, m, err)
					}
					if s.tables() != before {
						t.Fatalf("%s, %s %d failing, left something", way, op, nth)
					}
				}
			}
			if failed < 7 {
				t.Errorf("%s: only %d statements failed", way, failed)
			}
			if _, err := ways[way](); err != nil {
				t.Errorf("%s, at last: %v", way, err)
			}
		}
	})
}

// reset undoes a way that went through.
func (s *store) reset(way string) {
	s.t.Helper()
	var err error
	if way == "take" {
		_, err = s.mover().GiveBack()
		s.must(authn.MakeTables(s.db, &model.Account{}))
	} else {
		s.must(authn.MakeTables(s.db, &model.Account{}))
		_, err = s.mover().Take()
	}
	s.must(err)
}

// failOnce makes the nth statement of a kind fail, and sets ran when it did.
func (s *store) failOnce(op string, nth int, ran *bool) (stop func()) {
	s.t.Helper()
	seen, on := 0, true
	f := func(tx *gorm.DB) {
		if !on || tx.DryRun {
			return
		}
		if seen++; seen == nth {
			*ran = true
			_ = tx.AddError(errDown)
		}
	}
	name, c := fmt.Sprint("test:once", ids.Add(1)), s.db.Callback()
	s.must(map[string]func() error{
		"raw":    func() error { return c.Raw().Before("gorm:raw").Register(name, f) },
		"row":    func() error { return c.Row().Before("gorm:row").Register(name, f) },
		"query":  func() error { return c.Query().Before("gorm:query").Register(name, f) },
		"create": func() error { return c.Create().Before("gorm:create").Register(name, f) },
		"update": func() error { return c.Update().Before("gorm:update").Register(name, f) },
	}[op]())
	return func() { on = false }
}

// Starts at once move the accounts once.
func TestTakeAtOnce(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(300)
		before := in(model.AccountsTable, s.dump("users"))
		var wg sync.WaitGroup
		done := make(chan bool, 4)
		for range 4 {
			other := s.again()
			wg.Go(func() {
				m, err := other.mover().Take()
				if err != nil {
					t.Error(err)
				}
				done <- m.Done
			})
		}
		wg.Wait()
		close(done)
		n := 0
		for d := range done {
			if d {
				n++
			}
		}
		if n != 1 || s.dump(model.AccountsTable) != before || s.dump("users") != "" {
			t.Errorf("%d of them moved the accounts", n)
		}
	})
}

// A session that keeps a table, such as a dump of the database, does not make
// a move wait for good, either way: it ends with what to do, nothing changed,
// and goes through once the session is over.
func TestAMoveGivesUpOnAHeldTable(t *testing.T) {
	before := repository.TableWait
	t.Cleanup(func() { repository.TableWait = before })
	repository.TableWait = 200 * time.Millisecond
	onEach(t, func(t *testing.T, s *store) {
		if s.db.Name() != "postgres" {
			t.Skip("SQLite has one write lock, and a wait of its own")
		}
		s.fillUsers(3)
		for _, way := range []struct {
			held string
			move func(mover) (entity.Moved, error)
		}{{"users", mover.Take}, {model.AccountsTable, mover.GiveBack}} {
			was, dump := s.tables(), s.again().db.Begin()
			var n int64
			s.must(dump.Table(way.held).Count(&n).Error)
			done := make(chan error, 1)
			go func() { _, err := way.move(s.mover()); done <- err }()
			select {
			case err := <-done:
				if !errors.Is(err, repository.ErrHeld) || s.tables() != was {
					t.Errorf("%s held: %v", way.held, err)
				}
				s.must(dump.Rollback().Error)
			case <-time.After(10 * time.Second):
				t.Errorf("%s held: the move still waits", way.held)
				s.must(dump.Rollback().Error)
				<-done
				continue
			}
			if m, err := way.move(s.mover()); err != nil || !m.Done {
				t.Errorf("%s free again: %+v, %v", way.held, m, err)
			}
		}
	})
}

// What an older release's instance, which knows no lock, has under way when
// the move begins is waited for and moved: a sign-up, and a deletion. That
// holds on a database set to show a transaction one moment, too.
func TestTakeWaitsForAnOlderInstance(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(0)
		if s.db.Name() == "postgres" {
			s.must(s.db.Exec("DO $$ BEGIN EXECUTE 'ALTER DATABASE ' || current_database() || ' SET default_transaction_isolation = ''repeatable read'''; END $$").Error)
		}
		older, mover := s.again(), s.again()
		held, moved := make(chan struct{}), make(chan error, 1)
		var got entity.Moved
		go func() {
			<-held
			var err error
			got, err = mover.mover().Take()
			moved <- err
		}()
		s.must(older.db.Transaction(func(tx *gorm.DB) error {
			if err := errors.Join(
				tx.Exec("INSERT INTO users (id, email, name) VALUES (800, 'late@example.com', 'Late')").Error,
				tx.Exec("UPDATE users SET email = '20@deleted', name = '', picture = '', deleted_at = ? WHERE id = 20", at).Error,
			); err != nil {
				return err
			}
			close(held)
			select {
			case err := <-moved:
				return fmt.Errorf("the move did not wait: %+v, %v", got, err)
			case <-time.After(400 * time.Millisecond):
				return nil
			}
		}))
		if err := <-moved; err != nil || got != (entity.Moved{Accounts: 8, Deleted: 3, Done: true}) {
			t.Errorf("moved %+v, %v", got, err)
		}
		if a, err := (repository.Accounts{}).Get(s.db, 800); err != nil || a.Name != "Late" {
			t.Errorf("the sign-up under way: %+v, %v", a, err)
		}
		if _, err := (repository.Accounts{}).Deleted(s.db, 20); err != nil {
			t.Errorf("the deletion under way: %v", err)
		}
		// And one that comes after finds no table, and makes no account.
		if err := older.db.Exec("INSERT INTO users (id) VALUES (801)").Error; err == nil {
			t.Error("a sign-up after the move went through")
		}
	})
}

// A start with nothing to move waits for nobody who reads the accounts, such
// as a backup: every sign-in would wait behind it.
func TestALaterStartWaitsForNoReader(t *testing.T) {
	onEach(t, func(t *testing.T, s *store) {
		if s.db.Name() == "sqlite" {
			t.Skip("SQLite has no table locks")
		}
		s.fillUsers(0)
		_, err := s.mover().Take()
		s.must(err)
		reader, later := s.again(), s.again()
		s.must(reader.db.Transaction(func(tx *gorm.DB) error {
			var n int64
			if err := tx.Model(&model.Account{}).Count(&n).Error; err != nil {
				return err
			}
			started := make(chan error, 1)
			go func() { _, err := later.mover().Take(); started <- err }()
			select {
			case err := <-started:
				return err
			case <-time.After(5 * time.Second):
				return errors.New("the start waits for the reader")
			}
		}))
	})
}

// A deadlock with an older instance is tried again, any other error is not.
func TestTakeStartsOver(t *testing.T) {
	for _, c := range []struct {
		err          error
		times, tries int
	}{{pgError("40P01"), 2, 3}, {pgError("40P01"), 99, controller.Attempts}, {pgError("23505"), 99, 1}} {
		s := newSQLite(t)
		s.fillUsers(0)
		tries := 0
		m, err := mover{DB: s.db, Lock: func(tx *gorm.DB) error {
			if tries++; tries <= c.times {
				return c.err
			}
			return lock(tx)
		}}.Take()
		if tries != c.tries || (err == nil) != (c.times < c.tries) || m.Done != (err == nil) {
			t.Errorf("%v, %d times: tried %d times, %+v, %v", c.err, c.times, tries, m, err)
		}
	}
}

// killedEnv names the database a test's child process moves the accounts of,
// until it is killed.
const killedEnv = "AUTHN_TEST_KILLED"

// A process killed after the copy, or after the drop and before the commit,
// leaves everything as it was, and the next start moves the accounts.
func TestAKilledMoveLeavesEverything(t *testing.T) {
	if target := os.Getenv(killedEnv); target != "" {
		stopBefore, dsn, _ := strings.Cut(target, "|")
		var d gorm.Dialector = sqlite.Open(dsn)
		if !strings.HasPrefix(dsn, "file:") {
			d = postgres.Open(dsn)
		}
		db, err := columnstest.Open(d, &gorm.Config{Logger: logger.Discard})
		if err != nil {
			t.Fatal(err)
		}
		wait := func(tx *gorm.DB) {
			sql := tx.Statement.SQL.String()
			if stopBefore == "drop" && strings.HasPrefix(sql, "DROP TABLE users") || stopBefore == "compare" && strings.HasPrefix(sql, "INSERT INTO "+model.AccountsTable) {
				fmt.Println("HERE")
				time.Sleep(time.Minute)
			}
		}
		if err := db.Callback().Raw().After("gorm:raw").Register("test:wait", wait); err != nil {
			t.Fatal(err)
		}
		_, err = mover{DB: db, Lock: lock}.Take()
		t.Fatalf("not killed: %v", err)
	}
	onEach(t, func(t *testing.T, s *store) {
		s.fillUsers(300)
		before := s.tables()
		for _, at := range []string{"compare", "drop"} {
			cmd := exec.Command(os.Args[0], "-test.run=^TestAKilledMoveLeavesEverything$")
			cmd.Env = append(os.Environ(), killedEnv+"="+at+"|"+s.dsn, "AGENTRQ_TEST_POSTGRES_DSN=")
			out, err := cmd.StdoutPipe()
			s.must(err)
			s.must(cmd.Start())
			seen := make([]byte, 4096)
			n, _ := out.Read(seen)
			if !strings.Contains(string(seen[:n]), "HERE") {
				t.Fatalf("the child says %s", seen[:n])
			}
			s.must(cmd.Process.Kill())
			_ = cmd.Wait()
			if s.tables() != before {
				t.Errorf("killed at the %s, it left something", at)
			}
		}
		if m, err := s.mover().Take(); err != nil || m.Accounts != 307 {
			t.Errorf("the next start: %+v, %v", m, err)
		}
	})
}
