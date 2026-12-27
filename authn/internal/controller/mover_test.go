// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// shelf stands in for the two tables of accounts, without a database: each a
// row by id, nil when there is no table.
type shelf struct {
	server, addon map[int64]string
	view          bool // a view under the server's table's name
	columns       []string
	rootMade      time.Time
	root          bool // the server keeps when root was made
	uses          []string
	views         []model.View
	breaking      bool // the database can leave a view broken
	// broken are the views that cannot be read now, and breaks those that
	// cannot once a table is dropped.
	broken, breaks []string
	// spoil changes what is copied.
	spoil func(to map[int64]string)
	kept  error // what DropTable answers

	fail    map[string]error
	calls   []string
	dropped []string
	closed  bool
}

// old is a server with its accounts in its own table: root and two others.
func old() *shelf {
	return &shelf{server: map[int64]string{1: "root", 20: "ada", 21: "bob@deleted"}, addon: map[int64]string{}, columns: []string{"id", "email"}}
}

// moved is one whose accounts are in the add-on's.
func moved() *shelf {
	return &shelf{addon: map[int64]string{20: "ada", 21: "bob@deleted"}, columns: []string{"id"}}
}

func (s *shelf) call(step string) error {
	s.calls = append(s.calls, step)
	return s.fail[step]
}

func (s *shelf) table(name string) map[int64]string {
	if name == addon.AccountsTable {
		return s.server
	}
	return s.addon
}

func (s *shelf) Transaction(_ context.Context, steps func(repository.Tables) error) error {
	if err := s.call("Transaction"); err != nil {
		return err
	}
	server, own := maps.Clone(s.server), maps.Clone(s.addon)
	err := steps(s)
	if err != nil {
		s.server, s.addon = server, own
	}
	return err
}

func (s *shelf) Lock(context.Context) error             { return s.call("Lock") }
func (s *shelf) HoldTables(context.Context, bool) error { return s.call("HoldTables") }
func (s *shelf) Close()                                 { s.closed = true }

func (s *shelf) HasTable(_ context.Context, name string) (bool, error) {
	if name == "root_accounts" {
		return s.root, s.call("HasTable root")
	}
	return s.table(name) != nil, s.call("HasTable")
}

func (s *shelf) HasView(context.Context, string) (bool, error) { return s.view, s.call("HasView") }

func (s *shelf) HasAccounts(context.Context) (bool, error) {
	return len(s.addon) > 0, s.call("HasAccounts")
}

func (s *shelf) CountAccounts(context.Context) (int64, error) {
	return int64(len(s.addon)), s.call("CountAccounts")
}

func (s *shelf) people() []int64 {
	ids := slices.Sorted(maps.Keys(s.server))
	return slices.DeleteFunc(ids, func(id int64) bool { return id == addon.RootAccountID })
}

func (s *shelf) CountPeople(context.Context) (int64, error) {
	return int64(len(s.people())), s.call("CountPeople")
}

func (s *shelf) ListPeople(_ context.Context, most int) ([]int64, error) {
	ids := s.people()
	return ids[:min(most, len(ids))], s.call("ListPeople")
}

func (s *shelf) CountOtherPeople(context.Context, string) (int64, error) {
	return int64(len(s.people())), s.call("CountOtherPeople")
}

func (s *shelf) ListColumns(context.Context) ([]string, error) {
	if err := s.call("ListColumns"); err != nil {
		return nil, err
	}
	return slices.Clone(s.columns), nil
}

func (s *shelf) CopyAccounts(_ context.Context, from, to string) error {
	if err := s.call("CopyAccounts"); err != nil {
		return err
	}
	for id, row := range s.table(from) {
		if id != addon.RootAccountID {
			s.table(to)[id] = row
		}
	}
	if s.spoil != nil {
		s.spoil(s.table(to))
	}
	return nil
}

func (s *shelf) CountCopied(_ context.Context, table string) (c model.Copied, err error) {
	for id, row := range s.table(table) {
		if id != addon.RootAccountID {
			c.Accounts++
			if strings.HasSuffix(row, "@deleted") {
				c.Deleted++
			}
		}
	}
	return c, s.call("CountCopied " + table)
}

func (s *shelf) ListDiffering(_ context.Context, from, to string, most int) ([]int64, error) {
	var ids []int64
	for id, row := range s.table(from) {
		if id != addon.RootAccountID && s.table(to)[id] != row && len(ids) < most {
			ids = append(ids, id)
		}
	}
	return ids, s.call("ListDiffering")
}

func (s *shelf) CountRoot(context.Context) (int64, error) {
	_, ok := s.server[addon.RootAccountID]
	if ok {
		return 1, s.call("CountRoot")
	}
	return 0, s.call("CountRoot")
}

func (s *shelf) GetRootMade(context.Context) (time.Time, error) {
	return s.rootMade, s.call("GetRootMade")
}

func (s *shelf) CreateServerTable(context.Context) error {
	if err := s.call("CreateServerTable"); err != nil {
		return err
	}
	s.server = map[int64]string{}
	return nil
}

func (s *shelf) CreateServerAccount(_ context.Context, a model.ServerAccount) error {
	if err := s.call("CreateServerAccount"); err != nil {
		return err
	}
	s.server[a.ID] = a.Email + " " + a.Name + " " + a.CreatedAt.Format(time.DateOnly)
	return nil
}

func (s *shelf) ListUses(context.Context, string) ([]string, error) {
	return slices.Clone(s.uses), s.call("ListUses")
}

func (s *shelf) ListViews(context.Context, string) ([]model.View, bool, error) {
	return slices.Clone(s.views), s.breaking, s.call("ListViews")
}

func (s *shelf) ViewReadable(_ context.Context, name string) bool {
	return !slices.Contains(s.broken, name) && (len(s.dropped) == 0 || !slices.Contains(s.breaks, name))
}

func (s *shelf) DropTable(_ context.Context, table string) error {
	if err := s.call("DropTable"); err != nil {
		return err
	}
	if s.kept != nil {
		return s.kept
	}
	s.dropped = append(s.dropped, table)
	if table == addon.AccountsTable {
		s.server = nil
	} else {
		s.addon = nil
	}
	return nil
}

func TestMoveThereAndBack(t *testing.T) {
	s := old()
	m := NewMover(s)
	if got, err := m.TakeUnless(nil); err != nil || got != (entity.Moved{Accounts: 2, Deleted: 1, Done: true}) || s.server != nil || len(s.addon) != 2 {
		t.Errorf("%+v, %v", got, err)
	}
	if got := strings.Join(s.calls[:3], ", "); got != "Transaction, Lock, HasTable" {
		t.Errorf("began with %s", got)
	}
	if got, err := m.TakeUnless(nil); err != nil || got != (entity.Moved{}) {
		t.Errorf("again: %+v, %v", got, err)
	}
	s.root, s.rootMade = true, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if got, err := m.GiveBack(); err != nil || got != (entity.Moved{Accounts: 2, Deleted: 1, Done: true}) || s.addon != nil ||
		s.server[1] != repository.RootEmail+" "+repository.RootName+" 2026-12-01" || len(s.server) != 3 {
		t.Errorf("back: %+v, %v, %v", got, err, s.server)
	}
	s.addon = map[int64]string{} // as the next start makes it
	if got, err := m.GiveBack(); err != nil || got != (entity.Moved{}) {
		t.Errorf("back again: %+v, %v", got, err)
	}
	m.Close()
	if !s.closed {
		t.Error("left open")
	}
}

func TestMoveRefused(t *testing.T) {
	not := errors.New("not today")
	s := old()
	if got, err := NewMover(s).TakeUnless(not); got != (entity.Moved{}) || !errors.Is(err, not) || len(s.server) != 3 {
		t.Errorf("%+v, %v", got, err)
	}
	// What an older release left beside the accounts moved is dropped all the
	// same, when nobody but root is in it.
	s = moved()
	s.server = map[int64]string{1: "root"}
	if got, err := NewMover(s).TakeUnless(not); err != nil || got != (entity.Moved{DroppedEmpty: true}) || s.server != nil {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestMoveStops(t *testing.T) {
	for name, c := range map[string]struct {
		s      func() *shelf
		back   bool
		want   error
		suffix string
	}{
		"people in both": {func() *shelf {
			s := moved()
			s.server = map[int64]string{700: "x", 701: "y"}
			return s
		}, false, ErrBothTables, "2 there, the first ids: [700 701]"},
		"people in both, back": {func() *shelf {
			s := moved()
			s.server = map[int64]string{700: "x"}
			return s
		}, true, ErrBothTables, "1 there, the first ids: [700]"},
		"a column nobody knows": {func() *shelf {
			s := old()
			s.columns = []string{"id", "badge"}
			return s
		}, false, ErrColumns, ": badge"},
		"a row changed": {func() *shelf {
			s := old()
			s.spoil = func(to map[int64]string) { to[20] = "eve" }
			return s
		}, false, ErrNotTheSame, "the first ids that differ: [20]"},
		"a row too many": {func() *shelf {
			s := old()
			s.spoil = func(to map[int64]string) { to[77] = "x" }
			return s
		}, false, ErrNotTheSame, "2 accounts, 1 of them deleted, became 3 and 1; the first ids that differ: []"},
		"in use": {func() *shelf {
			s := old()
			s.uses = []string{"trigger audit", "table badges"}
			return s
		}, false, repository.ErrInUse, "users, by: trigger audit, table badges"},
		"in use, though the database keeps it too": {func() *shelf {
			s := old()
			s.uses, s.views, s.kept = []string{"trigger audit"}, []model.View{{Name: "v"}}, errDown
			return s
		}, false, repository.ErrInUse, "users, by: trigger audit"},
		"a view that breaks": {func() *shelf {
			s := old()
			s.views, s.breaks = []model.View{{Name: "people", Uses: true}, {Name: "elsewhere"}}, []string{"people"}
			return s
		}, false, repository.ErrInUse, "users, by: view people"},
		"a view broken before": {func() *shelf {
			s := old()
			s.views, s.broken = []model.View{{Name: "theirs", Uses: true}, {Name: "nowhere"}}, []string{"theirs", "nowhere"}
			return s
		}, false, repository.ErrInUse, "users, by: view theirs"},
		"a view under the name": {func() *shelf {
			s := moved()
			s.view = true
			return s
		}, true, repository.ErrInUse, "users, by: view users"},
		"kept by the database": {func() *shelf {
			s := old()
			s.kept = repository.ErrNotOwner
			return s
		}, false, repository.ErrNotOwner, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := c.s()
			server, own := maps.Clone(s.server), maps.Clone(s.addon)
			move := NewMover(s).GiveBack
			if !c.back {
				move = func() (entity.Moved, error) { return NewMover(s).TakeUnless(nil) }
			}
			got, err := move()
			if got != (entity.Moved{}) || !errors.Is(err, c.want) || !strings.HasSuffix(err.Error(), c.suffix) {
				t.Errorf("%+v, %v", got, err)
			}
			if !maps.Equal(s.server, server) || !maps.Equal(s.addon, own) {
				t.Errorf("something was changed: %v, %v", s.server, s.addon)
			}
		})
	}
}

// Every step that fails ends the move, with nothing changed.
func TestMoveFails(t *testing.T) {
	ways := map[string]struct {
		s     func() *shelf
		back  bool
		steps []string
	}{
		"take": {old, false, []string{"Transaction", "Lock", "HasTable", "HoldTables", "CountAccounts", "CountPeople", "ListColumns",
			"CopyAccounts", "CountCopied " + addon.AccountsTable, "CountCopied " + model.AccountsTable, "ListDiffering", "ListUses", "ListViews", "DropTable"}},
		"give back": {func() *shelf { s := moved(); s.root = true; return s }, true, []string{"HasTable", "HoldTables", "CountAccounts", "HasView",
			"CreateServerTable", "CountRoot", "HasTable root", "GetRootMade", "CreateServerAccount", "CopyAccounts", "DropTable"}},
		"people in both": {func() *shelf {
			s := moved()
			s.server = map[int64]string{700: "x"}
			return s
		}, false, []string{"CountPeople", "ListPeople"}},
	}
	for way, c := range ways {
		for _, step := range c.steps {
			s := c.s()
			s.fail = map[string]error{step: errDown}
			m := NewMover(s)
			move := m.GiveBack
			if !c.back {
				move = func() (entity.Moved, error) { return m.TakeUnless(nil) }
			}
			if got, err := move(); got != (entity.Moved{}) || !errors.Is(err, errDown) {
				t.Errorf("%s, %s failing: %+v, %v", way, step, got, err)
			}
		}
	}
}

// A deadlock with an older instance is tried again, any other error is not.
func TestMoveStartsOver(t *testing.T) {
	for _, c := range []struct {
		err   error
		tries int
	}{{postgres("40P01"), Attempts}, {errDown, 1}} {
		s := old()
		s.fail = map[string]error{"Lock": c.err}
		if _, err := NewMover(s).TakeUnless(nil); !errors.Is(err, c.err) || strings.Count(strings.Join(s.calls, " "), "Transaction") != c.tries {
			t.Errorf("%v: %v, asked %q", c.err, err, s.calls)
		}
	}
}

func TestHaveMoved(t *testing.T) {
	for name, c := range map[string]struct {
		s    func() *shelf
		want bool
		err  error
	}{
		"before":           {old, false, nil},
		"after":            {moved, true, nil},
		"nobody, no table": {func() *shelf { return &shelf{addon: map[int64]string{}} }, true, nil},
		"beside root's":    {func() *shelf { s := moved(); s.server = map[int64]string{1: "root"}; return s }, true, nil},
		"nobody moved":     {func() *shelf { s := old(); s.addon = map[int64]string{}; return s }, false, nil},
		"both":             {func() *shelf { s := moved(); s.server = map[int64]string{5: "x"}; return s }, false, ErrBothTables},
		"not asked":        {func() *shelf { s := old(); s.fail = map[string]error{"HasTable": errDown}; return s }, false, errDown},
		"not read": {func() *shelf {
			s := moved()
			s.server = map[int64]string{}
			s.fail = map[string]error{"HasAccounts": errDown}
			return s
		}, false, errDown},
		"not counted": {func() *shelf {
			s := moved()
			s.server = map[int64]string{}
			s.fail = map[string]error{"CountOtherPeople": errDown}
			return s
		}, false, errDown},
	} {
		if got, err := NewMover(c.s()).HaveMoved(); got != c.want || !errors.Is(err, c.err) || c.err == nil && err != nil {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// What already stops a move has the table dropped, to be undone, only where
// that names the views it breaks too.
func TestMoveTriesTheDrop(t *testing.T) {
	for _, breaks := range []bool{true, false} {
		s := old()
		s.uses, s.breaking = []string{"trigger audit"}, breaks
		if _, err := NewMover(s).TakeUnless(nil); !errors.Is(err, repository.ErrInUse) {
			t.Fatal(err)
		}
		if got := slices.Contains(s.calls, "DropTable"); got != breaks {
			t.Errorf("breaks %v: asked %q", breaks, s.calls)
		}
	}
}
