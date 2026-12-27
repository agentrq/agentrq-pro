// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// namedIDs is how many account ids an error names.
	namedIDs = 20
	// RootEmail and RootName are root's account as the server has it, which
	// finds its row by the address.
	RootEmail = "root@agentrq.local"
	RootName  = "Root Administrator"
)

type (
	// Mover moves the server's accounts between its own table and the
	// add-on's: every row but root's, its id and all else as it was, in one
	// transaction that ends with the table they left dropped. An error leaves
	// both tables as they were.
	Mover struct {
		// DB is the server's database, and Lock its Host.LockAccounts.
		DB   *gorm.DB
		Lock func(tx *gorm.DB) error
		// Refuse, when not nil, is why Take may not move the accounts now; it
		// still sees to a table an older release left beside those moved.
		Refuse error
	}
)

// Take moves the accounts into the add-on's table. ErrBothTables when people
// are in both, as after an older release ran on accounts moved before.
func (m Mover) Take() (model.Moved, error) {
	return m.move(func(tx *gorm.DB) (model.Moved, error) {
		// Every start asks. With nothing to move it locks no table: behind a
		// long read, such as a backup, every sign-in would then wait too.
		there, err := hasTable(tx, addon.AccountsTable)
		if err != nil || !there {
			return model.Moved{}, err
		}
		here, err := count(tx, there)
		if err != nil {
			return model.Moved{}, err
		}
		if here > 0 {
			// Nobody but root, whose account is the same on every server:
			// dropping the table loses nothing.
			return model.Moved{DroppedEmpty: true}, drop(tx, addon.AccountsTable)
		}
		if m.Refuse != nil {
			return model.Moved{}, m.Refuse
		}
		if err := checkColumns(tx); err != nil {
			return model.Moved{}, err
		}
		return moveRows(tx, addon.AccountsTable, model.AccountsTable)
	})
}

// TakeUnless is Take, but that refuse, when not nil, is why the accounts may
// not move now (Refuse).
func (m Mover) TakeUnless(refuse error) (model.Moved, error) {
	m.Refuse = refuse
	return m.Take()
}

// HaveMoved is HaveMoved of its database.
func (m Mover) HaveMoved() (bool, error) { return HaveMoved(m.DB) }

// Close closes the database: a SQLite one is one file again then, for another
// release to read.
func (m Mover) Close() {
	if conns, err := m.DB.DB(); err == nil {
		_ = conns.Close()
	}
}

// GiveBack moves the accounts back into the server's table, made as an older
// release makes it, with root's account in it, and drops the add-on's, which
// the next start makes again: empty, so that it moves the accounts again.
// ErrBothTables as for Take.
func (m Mover) GiveBack() (model.Moved, error) {
	return m.move(func(tx *gorm.DB) (model.Moved, error) {
		there, err := hasTable(tx, addon.AccountsTable)
		if err != nil {
			return model.Moved{}, err
		}
		here, err := count(tx, there)
		if err != nil || there && here == 0 {
			return model.Moved{}, err
		}
		if !there {
			// One an operator made for reports of their own has the name.
			view, err := has(tx, "view", addon.AccountsTable)
			if err != nil {
				return model.Moved{}, err
			}
			if view {
				return model.Moved{}, inUse(addon.AccountsTable, "view "+addon.AccountsTable)
			}
			if err := tx.Migrator().CreateTable(&model.ServerAccount{}); err != nil {
				return model.Moved{}, err
			}
		}
		// Without it, an older release would give root another id, and none of
		// what it has.
		var roots int64
		if err := tx.Table(addon.AccountsTable).Where("id = ?", addon.RootAccountID).Count(&roots).Error; err != nil {
			return model.Moved{}, err
		}
		if roots == 0 {
			made, err := rootMade(tx)
			if err != nil {
				return model.Moved{}, err
			}
			row := model.ServerAccount{ID: addon.RootAccountID, CreatedAt: made, UpdatedAt: made, Email: RootEmail, Name: RootName}
			if err := tx.Create(&row).Error; err != nil {
				return model.Moved{}, err
			}
		}
		return moveRows(tx, model.AccountsTable, addon.AccountsTable)
	})
}

// rootMade is when root's account was made, which the server keeps while there
// is no users table; zero when it kept nothing. At the next upgrade it would
// take the restored row's date for it.
func rootMade(tx *gorm.DB) (time.Time, error) {
	there, err := hasTable(tx, "root_accounts")
	if err != nil || !there {
		return time.Time{}, err
	}
	var root struct{ CreatedAt time.Time }
	err = tx.Table("root_accounts").Where("id = ?", addon.RootAccountID).Limit(1).Find(&root).Error
	return root.CreatedAt, err
}

// move holds the accounts on this release's instances and has do move them.
// It starts over from a deadlock with an instance of an older release.
func (m Mover) move(do func(tx *gorm.DB) (model.Moved, error)) (model.Moved, error) {
	for attempt := 1; ; attempt++ {
		var out model.Moved
		err := m.DB.Transaction(func(tx *gorm.DB) error {
			err := m.Lock(tx)
			if err == nil {
				out, err = do(tx)
			}
			return err
		}, eachStatement(m.DB)...)
		if err == nil {
			return out, nil
		}
		if !writtenMeanwhile(err) || attempt == attempts {
			return model.Moved{}, err
		}
	}
}

// tableWait is how long a move waits for the accounts' tables on Postgres.
var tableWait = time.Minute

// count holds both tables until tx ends, then counts the accounts in the
// add-on's: ErrBothTables when the server's, which may not be there, has
// people too, and ErrHeld when another session keeps one of them.
func count(tx *gorm.DB, there bool) (here int64, err error) {
	if tx.Name() == "postgres" {
		// An instance of a release before the server's lock does not take it:
		// what it writes between the copy and the drop would be lost.
		tables := model.AccountsTable
		if there {
			tables += ", " + addon.AccountsTable
		}
		if err := tx.Exec("SELECT set_config('lock_timeout', ?, true)", strconv.FormatInt(tableWait.Milliseconds(), 10)).Error; err != nil {
			return 0, err
		}
		if err := tx.Exec("LOCK TABLE " + tables + " IN ACCESS EXCLUSIVE MODE").Error; err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "55P03" { // lock not available
				return 0, fmt.Errorf("%w: %w", ErrHeld, err)
			}
			return 0, err
		}
	}
	if err := tx.Table(model.AccountsTable).Count(&here).Error; err != nil || !there {
		return here, err
	}
	var people int64
	if err := tx.Table(addon.AccountsTable).Where("id <> ?", addon.RootAccountID).Count(&people).Error; err != nil {
		return 0, err
	}
	if here > 0 && people > 0 {
		return 0, bothTables(tx, people)
	}
	return here, nil
}

// moveRows copies every account but root's between the two tables, inside the
// database, which converts no value; compares them; and drops from.
func moveRows(tx *gorm.DB, from, to string) (model.Moved, error) {
	if err := tx.Exec("INSERT INTO "+to+" ("+model.AccountColumns+") SELECT "+model.AccountColumns+" FROM "+from+" WHERE id <> ? ORDER BY id", addon.RootAccountID).Error; err != nil {
		return model.Moved{}, err
	}
	out, err := compare(tx, from, to)
	if err != nil {
		return model.Moved{}, err
	}
	return out, drop(tx, from)
}

// What of an operator's uses a table: its triggers, the foreign keys to it, and
// on Postgres the views, rules, policies and publications. SQLite has a trigger
// or a virtual table, such as a search index, as text only, so there it is each
// with the table's name in it: one too many costs its owner a minute, one too
// few is lost or left broken.
const (
	usesPostgres = `SELECT 'trigger ' || quote_ident(tgname) AS name FROM pg_trigger WHERE tgrelid = to_regclass(@table) AND NOT tgisinternal
UNION SELECT 'publication ' || quote_ident(p.pubname) FROM pg_publication p JOIN pg_publication_rel r ON r.prpubid = p.oid WHERE r.prrelid = to_regclass(@table)
UNION SELECT 'table ' || conrelid::regclass FROM pg_constraint WHERE contype = 'f' AND confrelid = to_regclass(@table)
UNION SELECT 'policy ' || quote_ident(p.polname) || ' on ' || p.polrelid::regclass FROM pg_depend d JOIN pg_policy p ON p.oid = d.objid
	WHERE d.classid = 'pg_policy'::regclass AND d.refclassid = 'pg_class'::regclass AND d.refobjid = to_regclass(@table)
UNION SELECT CASE WHEN c.relkind IN ('v', 'm') THEN 'view ' ELSE 'rule ' || quote_ident(r.rulename) || ' on ' END || r.ev_class::regclass
	FROM pg_depend d JOIN pg_rewrite r ON r.oid = d.objid JOIN pg_class c ON c.oid = r.ev_class
	WHERE d.classid = 'pg_rewrite'::regclass AND d.refclassid = 'pg_class'::regclass AND d.refobjid = to_regclass(@table)
ORDER BY name`
	usesSQLite = `SELECT 'trigger ' || name AS name, sql FROM sqlite_master WHERE type = 'trigger'
UNION SELECT 'table ' || name, sql FROM sqlite_master WHERE type = 'table' AND sql LIKE 'CREATE VIRTUAL%'
UNION SELECT 'table ' || m.name, @table FROM sqlite_master m JOIN pragma_foreign_key_list(m.name) f
	WHERE m.type = 'table' AND lower(f."table") = @table
ORDER BY name`
)

// drop drops a table that nothing of the operator's uses, and is ErrInUse with
// the names of what does, for the caller to undo. The database would drop it
// all the same: with it a trigger, on SQLite by ON DELETE CASCADE another
// table's rows, and there a view would be left broken.
func drop(tx *gorm.DB, table string) error {
	query := usesSQLite
	if tx.Name() == "postgres" {
		query = usesPostgres
	}
	var uses, views []used
	if err := tx.Raw(query, sql.Named("table", table)).Scan(&uses).Error; err != nil {
		return err
	}
	// Postgres names the views with the rest, and keeps none that is broken.
	if tx.Name() != "postgres" {
		if err := tx.Raw("SELECT name, sql FROM sqlite_master WHERE type = 'view' ORDER BY name").Scan(&views).Error; err != nil {
			return err
		}
	}
	word := regexp.MustCompile(`(?i)\b` + table + `\b`)
	var names []string
	for _, u := range uses {
		if tx.Name() == "postgres" || word.MatchString(u.SQL) {
			names = append(names, u.Name)
		}
	}
	// A view that can't be read now, as with a function only its owner's own
	// tool has, is told by its text; the others by reading them again after.
	views = slices.DeleteFunc(views, func(v used) bool {
		if v.readable(tx) {
			return false
		}
		if word.MatchString(v.SQL) {
			names = append(names, "view "+v.Name)
		}
		return true
	})
	// On SQLite in any case, to name the views too; the caller undoes it.
	if len(names) == 0 || tx.Name() != "postgres" {
		// Never CASCADE: anything else on it stops the move.
		if err := tx.Exec("DROP TABLE " + table).Error; err != nil && len(names) == 0 {
			return whyKept(err, table)
		}
		for _, v := range views {
			if !v.readable(tx) {
				names = append(names, "view "+v.Name)
			}
		}
	}
	if len(names) > 0 {
		return inUse(table, strings.Join(names, ", "))
	}
	return nil
}

// used is something of the operator's that may use a table.
type used struct{ Name, SQL string }

// readable is whether a view of SQLite's works.
func (v used) readable(tx *gorm.DB) bool {
	return tx.Exec(`SELECT 1 FROM "`+strings.ReplaceAll(v.Name, `"`, `""`)+`" LIMIT 0`).Error == nil
}

func inUse(table, by string) error { return fmt.Errorf("%w: %s, by: %s", ErrInUse, table, by) }

// whyKept is err, Postgres' refusal to drop the table, with what to do.
func whyKept(err error, table string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "42501" { // insufficient privilege
		return fmt.Errorf("%w: %s: %w", ErrNotOwner, table, err)
	}
	if pg != nil && pg.Code == "2BP01" { // dependent objects still exist
		return inUse(table, pg.Detail)
	}
	return err
}

// compare is ErrNotTheSame unless to has every account from has but root's,
// each column the same, and no other.
func compare(tx *gorm.DB, from, to string) (model.Moved, error) {
	var was, is struct{ Accounts, Deleted int64 }
	for table, n := range map[string]any{from: &was, to: &is} {
		if err := tx.Table(table).Where("id <> ?", addon.RootAccountID).
			Select("COUNT(*) AS accounts, COUNT(deleted_at) AS deleted").Scan(n).Error; err != nil {
			return model.Moved{}, err
		}
	}
	differs := []string{"b.id IS NULL"}
	for _, c := range strings.Split(model.AccountColumns, ", ") {
		differs = append(differs, "a."+c+" IS DISTINCT FROM b."+c)
	}
	var ids []int64
	if err := tx.Table(from+" AS a").Joins("LEFT JOIN "+to+" AS b ON b.id = a.id").
		Where("a.id <> ?", addon.RootAccountID).Where("("+strings.Join(differs, " OR ")+")").
		Order("a.id").Limit(namedIDs).Pluck("a.id", &ids).Error; err != nil {
		return model.Moved{}, err
	}
	if len(ids) > 0 || was != is {
		return model.Moved{}, fmt.Errorf("%w: %d accounts, %d of them deleted, became %d and %d; the first ids that differ: %v",
			ErrNotTheSame, was.Accounts, was.Deleted, is.Accounts, is.Deleted, ids)
	}
	return model.Moved{Accounts: is.Accounts, Deleted: is.Deleted, Done: true}, nil
}

// bothTables is ErrBothTables with the ids in the server's table, people of
// them.
func bothTables(tx *gorm.DB, people int64) error {
	var ids []int64
	if err := tx.Table(addon.AccountsTable).Where("id <> ?", addon.RootAccountID).Order("id").Limit(namedIDs).Pluck("id", &ids).Error; err != nil {
		return err
	}
	return fmt.Errorf("%w; %d there, the first ids: %v", ErrBothTables, people, ids)
}

// checkColumns is ErrColumns when the server's table has a column no release
// made, which would be lost with it.
func checkColumns(tx *gorm.DB) error {
	// Asked of the database's own catalog: no statement here answers *.
	query := map[string]string{
		"sqlite":   "SELECT name FROM pragma_table_xinfo(?)",
		"postgres": "SELECT column_name FROM information_schema.columns WHERE table_schema = CURRENT_SCHEMA() AND table_name = ? ORDER BY ordinal_position",
	}[tx.Name()]
	var columns []string
	err := tx.Raw(query, addon.AccountsTable).Scan(&columns).Error
	known := strings.Split(model.AccountColumns, ", ")
	columns = slices.DeleteFunc(columns, func(c string) bool { return slices.Contains(known, c) })
	if len(columns) > 0 {
		return fmt.Errorf("%w: %s", ErrColumns, strings.Join(columns, ", "))
	}
	return err
}

// hasTable is whether the database has the table; a view of its name is none.
func hasTable(tx *gorm.DB, name string) (bool, error) { return has(tx, "table", name) }

// has is whether the database has a "table" or a "view" of that name. gorm's
// own HasTable answers no when it could not ask.
func has(tx *gorm.DB, kind, name string) (bool, error) {
	query := "SELECT COUNT(*) FROM sqlite_master WHERE type = ? AND name = ?"
	if tx.Name() == "postgres" {
		query = "SELECT COUNT(*) FROM information_schema.tables WHERE table_type = ? AND table_schema = CURRENT_SCHEMA() AND table_name = ?"
		kind = map[string]string{"table": "BASE TABLE", "view": "VIEW"}[kind]
	}
	var n int64
	err := tx.Raw(query, kind, name).Scan(&n).Error
	return n > 0, err
}

// eachStatement has a Postgres transaction see, at each statement, what was
// committed before it: one that saw a single moment, as a database may be set
// to, would copy the accounts of before it waited for the lock.
func eachStatement(db *gorm.DB) []*sql.TxOptions {
	if db.Name() == "postgres" {
		return []*sql.TxOptions{{Isolation: sql.LevelReadCommitted}}
	}
	return nil
}
