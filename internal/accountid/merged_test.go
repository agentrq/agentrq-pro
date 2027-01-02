// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountid_test

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// Two workspaces of bob's: staying takes takenIn in, which was there before.
const staying, takenIn = int64(100), int64(200)

// notWorkspaces are the names of the id columns that name no workspace, each
// with what it names. Any other id in a table of any add-on names one, and has
// to follow it when it is merged into another (addon.Hooks.WorkspaceMerged).
var notWorkspaces = map[string]string{
	"id":                 "the row",
	"agent_id":           "an agent",
	"blocker_id":         "an issue",
	"contacted_admin_id": "an admin of the server",
	"doc_id":             "a Pano doc",
	"done_admin_id":      "an admin of the server",
	"file_id":            "what an imported file calls it",
	"file_team_id":       "what an imported file calls a team",
	"file_workspace_id":  "what an imported file calls a workspace",
	"from_task_id":       "a task, which keeps its id",
	"invitation_id":      "an invitation",
	"issue_id":           "an issue",
	"job_id":             "an import",
	"milestone_id":       "a milestone",
	"organization_id":    "an organization",
	"parent_id":          "an issue",
	"project_id":         "a project",
	"row_id":             "a row of the add-on's that was imported",
	"skill_id":           "a team's skill",
	"target_id":          "a task, an issue, a run or a Pano doc",
	"task_id":            "a task, which keeps its id",
	"team_id":            "a team",
	"team_workspace_id":  "a team's workspace",
	"trigger_id":         "a trigger, which keeps its id",
	"webhook_id":         "a webhook",
}

// onlyAs is what else a row has for an id to name a workspace, in the tables
// where it names others too.
var onlyAs = map[string]map[string]any{"addon_authz_relations": {"object_type": int16(1)}}

// workspacesOf are the columns of s that name a workspace.
func workspacesOf(s *schema.Schema) (columns []*schema.Field) {
	for _, f := range s.Fields {
		if f.DBName != "" && f.IndirectFieldType.Kind() == reflect.Int64 && strings.HasSuffix(f.Name, "ID") &&
			!accountid.IsAccount(f) && notWorkspaces[f.DBName] == "" {
			columns = append(columns, f)
		}
	}
	return columns
}

// naming is how many rows of the models name the workspace, by column.
func naming(t *testing.T, db *gorm.DB, models []any, workspace int64) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	for _, m := range models {
		s, err := accountid.Schema(db, m)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range workspacesOf(s) {
			var n int64
			if err := db.Table(s.Table).Where(f.DBName+" = ?", workspace).Where(onlyAs[s.Table]).Count(&n).Error; err != nil {
				t.Fatal(err)
			}
			if n > 0 {
				out[s.Table+"."+f.DBName] = n
			}
		}
	}
	return out
}

// Whatever any add-on keeps on a workspace is the other's once the two are
// merged, with every add-on off, and the deletion of the one that is gone finds
// nothing left. Each table gets a row from its model: one with a workspace in
// it that is added later fails here until it follows, or notWorkspaces says
// what its id names.
func TestEveryAddOnFollowsAMergedWorkspace(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		all, off := linked(t)
		maps.Copy(off, config)
		models := modelsOf(all)
		s := servertest.Start(t, servertest.Options{AddOns: all, Config: off})
		db := s.DB()
		accountidtest.AddUser(t, s, rootWas, "Ada")
		accountidtest.AddUser(t, s, bob, "Bob")
		s.AddWorkspace(staying, rootWas, "api")
		s.AddWorkspace(takenIn, bob, "api")
		// The server merges nothing while one of them hears of workspaces and not
		// of their merges.
		for _, a := range all {
			h := a.Hooks
			if h.WorkspaceMerged == nil && (h.WorkspaceIDReset != nil || h.WorkspaceMoved != nil || h.WorkspaceArchived != nil || h.WorkspaceDeleting != nil || h.WorkspaceDeleted != nil) {
				t.Errorf("%s keeps every two workspaces from being merged: it has no Hooks.WorkspaceMerged", a.Name)
			}
		}

		var next int64
		columns := 0
		// Where a workspace has one row of a kind, the one that stays gets its own.
		var twice []string
		for _, m := range models {
			sc, err := accountid.Schema(db, m)
			if err != nil {
				t.Fatal(err)
			}
			set := maps.Clone(onlyAs[sc.Table])
			if set == nil {
				set = map[string]any{}
			}
			for _, f := range workspacesOf(sc) {
				set[f.DBName] = takenIn
				columns++
			}
			if err := seedRow(db, m, bob, &next, set); err != nil {
				t.Fatal(err)
			}
		}
		if got := naming(t, db, models, takenIn); len(got) != columns || columns == 0 {
			t.Fatalf("%d columns name a workspace, and rows name it in %v", columns, got)
		}

		merge := func(tx *gorm.DB) error {
			for _, a := range all {
				if a.Hooks.WorkspaceMerged == nil {
					continue
				}
				if err := a.Hooks.WorkspaceMerged(tx, bob, staying, takenIn); err != nil {
					return err
				}
			}
			return nil
		}
		// What is the deletion's to do for a workspace with nothing on it.
		remove := func(tx *gorm.DB) error {
			for _, a := range all {
				if f := a.Hooks.WorkspaceDeleting; f != nil {
					if err := f(tx, takenIn, bob, time.Now()); err != nil {
						return err
					}
				}
				if f := a.Hooks.WorkspaceDeleted; f != nil {
					if err := f(tx, takenIn); err != nil {
						return err
					}
				}
			}
			return nil
		}
		whole := func(t *testing.T, tx *gorm.DB, want map[string][]map[string]any) {
			t.Helper()
			if err := merge(tx); err != nil {
				t.Fatal(err)
			}
			if left := naming(t, tx, models, takenIn); len(left) != 0 {
				t.Errorf("still of the workspace that is gone: %v. Have its add-on's Hooks.WorkspaceMerged move them, or say in notWorkspaces what else the id names", left)
			}
			after := rowsOf(t, tx, models)
			if d := accountidtest.Diff(want, after); len(d) != 0 {
				t.Errorf("merged, these rows are not as they should be\n%s", strings.Join(d, "\n"))
			}
			if err := remove(tx); err != nil {
				t.Fatal(err)
			}
			if d := accountidtest.Diff(after, rowsOf(t, tx, models)); len(d) != 0 {
				t.Errorf("the deletion took what was merged\n%s", strings.Join(d, "\n"))
			}
		}
		undone := errors.New("undone")

		// Only one of the two has a row: it is the other's, and the same but for
		// that. Which organization a workspace belongs to is its own to keep.
		err := db.Transaction(func(tx *gorm.DB) error {
			want := rowsOf(t, tx, models)
			for _, m := range models {
				sc, err := accountid.Schema(tx, m)
				if err != nil {
					return err
				}
				for _, r := range want[sc.Table] {
					for _, f := range workspacesOf(sc) {
						r[f.DBName] = staying
					}
				}
			}
			want["addon_authz_relations"] = nil
			whole(t, tx, want)
			return undone
		})
		if !errors.Is(err, undone) {
			t.Fatal(err)
		}

		// Both have one and only one may be: that of the one that stays is kept.
		for _, m := range models {
			sc, err := accountid.Schema(db, m)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range workspacesOf(sc) {
				if len(accountid.UniqueWith(sc, f)) == 0 {
					continue
				}
				row := reflect.New(sc.ModelType)
				if err := db.First(row.Interface()).Error; err != nil {
					t.Fatal(err)
				}
				if err := f.Set(context.Background(), row.Elem(), staying); err != nil {
					t.Fatal(err)
				}
				if id := sc.LookUpField("id"); id != nil {
					next++
					if err := id.Set(context.Background(), row.Elem(), noAccount+next); err != nil {
						t.Fatal(err)
					}
				}
				if err := db.Create(row.Interface()).Error; err != nil {
					t.Fatalf("%s: %v", sc.Table, err)
				}
				twice = append(twice, sc.Table)
			}
		}
		if len(twice) < 4 {
			t.Errorf("only %q have one row a workspace", twice)
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			want := rowsOf(t, tx, models)
			for _, m := range models {
				sc, err := accountid.Schema(tx, m)
				if err != nil {
					return err
				}
				for _, f := range workspacesOf(sc) {
					if slices.Contains(twice, sc.Table) {
						want[sc.Table] = slices.DeleteFunc(want[sc.Table], func(r map[string]any) bool { return r[f.DBName] == takenIn })
						continue
					}
					for _, r := range want[sc.Table] {
						r[f.DBName] = staying
					}
				}
			}
			whole(t, tx, want)
			return undone
		})
		if !errors.Is(err, undone) {
			t.Fatal(err)
		}
	})
}
