// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// works subscribes somebody new and has them keep work of every common kind.
func works(t *testing.T, s *servertest.Server, pretend *stripetest.Stripe, id int64, name string) {
	t.Helper()
	calls := func(method, path, body string) string {
		t.Helper()
		status, answer := s.Call(id, method, path, body)
		if status >= 300 {
			t.Fatalf("%s: %s %s: %d %s", name, method, path, status, answer)
		}
		return answer
	}
	s.AddUser(id, name)
	calls("GET", "/organization", "")
	calls("POST", "/billing/checkout", order(1, trialOnSale(t, s)))
	pages := pretend.Checkouts()
	pretend.Pay(pages[len(pages)-1].ID)
	calls("POST", "/billing/refresh", "")
	s.AddWorkspace(id+1000, id, name+"'s work")
	if made, refused := s.Agent(id, id+1000).Tool("task", "create", map[string]any{"title": name + "'s task", "body": "work"}); refused {
		t.Fatal(made)
	}
	// Then it ends, long ago, and they were told twice.
	held := pretend.Held(pages[len(pages)-1].Customer)[0]
	held.Status, held.Ended = "canceled", time.Now().Add(-20*24*time.Hour).Unix()
	pretend.Hold(pages[len(pages)-1].Customer, held)
	calls("POST", "/billing/refresh", "")
	// This server sees to it at once, and with no email for a day not again.
	for until := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var n int64
		must(t, s.DB().Raw("SELECT COUNT(*) FROM addon_stripe_subscriptions WHERE ended_at IS NOT NULL AND canceled_notice_at < ?", time.Now().Add(23*time.Hour).Unix()).Scan(&n).Error)
		if n == 0 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("nobody sees to it")
		}
	}
}

// rows are all the server keeps, but for what names one of ids: of them it is
// how much there is.
func rows(t *testing.T, s *servertest.Server, ids ...string) (others []string, of map[string]int) {
	t.Helper()
	tables, err := s.DB().Migrator().GetTables()
	must(t, err)
	of = map[string]int{}
	for _, table := range tables {
		var all []map[string]any
		must(t, s.DB().Table(table).Find(&all).Error)
		for _, row := range all {
			if slices.ContainsFunc(ids, func(id string) bool {
				for _, v := range row {
					if p, ok := v.(*any); ok {
						v = *p
					}
					if strings.Contains(fmt.Sprint(v), id) {
						return true
					}
				}
				return false
			}) {
				of[table]++
				continue
			}
			for column, v := range row {
				if p, ok := v.(*any); ok {
					row[column] = *p
				}
			}
			others = append(others, fmt.Sprintf("%s %v", table, row))
		}
	}
	slices.Sort(others)
	return others, of
}

// The data of whoever was told twice is deleted on the day, by one of two
// servers, and only where the environment says so. They stay signed in, and
// somebody else's is the same, row for row.
func TestDataIsDeletedAfterTheDays(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, true, stripetest.Key, pretend)
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		works(t, s, pretend, bob, "Bob")
		works(t, s, pretend, eve, "Eve")
		var of int64
		must(t, s.DB().Raw("SELECT organization_id FROM addon_authn_members WHERE id = user_id AND user_id = ?", bob).Scan(&of).Error)
		// The pages they paid on are long over.
		must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET payable_until = ? WHERE payable_until IS NOT NULL", time.Now().UTC().Add(-20*24*time.Hour)).Error)
		// Only Bob's day has come.
		due := func() {
			t.Helper()
			must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET canceled_told = 3, canceled_ended_at = ended_at, canceled_deletes_at = ?, canceled_notice_at = ?, canceled_would_delete_at = NULL WHERE organization_id = ?", time.Now().UTC().Add(-time.Hour), 1, of).Error)
			must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET canceled_told = 3, canceled_ended_at = ended_at, canceled_deletes_at = ?, canceled_notice_at = ? WHERE organization_id <> ? AND ended_at IS NOT NULL", time.Now().UTC().Add(48*time.Hour), time.Now().Add(48*time.Hour).Unix(), of).Error)
		}
		mine := []string{fmt.Sprint(bob), monoflake.ID(bob).String(), fmt.Sprint(of), "Bob"}
		var status []int
		is := func() int {
			must(t, s.DB().Raw("SELECT canceled_told FROM addon_stripe_subscriptions WHERE organization_id = ?", of).Scan(&status).Error)
			return status[0]
		}
		// The first server, which deletes nothing and has no email, claims
		// nothing from here on: a look it has yet to take would put Bob off
		// for a day.
		s.FailDB(func(op string, tx *gorm.DB) error {
			if op == "update" && tx.Statement.Table == "addon_stripe_subscriptions" {
				return errors.New("this server looks no more")
			}
			return nil
		})
		due()
		before, had := rows(t, s, mine...)
		if had["tasks"] != 1 || had["workspaces"] == 0 || !slices.ContainsFunc(before, func(r string) bool { return strings.HasPrefix(r, "tasks ") && strings.Contains(r, "Eve's task") }) {
			t.Fatalf("Bob has %v; others %v", had, before)
		}

		// Without email nothing is deleted. None is due here.
		config["smtp"] = "enabled: true\nhost: 127.0.0.1\nport: 1\nusername: u\npassword: p\n"
		deletes = "true"
		t.Cleanup(func() { deletes = "" })
		one, two := start(t, config, true, stripetest.Key, pretend), start(t, config, true, stripetest.Key, pretend)
		for until := time.Now().Add(30 * time.Second); is() != 4; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatalf("it is not deleted: %d", status[0])
			}
		}
		lines := 0
		for _, server := range []*servertest.Server{one, two} {
			for _, line := range server.Log() {
				if line["action"] == "billing.data.delete" {
					lines++
				}
			}
		}
		after, has := rows(t, one, mine...)
		if has["tasks"] != 0 || has["workspaces"] != 0 || has["addon_authn_users"] != had["addon_authn_users"] || has["addon_authn_members"] != had["addon_authn_members"] || has["addon_stripe_consents"] != 1 {
			t.Errorf("Bob had %v, and has %v", had, has)
		}
		kept := func(r string) bool {
			// What each start of a server writes, and what it writes a little
			// later than it happens: telemetry_aggregations is which of its
			// jobs a server has claimed, that nobody's data is in.
			for _, table := range []string{"telemetries ", "telemetry_aggregations ", "_app_configurations ", "addon_stripe_plans ", "cluster_", "addon_migrations "} {
				if strings.HasPrefix(r, table) {
					return true
				}
			}
			return false
		}
		before, after = slices.DeleteFunc(before, kept), slices.DeleteFunc(after, kept)
		for _, r := range before {
			if !slices.Contains(after, r) {
				t.Errorf("gone: %s", r)
			}
		}
		for _, r := range after {
			if !slices.Contains(before, r) {
				t.Errorf("new: %s", r)
			}
		}
		if status, body := one.Call(bob, "GET", "/billing", ""); status != 200 || !strings.Contains(body, `"deletedAt":"`) || strings.Contains(body, `"deletesAt"`) {
			t.Errorf("Bob's Billing page: %d %s", status, body)
		}
		if status, body := one.Call(bob, "GET", "/workspaces", ""); status != 403 || strings.Contains(body, "nothing is deleted") {
			t.Errorf("Bob is told: %d %s", status, body)
		}
		if lines > 1 {
			t.Errorf("%d servers deleted it", lines)
		}
	})
}

// teaming has the servers of a test run teamsRoutes too, which stands in for
// Teams, that runs with a license alone: routes with the names of its own.
var teaming bool

var teamsRoutes = addon.AddOn{Name: "teamroutes", Block: "teamroutes", Defaults: []byte("enabled: false\n"), Build: func(addon.Host) (addon.Parts, error) {
	ok := func(c fiber.Ctx) error { return c.JSON(map[string]string{"name": "Engines"}) }
	return addon.Parts{Routes: func(r fiber.Router) {
		r.Get("/teams", ok).Name("team:list")
		r.Post("/teams", ok).Name("team:create")
		r.Get("/teams/:id", ok).Name("team:read")
	}}, nil
}}

// After the end of Free the data goes on the day that an admin set, whatever the
// environment says, once they were told twice. Until then, without a plan, they
// can take their team along. An organization that is exempt keeps everything.
func TestDataIsDeletedAfterFree(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	teaming = true
	t.Cleanup(func() { stripeURL, teaming = "", false })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		config["smtp"] = "enabled: true\nhost: 127.0.0.1\nport: 1\nusername: u\npassword: p\n"
		s := start(t, config, true, stripetest.Key, pretend)
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		calls := func(id int64, method, path, body string, want int) string {
			t.Helper()
			status, answer := s.Call(id, method, path, body)
			if status != want {
				t.Fatalf("%d: %s %s: %d %s", id, method, path, status, answer)
			}
			return answer
		}
		of := map[int64]int64{}
		for id, name := range map[int64]string{bob: "Bob", eve: "Eve"} {
			s.AddUser(id, name)
			calls(id, "GET", "/organization", "", 200)
			var organization int64
			must(t, s.DB().Raw("SELECT organization_id FROM addon_authn_members WHERE id = user_id AND user_id = ?", id).Scan(&organization).Error)
			of[id] = organization
			must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = 2, plan_id = 1, free_kept = ? WHERE organization_id = ?", id == eve, organization).Error)
			calls(id, "POST", "/billing/refresh", "", 200)
			s.AddWorkspace(id+1000, id, name+"'s work")
			if made, refused := s.Agent(id, id+1000).Tool("task", "create", map[string]any{"title": name + "'s task", "body": "work"}); refused {
				t.Fatal(made)
			}
		}
		// Free is over for Bob, and his day is in two days.
		ends := func(when time.Time) {
			t.Helper()
			now := time.Now().UTC()
			must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = 8, ended_at = ?, canceled_ended_at = ?, free_deletes_at = ?, canceled_told = 3, canceled_deletes_at = ?, canceled_notice_at = ? WHERE organization_id = ?", now.Add(-20*24*time.Hour).Truncate(time.Second), now.Add(-20*24*time.Hour).Truncate(time.Second), when, when, max(when.Unix(), 1), of[bob]).Error)
		}
		ends(time.Now().UTC().Add(48 * time.Hour))
		calls(bob, "POST", "/billing/refresh", "", 200)
		if body := calls(bob, "GET", "/billing", "", 200); !strings.Contains(body, `"closed":true`) || !strings.Contains(body, `"deletesAt":"`) {
			t.Errorf("Bob's Billing page: %s", body)
		}
		for until := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			if status, _ := s.Call(bob, "GET", "/workspaces", ""); status == 403 {
				break
			}
			if time.Now().After(until) {
				t.Fatal("Bob is not closed")
			}
		}
		if body := calls(bob, "GET", "/teams", "", 200); !strings.Contains(body, "Engines") {
			t.Errorf("Bob's teams: %s", body)
		}
		// The export of a kind of data: this server has none of teams.
		if status, body := s.Call(bob, "GET", "/data/team/export?of=1", ""); status == 403 {
			t.Errorf("Bob cannot export a team: %s", body)
		}
		// Only that: neither the team itself nor another one.
		calls(bob, "GET", "/teams/1", "", 403)
		calls(bob, "POST", "/teams", `{"name":"Another"}`, 403)

		had := func(id int64) (n int) {
			t.Helper()
			must(t, s.DB().Raw("SELECT COUNT(*) FROM workspaces WHERE user_id = ?", id).Scan(&n).Error)
			return n
		}
		if had(bob) == 0 {
			t.Fatal("Bob has no workspace")
		}
		ends(time.Now().UTC().Add(-time.Hour))
		start(t, config, true, stripetest.Key, pretend)
		for until := time.Now().Add(30 * time.Second); had(bob) != 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("it is not deleted")
			}
		}
		if had(eve) == 0 {
			t.Error("Eve is exempt, and has nothing")
		}
		if body := calls(bob, "GET", "/billing", "", 200); !strings.Contains(body, `"deletedAt":"`) || strings.Contains(body, `"deletesAt"`) {
			t.Errorf("Bob's Billing page after it: %s", body)
		}
	})
}
