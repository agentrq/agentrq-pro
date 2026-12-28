// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limits

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// rows are all rows of all tables of the server's, each as a text.
func rows(t *testing.T, s *servertest.Server) map[string][]string {
	t.Helper()
	tables, err := s.DB().Migrator().GetTables()
	must(t, err)
	out := map[string][]string{}
	for _, table := range tables {
		var all []map[string]any
		must(t, s.DB().Table(table).Find(&all).Error)
		for _, row := range all {
			out[table] = append(out[table], fmt.Sprint(row))
		}
	}
	return out
}

// looked waits until a server has looked at the job after since.
func looked(t *testing.T, s *servertest.Server, since int64) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var n int64
		must(t, s.DB().Model(&model.Job{}).Where("name = 'data' AND seen_at > ?", since).Count(&n).Error)
		if n == 1 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("nobody looks at the job")
		}
	}
}

// Once a number of days is a day old, the finished tasks that nobody touched
// for longer go, each organization's, with their messages. Every other row of
// every other table stays as it is. Until a number is set, nothing goes.
func TestOnlyOldFinishedTasksGo(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		goes, before := map[string]int64{}, map[string][]string{}
		t.Run("not set", func(t *testing.T) {
			s := start(t, config, true)
			s.AddUser(ada, "Ada")
			s.AddUser(bob, "Bob")
			const adas, bobs = int64(9001), int64(9002)
			s.AddWorkspace(adas, ada, "Ada's")
			s.AddWorkspace(bobs, bob, "Bob's")
			// Their organizations are made before their first request is answered.
			for _, user := range []int64{ada, bob} {
				if status, body := s.Call(user, "POST", "/pano", `{"title":"Notes","markdown":"Kept."}`); status != http.StatusCreated && status != http.StatusOK {
					t.Fatalf("no doc: %d %s", status, body)
				}
			}
			h, now := s.Host("limits"), time.Now()
			for _, m := range []struct {
				name            string
				user, workspace int64
				status          string
				days            int
				goes            bool
			}{
				{"Ada's completed", ada, adas, "completed", 40, true}, {"Ada's rejected", ada, adas, "rejected", 31, true}, {"Bob's completed", bob, bobs, "completed", 400, true},
				{"a newer one", ada, adas, "completed", 29, false}, {"an open one", ada, adas, "notstarted", 400, false}, {"an ongoing one", bob, bobs, "ongoing", 400, false}, {"a blocked one", bob, bobs, "blocked", 400, false},
			} {
				task, err := h.CreateTask(t.Context(), addon.NewTask{UserID: m.user, WorkspaceID: m.workspace, Title: m.name, Assignee: "human"}, nil)
				must(t, err)
				at := now.Add(-time.Duration(m.days) * 24 * time.Hour)
				must(t, s.DB().Table("messages").Create(map[string]any{"id": task.ID + 1, "task_id": task.ID, "user_id": m.user, "sender": "human", "text": "About " + m.name, "created_at": at}).Error,
					s.DB().Exec("UPDATE tasks SET status = ?, updated_at = ? WHERE id = ?", m.status, at, task.ID).Error)
				if m.goes {
					goes[m.name] = task.ID
				}
			}
			for days, want := range map[string]string{"30": `{"shorter":true,"days":30,"tasks":3,"all":true}`, "35": `{"shorter":true,"days":35,"tasks":2,"all":true}`, "1000": `{"shorter":true,"days":1000,"tasks":0,"all":true}`} {
				if status, body := s.CallAdmin("GET", "/addons/limits/defaults/data/preview?value="+days, ""); status != http.StatusOK || body != want {
					t.Errorf("%s days would delete %d %s, want %s", days, status, body, want)
				}
			}
			looked(t, s, 0)
			var done int64
			must(t, s.DB().Model(&model.Job{}).Where("next_at > 0 OR run <> 0").Count(&done).Error)
			if done > 0 {
				t.Error("the job ran without a number")
			}
			before = rows(t, s)
			// As if an admin had set it a week ago, and no server had looked
			// since, as with the add-on off.
			week := now.Add(-7 * 24 * time.Hour)
			must(t, s.DB().Model(&model.Job{}).Where("name = 'data'").UpdateColumn("seen_at", week.Unix()).Error,
				s.DB().Create(&model.Limit{ID: 1, CreatedAt: week, UpdatedAt: week, Kind: "data", Value: 30}).Error)
		})
		// The number counts as set now, and nothing goes.
		t.Run("back after a week", func(t *testing.T) {
			s := start(t, config, true)
			looked(t, s, time.Now().Add(-time.Hour).Unix())
			var row model.Limit
			must(t, s.DB().Where("kind = 'data'").Take(&row).Error)
			var left int64
			must(t, s.DB().Table("tasks").Count(&left).Error)
			if time.Since(row.UpdatedAt) > time.Hour || left != int64(len(before["tasks"])) {
				t.Errorf("set %s, %d tasks left of %d", row.UpdatedAt, left, len(before["tasks"]))
			}
			// A day later, with a server up all along.
			must(t, s.DB().Model(&model.Limit{}).Where("kind = 'data'").UpdateColumn("updated_at", time.Now().Add(-48*time.Hour)).Error)
		})
		t.Run("set", func(t *testing.T) {
			s := start(t, config, true)
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				var done int64
				must(t, s.DB().Model(&model.Job{}).Where("name = 'data' AND next_at > ?", time.Now().Unix()).Count(&done).Error)
				if done == 1 {
					break
				}
				if time.Now().After(end) {
					t.Fatal("the job is not done")
				}
			}
			after := rows(t, s)
			gone := map[string]int{}
			// The job's own row says when it was looked at and done.
			delete(before, "addon_limits_jobs")
			for table, all := range before {
				for _, row := range all {
					if slices.Contains(after[table], row) {
						continue
					}
					gone[table]++
					named := false
					for _, id := range goes {
						named = named || strings.Contains(row, fmt.Sprint(id))
					}
					if !named {
						t.Errorf("%s lost or changed %s", table, row)
					}
				}
			}
			if gone["tasks"] != 3 || gone["messages"] < 3 {
				t.Errorf("rows gone: %v, want the 3 tasks and their messages", gone)
			}
			if len(after["tasks"]) != len(before["tasks"])-3 {
				t.Errorf("%d tasks are left of %d", len(after["tasks"]), len(before["tasks"]))
			}
		})
	})
}
