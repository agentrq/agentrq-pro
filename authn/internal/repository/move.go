// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// RootEmail and RootName are root's account as the server has it, which
	// finds its row by the address.
	RootEmail = "root@agentrq.local"
	RootName  = "Root Administrator"
)

// TableWait is how long a move waits for the accounts' tables on Postgres.
var TableWait = time.Minute

type (
	// Tables are the two tables of accounts, the server's own
	// (addon.AccountsTable) and the add-on's, as a move between them reads and
	// writes them.
	Tables interface {
		// Transaction runs steps in one transaction, each statement of which
		// sees what was committed before it: all that they do through the
		// Tables they get is done, or, after an error, none of it.
		Transaction(ctx context.Context, steps func(Tables) error) error
		// Lock holds the accounts on the server's instances until the
		// transaction ends.
		Lock(ctx context.Context) error
		// HoldTables keeps everyone else from the add-on's table, and with
		// server from the server's too, until the transaction ends: ErrHeld
		// when another session keeps one of them.
		HoldTables(ctx context.Context, server bool) error
		// Close closes the database: a SQLite one is one file again then, for
		// another release to read.
		Close()

		// HasTable is whether the database has the table; a view of its name is
		// none. HasView is whether it has a view of that name.
		HasTable(ctx context.Context, name string) (bool, error)
		HasView(ctx context.Context, name string) (bool, error)
		// HasAccounts is whether the add-on's table has any.
		HasAccounts(ctx context.Context) (bool, error)
		// CountAccounts are those in the add-on's table, and CountPeople those
		// in the server's, root's aside; ListPeople are the first most of
		// their ids.
		CountAccounts(ctx context.Context) (int64, error)
		CountPeople(ctx context.Context) (int64, error)
		ListPeople(ctx context.Context, most int) ([]int64, error)
		// CountOtherPeople is CountPeople without whoever has the address.
		CountOtherPeople(ctx context.Context, email string) (int64, error)
		// ListColumns are the server's table's.
		ListColumns(ctx context.Context) ([]string, error)
		// CopyAccounts copies every account but root's from one of the tables
		// to the other, inside the database, which converts no value.
		CopyAccounts(ctx context.Context, from, to string) error
		CountCopied(ctx context.Context, table string) (model.Copied, error)
		// ListDiffering are the first most ids of the accounts from has, root's
		// aside, that to has not, or not with every column the same.
		ListDiffering(ctx context.Context, from, to string, most int) ([]int64, error)
		// CountRoot is whether root's row is in the server's table.
		CountRoot(ctx context.Context) (int64, error)
		// GetRootMade is when the server kept that root's account was made,
		// zero when it kept nothing.
		GetRootMade(ctx context.Context) (time.Time, error)
		// CreateServerTable makes the server's table, as an older release
		// makes it.
		CreateServerTable(ctx context.Context) error
		CreateServerAccount(ctx context.Context, a model.ServerAccount) error
		// ListUses names what of an operator's uses the table.
		ListUses(ctx context.Context, table string) ([]string, error)
		// ListViews are the views that ListUses does not name, as the database
		// does not say which tables they use. breaks is whether it drops a
		// table a view reads, leaving the view broken, as SQLite does and
		// Postgres, which names none here, does not.
		ListViews(ctx context.Context, table string) (views []model.View, breaks bool, err error)
		// ViewReadable is whether the view works.
		ViewReadable(ctx context.Context, name string) bool
		// DropTable never takes anything else with it: ErrNotOwner and ErrInUse
		// when the database keeps the table.
		DropTable(ctx context.Context, table string) error
	}

	tables struct {
		db   *gorm.DB
		lock func(tx *gorm.DB) error
	}
)

// NewTables are those of db, lock being the server's Host.LockAccounts.
func NewTables(db *gorm.DB, lock func(tx *gorm.DB) error) Tables { return &tables{db, lock} }

func (t *tables) conn(ctx context.Context) *gorm.DB { return t.db.WithContext(ctx) }

func (t *tables) Transaction(ctx context.Context, steps func(Tables) error) error {
	return t.conn(ctx).Transaction(func(tx *gorm.DB) error {
		return steps(&tables{tx, t.lock})
	}, eachStatement(t.db)...)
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

func (t *tables) Lock(ctx context.Context) error { return t.lock(t.conn(ctx)) }

func (t *tables) HoldTables(ctx context.Context, server bool) error {
	tx := t.conn(ctx)
	if tx.Name() != "postgres" {
		return nil
	}
	// An instance of a release before the server's lock does not take it: what
	// it writes between the copy and the drop would be lost.
	names := model.AccountsTable
	if server {
		names += ", " + addon.AccountsTable
	}
	if err := tx.Exec("SELECT set_config('lock_timeout', ?, true)", strconv.FormatInt(TableWait.Milliseconds(), 10)).Error; err != nil {
		return err
	}
	if err := tx.Exec("LOCK TABLE " + names + " IN ACCESS EXCLUSIVE MODE").Error; err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "55P03" { // lock not available
			return fmt.Errorf("%w: %w", ErrHeld, err)
		}
		return err
	}
	return nil
}

func (t *tables) Close() {
	if conns, err := t.db.DB(); err == nil {
		_ = conns.Close()
	}
}

func (t *tables) HasTable(ctx context.Context, name string) (bool, error) {
	return has(t.conn(ctx), "table", name)
}

func (t *tables) HasView(ctx context.Context, name string) (bool, error) {
	return has(t.conn(ctx), "view", name)
}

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

func (t *tables) HasAccounts(ctx context.Context) (bool, error) { return HasAccounts(t.conn(ctx)) }

func (t *tables) CountAccounts(ctx context.Context) (n int64, err error) {
	err = t.conn(ctx).Table(model.AccountsTable).Count(&n).Error
	return n, err
}

// people are the rows of the server's table but root's.
func (t *tables) people(ctx context.Context) *gorm.DB {
	return t.conn(ctx).Table(addon.AccountsTable).Where("id <> ?", addon.RootAccountID)
}

func (t *tables) CountPeople(ctx context.Context) (n int64, err error) {
	err = t.people(ctx).Count(&n).Error
	return n, err
}

func (t *tables) ListPeople(ctx context.Context, most int) (ids []int64, err error) {
	err = t.people(ctx).Order("id").Limit(most).Pluck("id", &ids).Error
	return ids, err
}

func (t *tables) CountOtherPeople(ctx context.Context, email string) (n int64, err error) {
	err = t.conn(ctx).Table(addon.AccountsTable).Where("id <> ? AND email <> ?", addon.RootAccountID, email).Count(&n).Error
	return n, err
}

func (t *tables) ListColumns(ctx context.Context) (columns []string, err error) {
	tx := t.conn(ctx)
	// Asked of the database's own catalog: no statement here answers *.
	query := map[string]string{
		"sqlite":   "SELECT name FROM pragma_table_xinfo(?)",
		"postgres": "SELECT column_name FROM information_schema.columns WHERE table_schema = CURRENT_SCHEMA() AND table_name = ? ORDER BY ordinal_position",
	}[tx.Name()]
	err = tx.Raw(query, addon.AccountsTable).Scan(&columns).Error
	return columns, err
}

func (t *tables) CopyAccounts(ctx context.Context, from, to string) error {
	return t.conn(ctx).Exec("INSERT INTO "+to+" ("+model.AccountColumns+") SELECT "+model.AccountColumns+" FROM "+from+" WHERE id <> ? ORDER BY id", addon.RootAccountID).Error
}

func (t *tables) CountCopied(ctx context.Context, table string) (c model.Copied, err error) {
	err = t.conn(ctx).Table(table).Where("id <> ?", addon.RootAccountID).
		Select("COUNT(*) AS accounts, COUNT(deleted_at) AS deleted").Scan(&c).Error
	return c, err
}

func (t *tables) ListDiffering(ctx context.Context, from, to string, most int) (ids []int64, err error) {
	differs := []string{"b.id IS NULL"}
	for _, c := range strings.Split(model.AccountColumns, ", ") {
		differs = append(differs, "a."+c+" IS DISTINCT FROM b."+c)
	}
	err = t.conn(ctx).Table(from+" AS a").Joins("LEFT JOIN "+to+" AS b ON b.id = a.id").
		Where("a.id <> ?", addon.RootAccountID).Where("("+strings.Join(differs, " OR ")+")").
		Order("a.id").Limit(most).Pluck("a.id", &ids).Error
	return ids, err
}

func (t *tables) CountRoot(ctx context.Context) (n int64, err error) {
	err = t.conn(ctx).Table(addon.AccountsTable).Where("id = ?", addon.RootAccountID).Count(&n).Error
	return n, err
}

func (t *tables) GetRootMade(ctx context.Context) (time.Time, error) {
	var root struct{ CreatedAt time.Time }
	err := t.conn(ctx).Table("root_accounts").Where("id = ?", addon.RootAccountID).Limit(1).Find(&root).Error
	return root.CreatedAt, err
}

func (t *tables) CreateServerTable(ctx context.Context) error {
	return t.conn(ctx).Migrator().CreateTable(&model.ServerAccount{})
}

func (t *tables) CreateServerAccount(ctx context.Context, a model.ServerAccount) error {
	return t.conn(ctx).Create(&a).Error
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

// used is something of the operator's that may use a table.
type used struct{ Name, SQL string }

// namesIn is whether the text of a trigger or a view of SQLite's has the
// table's name in it.
func namesIn(table string) func(sql string) bool {
	return regexp.MustCompile(`(?i)\b` + table + `\b`).MatchString
}

func (t *tables) ListUses(ctx context.Context, table string) ([]string, error) {
	tx := t.conn(ctx)
	query := usesSQLite
	if tx.Name() == "postgres" {
		query = usesPostgres
	}
	var uses []used
	if err := tx.Raw(query, sql.Named("table", table)).Scan(&uses).Error; err != nil {
		return nil, err
	}
	named := namesIn(table)
	var names []string
	for _, u := range uses {
		if tx.Name() == "postgres" || named(u.SQL) {
			names = append(names, u.Name)
		}
	}
	return names, nil
}

func (t *tables) ListViews(ctx context.Context, table string) ([]model.View, bool, error) {
	tx := t.conn(ctx)
	// Postgres names the views with the rest, and keeps none that is broken.
	if tx.Name() == "postgres" {
		return nil, false, nil
	}
	var found []used
	if err := tx.Raw("SELECT name, sql FROM sqlite_master WHERE type = 'view' ORDER BY name").Scan(&found).Error; err != nil {
		return nil, false, err
	}
	named := namesIn(table)
	views := make([]model.View, len(found))
	for i, v := range found {
		views[i] = model.View{Name: v.Name, Uses: named(v.SQL)}
	}
	return views, true, nil
}

func (t *tables) ViewReadable(ctx context.Context, name string) bool {
	return t.conn(ctx).Exec(`SELECT 1 FROM "`+strings.ReplaceAll(name, `"`, `""`)+`" LIMIT 0`).Error == nil
}

func (t *tables) DropTable(ctx context.Context, table string) error {
	// Never CASCADE: anything else on it stops the move.
	if err := t.conn(ctx).Exec("DROP TABLE " + table).Error; err != nil {
		return whyKept(err, table)
	}
	return nil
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
