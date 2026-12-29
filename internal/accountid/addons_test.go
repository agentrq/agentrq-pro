// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountid_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	_ "github.com/agentrq/agentrq-pro/authn"
	_ "github.com/agentrq/agentrq-pro/authz"
	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	_ "github.com/agentrq/agentrq-pro/limits"
	_ "github.com/agentrq/agentrq-pro/projects"
	_ "github.com/agentrq/agentrq-pro/stripe"
	_ "github.com/agentrq/agentrq-pro/teams"
	_ "github.com/agentrq/agentrq-pro/webhook"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// Every add-on here on one server, each with rows of root's and of another
// account's in every table, made from the models: an add-on or a table added
// later is tested as it is.

const (
	rootWas, root = int64(482467435371298817), int64(1)
	bob           = int64(482467435371298818)
	// noAccount is what every id that names no account is above.
	noAccount = int64(900_000_000)
)

// linked are the add-ons this repository builds in, off, as each is until an
// admin turns it on: their hooks run all the same.
func linked(t *testing.T) (all []addon.AddOn, config map[string]string) {
	t.Helper()
	config = map[string]string{}
	var names []string
	for _, a := range addon.Registered() {
		all = append(all, a)
		names = append(names, a.Name)
		config[a.Block] = "enabled: false"
	}
	slices.Sort(names)
	if folders := addOnFolders(t); !slices.Equal(names, folders) {
		t.Fatalf("the add-ons imported here are %q, and the folders that hold one %q: import the new one above", names, folders)
	}
	return all, config
}

// addOnFolders are the folders that hold an add-on's backend, as
// scripts/link.sh finds them, by name.
func addOnFolders(t *testing.T) (folders []string) {
	t.Helper()
	root := filepath.Join("..", "..")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() || slices.Contains([]string{"agentrq", "node_modules", "scripts", "coverage"}, e.Name()) {
			continue
		}
		if files, _ := filepath.Glob(filepath.Join(root, e.Name(), "*.go")); len(files) > 0 {
			folders = append(folders, e.Name())
		}
	}
	return folders
}

// Each add-on has a test that says what its columns hold
// (accountidtest.Problems). Without one, a column that names an account under
// another name, such as a member's id, moves nowhere and fails nothing.
func TestEveryAddOnSaysWhatItsColumnsHold(t *testing.T) {
	for _, folder := range addOnFolders(t) {
		found := false
		err := filepath.WalkDir(filepath.Join("..", "..", folder), func(path string, _ fs.DirEntry, err error) error {
			if err != nil || !strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			found = found || strings.Contains(string(src), "accountidtest.Problems(")
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if !found {
			t.Errorf("%s has no TestEveryAccountColumnMoves: add one that gives accountidtest.Problems its models", folder)
		}
	}
}

func modelsOf(all []addon.AddOn) (models []any) {
	for _, a := range all {
		models = append(models, a.Models...)
	}
	return models
}

func hooksOf(all []addon.AddOn) (hooks []addon.Hooks) {
	for _, a := range all {
		hooks = append(hooks, a.Hooks)
	}
	return hooks
}

// seed gives each model a row whose every account is account, and whose
// other fields each hold something of their own.
func seed(db *gorm.DB, models []any, account int64, next *int64) error {
	for _, m := range models {
		if err := seedRow(db, m, account, next, nil); err != nil {
			return err
		}
	}
	return nil
}

// seedRow is seed's row of one model, but for the columns set names.
func seedRow(db *gorm.DB, m any, account int64, next *int64, set map[string]any) error {
	s, err := accountid.Schema(db, m)
	if err != nil {
		return err
	}
	row := reflect.New(s.ModelType)
	for _, f := range s.Fields {
		if f.DBName == "" {
			continue
		}
		*next++
		if to, ok := set[f.DBName]; ok {
			if err := f.Set(context.Background(), row.Elem(), to); err != nil {
				return err
			}
			continue
		}
		v := row.Elem().FieldByIndex(f.StructField.Index)
		if v.Kind() == reflect.Pointer {
			v.Set(reflect.New(v.Type().Elem()))
			v = v.Elem()
		}
		switch {
		case accountid.IsAccount(f):
			v.SetInt(account)
		case v.Type() == reflect.TypeFor[time.Time]():
			v.Set(reflect.ValueOf(time.Date(2026, 12, 1, 9, 0, int(*next%60), 0, time.UTC)))
		case v.Kind() == reflect.Int64:
			v.SetInt(noAccount + *next)
		case v.Kind() == reflect.Int16 && f.PrimaryKey:
			v.SetInt(*next)
		case v.Kind() == reflect.String:
			// Three letters fit every column.
			v.SetString(string([]byte{'A' + byte(*next/676%26), 'A' + byte(*next/26%26), 'A' + byte(*next%26)}))
		case v.Kind() == reflect.Slice:
			v.SetBytes([]byte(`{"type":"message.created","data":{"message":{"id":"x","userId":"` + monoflake.ID(account).String() + `","text":"hi"}}}`))
		}
	}
	if err := db.Create(row.Interface()).Error; err != nil {
		return fmt.Errorf("%T: %w", m, err)
	}
	return nil
}

// moved is what rows are to be once root has its new id: the same, but for
// the accounts, by the models' own word for them.
func moved(t *testing.T, db *gorm.DB, models []any, rows map[string][]map[string]any) map[string][]map[string]any {
	t.Helper()
	was, now := monoflake.ID(rootWas).String(), monoflake.ID(root).String()
	out := map[string][]map[string]any{}
	for _, m := range models {
		s, err := accountid.Schema(db, m)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows[s.Table] {
			r = maps.Clone(r)
			for _, f := range s.Fields {
				if accountid.IsAccount(f) && r[f.DBName] == rootWas {
					r[f.DBName] = root
				}
				if b, ok := r[f.DBName].([]byte); ok {
					r[f.DBName] = []byte(strings.ReplaceAll(string(b), was, now))
				}
			}
			out[s.Table] = append(out[s.Table], r)
		}
	}
	return out
}

func rowsOf(t *testing.T, db *gorm.DB, models []any) map[string][]map[string]any {
	t.Helper()
	rows, err := accountidtest.Rows(db, models)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// Each add-on's tables follow root to its new id with every add-on off, and
// again changes nothing; every other row stays byte for byte. An error in
// any one of them leaves every table of all three, and the server's own, as
// they were.
func TestEveryAddOnFollowsRootsReset(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		all, off := linked(t)
		maps.Copy(off, config)
		models := modelsOf(all)
		s := servertest.Start(t, servertest.Options{AddOns: all, Config: off})
		db := s.DB()
		accountidtest.AddUser(t, s, rootWas, "Root")
		accountidtest.AddUser(t, s, bob, "Bob")
		s.AddWorkspace(100, rootWas, "roots")
		s.AddWorkspace(200, bob, "bobs")
		var next int64
		if err := errors.Join(seed(db, models, rootWas, &next), seed(db, models, bob, &next)); err != nil {
			t.Fatal(err)
		}
		owners := func() (ids []int64) {
			db.Table("workspaces").Where("id IN (100, 200)").Order("id").Pluck("user_id", &ids)
			return ids
		}
		before := rowsOf(t, db, models)
		for table, rows := range before {
			if len(rows) != 2 {
				t.Errorf("%s has %d rows to start with", table, len(rows))
			}
		}

		// Each add-on's own tables in turn cannot be written.
		boom := errors.New("disk full")
		// An add-on with no account in its tables needs no hook: one with an
		// account and none is found by its rows, below.
		hooked := slices.DeleteFunc(slices.Clone(all), func(a addon.AddOn) bool { return a.Hooks.AccountIDReset == nil })
		for _, a := range hooked {
			prefix := addon.TablePrefix(a.Name)
			left := 1 // The first write goes through, so there is one to undo.
			s.FailDB(func(op string, tx *gorm.DB) error {
				if op != "update" || !strings.HasPrefix(tx.Statement.Table, prefix) {
					return nil
				}
				if left--; left >= 0 {
					return nil
				}
				return boom
			})
			err := accountidtest.ResetAccount(db, rootWas, root, hooksOf(all)...)
			s.FailDB(nil)
			if !errors.Is(err, boom) {
				t.Errorf("%s failing: the reset gave %v", a.Name, err)
			}
			if d := accountidtest.Diff(before, rowsOf(t, db, models)); len(d) != 0 || !slices.Equal(owners(), []int64{rootWas, bob}) {
				t.Errorf("%s failing left the server's rows at %v, and changed\n%s", a.Name, owners(), strings.Join(d, "\n"))
			}
		}

		if err := accountidtest.ResetAccount(db, rootWas, root, hooksOf(all)...); err != nil {
			t.Fatal(err)
		}
		want := moved(t, db, models, before)
		if len(accountidtest.Diff(before, want)) == 0 {
			t.Fatal("no row names root")
		}
		if d := accountidtest.Diff(want, rowsOf(t, db, models)); len(d) != 0 || !slices.Equal(owners(), []int64{root, bob}) {
			t.Errorf("the workspaces are of %v, and these rows are not as they should be\n%s", owners(), strings.Join(d, "\n"))
		}
		for _, a := range hooked {
			if err := db.Transaction(func(tx *gorm.DB) error { return a.Hooks.AccountIDReset(tx, rootWas, root) }); err != nil {
				t.Errorf("%s again: %v", a.Name, err)
			}
		}
		if d := accountidtest.Diff(want, rowsOf(t, db, models)); len(d) != 0 {
			t.Errorf("a second reset changed\n%s", strings.Join(d, "\n"))
		}
	})
}
