// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

// tasksPath is that of the tasks in workspace.
func tasksPath(workspace int64) string { return "/workspaces/" + b62(workspace) + "/tasks" }

// statuses are those of all tasks, by title.
func (s *site) statuses() map[string]string {
	s.t.Helper()
	var rows []struct{ Title, Status string }
	must(s.t, s.DB().Table("tasks").Find(&rows).Error)
	out := map[string]string{}
	for _, r := range rows {
		out[r.Title] = r.Status
	}
	return out
}

// Whoever is removed, leaves or deletes their account has their schedules and
// waiting tasks on the founder's paused with that, or not at all when it
// fails. Everybody else's go on, and an admin starts the paused ones again.
func TestTheWorkOfWhoeverLeavesIsPaused(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.inviting(func(t *testing.T, s *site) {
			const founder, removed, leaver, deleted, admin, member = 7, 8, 9, 10, 11, 12
			names := map[int64]string{founder: "Fay", removed: "Rob", leaver: "Lea", deleted: "Del", admin: "Ann", member: "Mia"}
			for id, name := range names {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.AddWorkspace(700, founder, "Engine")
			for id := range names {
				if id != founder {
					s.join(900+id, id, founder, map[bool]int{true: 1, false: 2}[id == admin])
				}
			}
			// Not due while the test runs, whenever that is.
			nightly := fmt.Sprintf("0 %d * * *", (time.Now().UTC().Hour()+12)%24)
			makes := func(person int64, title, assignee, cron string) {
				t.Helper()
				s.want(person, founder, http.MethodPost, tasksPath(700), fmt.Sprintf(
					`{"task":{"createdBy":"human","title":"%s %s","assignee":"%s","cronSchedule":"%s"}}`, names[person], title, assignee, cron), http.StatusCreated, "")
			}
			want := map[string]string{}
			for id, name := range names {
				makes(id, "nightly", "agent", nightly)
				makes(id, "waiting", "agent", "")
				makes(id, "to do", "human", "")
				want[name+" nightly"], want[name+" waiting"], want[name+" to do"] = "cron", "notstarted", "notstarted"
			}
			are := func(when string) {
				t.Helper()
				if got := s.statuses(); !maps.Equal(got, want) {
					t.Errorf("%s: %v, want %v", when, got, want)
				}
			}
			are("before anybody left")
			s.want(admin, founder, http.MethodGet, membersPath(removed)+"/waiting", "", http.StatusOK, `{"waiting":2}`)
			s.want(leaver, founder, http.MethodGet, membersPath(leaver)+"/waiting", "", http.StatusOK, `{"waiting":2}`)
			s.want(member, founder, http.MethodGet, membersPath(leaver)+"/waiting", "", http.StatusForbidden, "notAdmin")

			for _, way := range []struct {
				who, by, on  int64
				path, body   string
				alreadyWaits string
			}{
				{removed, admin, founder, membersPath(removed), "", ""},
				{leaver, leaver, founder, membersPath(leaver), "", `"pausedWork":2,`},
				{deleted, deleted, deleted, "/account", `{"confirmation":"DELETE ALL MY DATA"}`, `"pausedWork":4,`},
			} {
				name := names[way.who]
				s.want(admin, founder, http.MethodGet, organizationPath, "", http.StatusOK, way.alreadyWaits)
				// Their invitations go last, after the server paused the work.
				s.FailDB(func(op string, tx *gorm.DB) error {
					if tx.Statement.Table == "addon_authn_invitations" && op == "delete" {
						return errors.New("database unavailable")
					}
					return nil
				})
				s.want(way.by, way.on, http.MethodDelete, way.path, way.body, http.StatusInternalServerError, "")
				s.FailDB(nil)
				are(name + " could not go")
				s.want(way.who, founder, http.MethodGet, "/workspaces", "", http.StatusOK, "Engine")

				s.want(way.by, way.on, http.MethodDelete, way.path, way.body, http.StatusNoContent, "")
				want[name+" nightly"], want[name+" waiting"] = "paused", "paused"
				are(name + " went")
			}

			// Somebody else's own organization ends, not their work on this one.
			s.want(member, member, http.MethodDelete, organizationPath, named("Personal"), http.StatusNoContent, "")
			are("a member deleted their own organization")

			// For its admins to start again, whoever's account it is.
			s.want(founder, founder, http.MethodGet, organizationPath, "", http.StatusOK, `"pausedWork":6,"pausedWorkUrl":"/tasks/paused"`)
			if body := s.want(member, founder, http.MethodGet, organizationPath, "", http.StatusOK, `"name":"Fay"`); strings.Contains(body, "paused") {
				t.Errorf("a member is told of the paused work: %s", body)
			}
			s.want(member, founder, http.MethodGet, "/account/paused-tasks", "", http.StatusForbidden, "")
			s.want(member, founder, http.MethodPost, "/account/paused-tasks/start", `{"all":true}`, http.StatusForbidden, "")
			are("a member may not start them")

			// Back again, what they make goes on; what was paused waits.
			s.name(founder)
			id, _ := s.invite(founder, founder, "rob@example.com", "member")
			s.want(removed, removed, http.MethodPost, "/organization-invitations/"+id+"/accept", "", http.StatusOK, "")
			makes(removed, "again", "agent", nightly)
			want["Rob again"] = "cron"
			are("Rob is back")

			s.want(admin, founder, http.MethodPost, "/account/paused-tasks/start", `{"all":true}`, http.StatusOK, "")
			for _, name := range []string{"Rob", "Lea", "Del"} {
				want[name+" nightly"], want[name+" waiting"] = "cron", "notstarted"
			}
			are("an admin started them")
		})
	})
}
