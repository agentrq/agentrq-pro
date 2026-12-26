// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountid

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

	"github.com/agentrq/agentrq/backend/addon"
)

// seat is a table whose account is in a unique index, and choice one whose
// two accounts are in its primary key.
type seat struct {
	ID        int64 `gorm:"primaryKey;autoIncrement:false"`
	RoomID    int64 `gorm:"uniqueIndex:uk_seats,priority:1;index:idx_seats_room"`
	UserID    int64 `gorm:"uniqueIndex:uk_seats,priority:2"`
	GivenBy   *int64
	Kind      int64
	Was       int64
	CreatedAt time.Time
	UpdatedAt time.Time
	// AskUserID is not stored.
	AskUserID int64 `gorm:"-"`
}

type choice struct {
	RoomID      int64 `gorm:"primaryKey;autoIncrement:false"`
	UserID      int64 `gorm:"primaryKey;autoIncrement:false"`
	OtherUserID int64 `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt   time.Time
}

func (seat) TableName() string   { return "seats" }
func (choice) TableName() string { return "choices" }

const (
	was, now, other = int64(42), int64(1), int64(7)
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// onEach runs run on a new SQLite database, and on a new Postgres one when
// AGENTRQ_TEST_POSTGRES_DSN names one, with both tables.
func onEach(t *testing.T, run func(t *testing.T, db *gorm.DB)) {
	open := func(t *testing.T, d gorm.Dialector) *gorm.DB {
		db, err := gorm.Open(d, &gorm.Config{Logger: logger.Discard})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if sqlDB, err := db.DB(); err == nil {
				_ = sqlDB.Close()
			}
		})
		return db
	}
	migrated := func(t *testing.T, db *gorm.DB) *gorm.DB {
		if err := db.AutoMigrate(&seat{}, &choice{}); err != nil {
			t.Fatal(err)
		}
		return db
	}
	t.Run("sqlite", func(t *testing.T) {
		run(t, migrated(t, open(t, sqlite.Open("file:"+filepath.Join(t.TempDir(), "a.db")))))
	})
	if dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN"); dsn != "" {
		t.Run("postgres", func(t *testing.T) {
			admin, name := open(t, postgres.Open(dsn)), fmt.Sprintf("accountid_unit_%d", time.Now().UnixNano())
			if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { admin.Exec("DROP DATABASE " + name + " WITH (FORCE)") })
			run(t, migrated(t, open(t, postgres.Open(dsn+" dbname="+name))))
		})
	}
}

func create(t *testing.T, db *gorm.DB, rows ...any) {
	t.Helper()
	for _, r := range rows {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// seats are the seats, "id room user given-by kind was", by id.
func seats(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var rows []seat
	if err := db.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range rows {
		by := int64(0)
		if s.GivenBy != nil {
			by = *s.GivenBy
		}
		out = append(out, fmt.Sprint(s.ID, s.RoomID, s.UserID, by, s.Kind, s.Was))
	}
	return strings.Join(out, ", ")
}

func ptr(id int64) *int64 { return &id }

// Every account column moves, a pointer's too, with the updated_at as it
// was; no other id of the same number does. Again, nothing changes.
func TestMoveMovesTheAccountColumns(t *testing.T) {
	onEach(t, func(t *testing.T, db *gorm.DB) {
		create(t, db,
			&seat{ID: was, RoomID: was, UserID: was, GivenBy: ptr(other), Kind: 1, Was: was, CreatedAt: t0, UpdatedAt: t0},
			&seat{ID: 2, RoomID: 2, UserID: other, GivenBy: ptr(was), Kind: 2, Was: was, CreatedAt: t0, UpdatedAt: t0},
			&seat{ID: 3, RoomID: 3, UserID: 0, Kind: 1, Was: 0, CreatedAt: t0, UpdatedAt: t0})
		for range 2 {
			err := db.Transaction(func(tx *gorm.DB) error {
				return Move(tx, was, now, Columns(&seat{}, &choice{}), Values(&seat{}, []string{"was"}, "kind = ?", 1))
			})
			if got := seats(t, db); err != nil || got != "2 2 7 1 2 42, 3 3 0 0 1 0, 42 42 1 7 1 1" {
				t.Errorf("moved to %s, %v", got, err)
			}
		}
		var changed int64
		if db.Model(&seat{}).Where("updated_at <> ?", t0).Count(&changed); changed != 0 {
			t.Errorf("%d rows say they were updated", changed)
		}
	})
}

// A reset of nobody's id, or to the same one, moves nothing: a column of
// nobody's holds 0.
func TestMoveOfNobody(t *testing.T) {
	step := func(*gorm.DB, int64, int64) error { return errors.New("moved") }
	for _, ids := range [][2]int64{{0, 1}, {1, 1}} {
		if err := Move(nil, ids[0], ids[1], step); err != nil {
			t.Errorf("a reset of %d to %d: %v", ids[0], ids[1], err)
		}
	}
	if err := Move(nil, 2, 1, step); err == nil {
		t.Error("a step's failure was not passed on")
	}
}

// Where the new id has a row already, the older of the two stays, as the new
// id's, and the start goes on; another room's, and another account's, stay.
func TestTheOlderOfTwoRowsStays(t *testing.T) {
	later := t0.Add(time.Hour)
	for name, c := range map[string]struct {
		old, new time.Time
		want     int64
	}{
		"the old id's is older": {t0, later, 1},
		"the new id's is older": {later, t0, 2},
		"both are as old":       {t0, t0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			onEach(t, func(t *testing.T, db *gorm.DB) {
				create(t, db, &seat{ID: 1, RoomID: 5, UserID: was, CreatedAt: c.old}, &seat{ID: 2, RoomID: 5, UserID: now, CreatedAt: c.new},
					&seat{ID: 3, RoomID: 5, UserID: other, CreatedAt: t0}, &seat{ID: 4, RoomID: 6, UserID: was, CreatedAt: t0}, &seat{ID: 5, RoomID: 7, UserID: now, CreatedAt: later})
				if err := db.Transaction(func(tx *gorm.DB) error { return Move(tx, was, now, Columns(&seat{})) }); err != nil {
					t.Fatal(err)
				}
				if got, want := seats(t, db), fmt.Sprintf("%d 5 1 0 0 0, 3 5 7 0 0 0, 4 6 1 0 0 0, 5 7 1 0 0 0", c.want); got != want {
					t.Errorf("left %s, want %s", got, want)
				}
			})
		})
	}
}

// badge is a table that does not say when a row was created.
type badge struct {
	ID     int64 `gorm:"primaryKey;autoIncrement:false"`
	RoomID int64 `gorm:"uniqueIndex:uk_badges"`
	UserID int64 `gorm:"uniqueIndex:uk_badges"`
}

// Where a table does not say which of two rows is older, the new id's
// stays, and the move goes on.
func TestTheNewIDsRowStaysWithoutACreationTime(t *testing.T) {
	onEach(t, func(t *testing.T, db *gorm.DB) {
		if err := db.AutoMigrate(&badge{}); err != nil {
			t.Fatal(err)
		}
		create(t, db, &badge{1, 5, was}, &badge{2, 5, now}, &badge{3, 6, was}, &badge{4, 7, now}, &badge{5, 5, other})
		for range 2 {
			if err := db.Transaction(func(tx *gorm.DB) error { return Move(tx, was, now, Columns(&badge{})) }); err != nil {
				t.Fatal(err)
			}
			var got []badge
			if err := db.Order("id").Find(&got).Error; err != nil || !slices.Equal(got, []badge{{2, 5, now}, {3, 6, now}, {4, 7, now}, {5, 5, other}}) {
				t.Errorf("left %v, %v", got, err)
			}
		}
	})
}

// KeepNew leaves the new id's row, though the other is older.
func TestKeepNew(t *testing.T) {
	onEach(t, func(t *testing.T, db *gorm.DB) {
		create(t, db, &seat{ID: 1, RoomID: 5, UserID: was, CreatedAt: t0}, &seat{ID: 2, RoomID: 5, UserID: now, CreatedAt: t0.Add(time.Hour)}, &seat{ID: 3, RoomID: 6, UserID: was, CreatedAt: t0})
		s, err := Schema(db, &seat{})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			return MoveField(tx, s, s.LookUpField("UserID"), was, now, KeepNew)
		}); err != nil {
			t.Fatal(err)
		}
		if got, want := seats(t, db), "2 5 1 0 0 0, 3 6 1 0 0 0"; got != want {
			t.Errorf("left %s, want %s", got, want)
		}
	})
}

// Two accounts in one key move each on its own.
func TestTwoAccountsInOneKey(t *testing.T) {
	onEach(t, func(t *testing.T, db *gorm.DB) {
		for _, c := range []choice{{1, was, other, t0}, {1, now, other, t0.Add(time.Hour)}, {1, other, was, t0.Add(time.Hour)}, {1, other, now, t0}, {2, was, was, t0}, {3, 8, 9, t0}} {
			create(t, db, &c)
		}
		if err := db.Transaction(func(tx *gorm.DB) error { return Move(tx, was, now, Columns(&choice{})) }); err != nil {
			t.Fatal(err)
		}
		var rows []choice
		db.Order("room_id, user_id").Find(&rows)
		var got []string
		for _, r := range rows {
			got = append(got, fmt.Sprint(r.RoomID, r.UserID, r.OtherUserID, r.CreatedAt.Equal(t0)))
		}
		if want := []string{"1 1 7 true", "1 7 1 true", "2 1 1 true", "3 8 9 true"}; !slices.Equal(got, want) {
			t.Errorf("left %q, want %q", got, want)
		}
	})
}

// Each statement's failure is passed on, and so is a model GORM cannot read.
func TestMoveFails(t *testing.T) {
	down := errors.New("database unavailable")
	for _, c := range []struct {
		op   string
		skip int
	}{{"delete", 0}, {"delete", 1}, {"update", 0}, {"update", 2}} {
		onEach(t, func(t *testing.T, db *gorm.DB) {
			seen := 0
			fail := func(tx *gorm.DB) {
				if seen++; seen > c.skip {
					_ = tx.AddError(down)
				}
			}
			var err error
			if c.op == "delete" {
				err = db.Callback().Delete().Before("gorm:delete").Register("test:fail", fail)
			} else {
				err = db.Callback().Update().Before("gorm:update").Register("test:fail", fail)
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := Move(db, was, now, Columns(&seat{}), Values(&seat{}, []string{"was"}, "kind = 1")); !errors.Is(err, down) {
				t.Errorf("%s %d failing gave %v", c.op, c.skip, err)
			}
		})
	}
	onEach(t, func(t *testing.T, db *gorm.DB) {
		for what, step := range map[string]Step{"columns": Columns(7), "values": Values(7, nil, "")} {
			if err := Move(db, was, now, step); !errors.Is(err, ErrModel) || !strings.HasPrefix(err.Error(), "read the model int: ") {
				t.Errorf("%s of no model: %v", what, err)
			}
		}
	})
}

// A start moves the rows by the whole log, oldest first, all of it or none.
func TestCatchUp(t *testing.T) {
	onEach(t, func(t *testing.T, db *gorm.DB) {
		create(t, db, &seat{ID: 1, RoomID: 5, UserID: was, CreatedAt: t0})
		var resets []addon.AccountIDReset
		var since []time.Time
		var logErr error
		h := addon.Host{
			DB: func(context.Context) *gorm.DB { return db },
			AccountIDResets: func(_ context.Context, at time.Time) ([]addon.AccountIDReset, error) {
				since = append(since, at)
				return resets, logErr
			},
		}
		move := func(tx *gorm.DB, oldID, newID int64) error {
			if oldID == 99 {
				return errors.New("no")
			}
			return Move(tx, oldID, newID, Columns(&seat{}))
		}
		for _, c := range []struct {
			what   string
			resets []addon.AccountIDReset
			log    error
			want   int64
			err    error
		}{
			{"no reset", nil, nil, was, nil},
			{"the log unread", nil, errors.New("down"), was, ErrReadResets},
			{"the second failing", []addon.AccountIDReset{{OldID: was, NewID: now}, {OldID: 99, NewID: now}}, nil, was, ErrMoveRows},
			{"two in turn", []addon.AccountIDReset{{OldID: was, NewID: 43}, {OldID: 43, NewID: now}}, nil, now, nil},
			{"the same again", []addon.AccountIDReset{{OldID: was, NewID: 43}, {OldID: 43, NewID: now}}, nil, now, nil},
		} {
			resets, logErr = c.resets, c.log
			err := CatchUp(context.Background(), h, move)
			var s seat
			if db.First(&s); !errors.Is(err, c.err) || (c.err == nil) != (err == nil) || s.UserID != c.want {
				t.Errorf("%s: %v, and the seat is %d's, want %d's", c.what, err, s.UserID, c.want)
			}
		}
		if slices.ContainsFunc(since, func(at time.Time) bool { return !at.IsZero() }) {
			t.Errorf("read the log since %v, want since ever", since)
		}
	})
}
