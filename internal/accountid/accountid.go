// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package accountid follows an account whose id the server reset: it moves
// the id in an add-on's own tables. Every add-on here uses it twice: in its
// AccountIDReset hook, in the server's transaction, and in its Build, for
// the resets a server without the add-on made.
package accountid

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"

	"github.com/agentrq/agentrq-pro/internal/retrytx"
	"github.com/agentrq/agentrq/backend/addon"
)

// Step moves part of what an add-on keeps under the account id oldID to
// newID, in tx.
type Step func(tx *gorm.DB, oldID, newID int64) error

// Move runs each step in turn, until one fails. An id of 0 is nobody's, and
// a column holds it for no account: a reset of it moves nothing.
func Move(tx *gorm.DB, oldID, newID int64, steps ...Step) error {
	if oldID == 0 || oldID == newID {
		return nil
	}
	for _, step := range steps {
		if err := step(tx, oldID, newID); err != nil {
			return err
		}
	}
	return nil
}

// CatchUp moves an add-on's rows by every account id reset the server
// logged, oldest first, in one transaction, for those its hook did not run
// for. It reads the whole log each time: a server resets root's id once,
// and moving a row moved already changes nothing.
//
// Call it in Build, not Start: the server's events reach the add-ons before
// their Start, and one that met root's former id would find no member of the
// team, and delete root's trigger as one whose owner left.
func CatchUp(ctx context.Context, h addon.Host, move Step) error {
	resets, err := h.AccountIDResets(ctx, time.Time{})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrReadResets, err)
	}
	if len(resets) == 0 {
		return nil
	}
	err = retrytx.Run(ctx, h.DB(ctx), func(tx *gorm.DB) error {
		for _, r := range resets {
			if err := move(tx, r.OldID, r.NewID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMoveRows, err)
	}
	return nil
}

// Columns moves every column of the models' tables that names an account
// (IsAccount). The rows keep their updated_at and version: nobody changed
// them.
//
// Where the account is in a unique index, a row of the new id may be there
// already, as when an instance of the version before still ran after the
// reset. Both rows then say the same thing of the same person, and the older
// one stays: the date somebody joined a team is the first.
func Columns(models ...any) Step {
	return func(tx *gorm.DB, oldID, newID int64) error {
		for _, m := range models {
			s, err := Schema(tx, m)
			if err != nil {
				return err
			}
			for _, f := range s.Fields {
				if !IsAccount(f) {
					continue
				}
				if err := MoveField(tx, s, f, oldID, newID, KeepOlder); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// Keep deletes one of each two rows of the table that would be one under a
// unique index once column moves from oldID to newID. key are the index's
// other columns.
type Keep func(tx *gorm.DB, s *schema.Schema, column string, key []string, oldID, newID int64) error

// MoveField moves the id oldID in f's column of s's table to newID. Of two
// rows that would then be one under a unique index, keep picks the one that
// stays.
func MoveField(tx *gorm.DB, s *schema.Schema, f *schema.Field, oldID, newID int64, keep Keep) error {
	for _, key := range UniqueWith(s, f) {
		if err := keep(tx, s, f.DBName, key, oldID, newID); err != nil {
			return err
		}
	}
	return moveColumn(tx.Table(s.Table), f.DBName, oldID, newID)
}

// Values moves the account ids in columns of m's table that hold one only
// in the rows where matches, and something else in the others.
func Values(m any, columns []string, where string, args ...any) Step {
	return func(tx *gorm.DB, oldID, newID int64) error {
		s, err := Schema(tx, m)
		if err != nil {
			return err
		}
		for _, c := range columns {
			if err := moveColumn(tx.Table(s.Table).Where(where, args...), c, oldID, newID); err != nil {
				return err
			}
		}
		return nil
	}
}

// moveColumn is by table, never by model: UpdateColumn writes the new id
// back into a model, and a next reset would then match no rows.
func moveColumn(rows *gorm.DB, column string, oldID, newID int64) error {
	return rows.Where(clause.Eq{Column: clause.Column{Name: column}, Value: oldID}).UpdateColumn(column, newID).Error
}

// KeepOlder keeps the row created first, or the old id's when neither is
// older. A table that does not say when a row was created keeps the new
// id's.
func KeepOlder(tx *gorm.DB, s *schema.Schema, column string, key []string, oldID, newID int64) error {
	if s.LookUpField("created_at") == nil {
		return KeepNew(tx, s, column, key, oldID, newID)
	}
	table := s.Table
	older := twin(tx, table, column, key, newID).
		Where(clause.Lt{Column: clause.Column{Table: "twin", Name: "created_at"}, Value: clause.Column{Table: table, Name: "created_at"}})
	if err := rowsOf(tx, table, column, oldID).Where("EXISTS (?)", older).Delete(nil).Error; err != nil {
		return err
	}
	return rowsOf(tx, table, column, newID).Where("EXISTS (?)", twin(tx, table, column, key, oldID)).Delete(nil).Error
}

// KeepNew keeps the row of the new id.
func KeepNew(tx *gorm.DB, s *schema.Schema, column string, key []string, oldID, newID int64) error {
	return rowsOf(tx, s.Table, column, oldID).Where("EXISTS (?)", twin(tx, s.Table, column, key, newID)).Delete(nil).Error
}

// twin selects id's row that key's columns make the same as the table's.
func twin(tx *gorm.DB, table, column string, key []string, id int64) *gorm.DB {
	q := tx.Table(table + " AS twin").Select("1").Where(clause.Eq{Column: clause.Column{Table: "twin", Name: column}, Value: id})
	for _, k := range key {
		q = q.Where(clause.Eq{Column: clause.Column{Table: "twin", Name: k}, Value: clause.Column{Table: table, Name: k}})
	}
	return q
}

func rowsOf(tx *gorm.DB, table, column string, id int64) *gorm.DB {
	return tx.Table(table).Where(clause.Eq{Column: clause.Column{Table: table, Name: column}, Value: id})
}

// Schema is how GORM reads the model m.
func Schema(db *gorm.DB, m any) (*schema.Schema, error) {
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(m); err != nil {
		return nil, fmt.Errorf("%w %T: %w", ErrModel, m, err)
	}
	return stmt.Schema, nil
}

// IsAccount is whether a field names an account: a stored int64, or a
// pointer to one, called ...UserID, or for what the account did, ...By, such
// as InvitedBy. An add-on's tests fail on an id called anything else until
// it says what the id names (accountidtest).
func IsAccount(f *schema.Field) bool {
	return f.DBName != "" && f.IndirectFieldType.Kind() == reflect.Int64 &&
		(strings.HasSuffix(f.Name, "UserID") || strings.HasSuffix(f.Name, "By"))
}

// UniqueWith are the unique indexes of s that f is in, its primary key among
// them, each as its other columns.
func UniqueWith(s *schema.Schema, f *schema.Field) [][]string {
	var keys [][]string
	add := func(columns []string) {
		if i := slices.Index(columns, f.DBName); i >= 0 {
			keys = append(keys, slices.Delete(columns, i, i+1))
		}
	}
	add(slices.Clone(s.PrimaryFieldDBNames))
	for _, idx := range s.ParseIndexes() {
		if idx.Class != "UNIQUE" {
			continue
		}
		var columns []string
		for _, c := range idx.Fields {
			columns = append(columns, c.DBName)
		}
		add(columns)
	}
	return keys
}
