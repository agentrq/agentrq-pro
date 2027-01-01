// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/authn/authntest"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits"
	"github.com/agentrq/agentrq-pro/projects"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// impact is what the server answers about a plan's limits before they are saved.
type impact struct {
	Organizations int64            `json:"organizations"`
	Over          map[string]int64 `json:"over"`
	All           bool             `json:"all"`
}

// oneByOne is the same answer by asking about each account by itself, as the
// server does for who takes a place.
func oneByOne(t *testing.T, tx *gorm.DB, accounts []int64, plan int16, values map[string]int64) impact {
	t.Helper()
	on, beyond, over := map[int64]bool{}, map[int64]int64{}, map[string]map[int64]bool{}
	for _, account := range accounts {
		has, err := limit.PlanOf(tx, account)
		must(t, err)
		var organizations []int64
		must(t, tx.Table("(?) AS m", authn.Memberships(tx)).Where("m.id = ?", account).Pluck("m.organization_id", &organizations).Error)
		if has.ID != plan || len(organizations) == 0 {
			continue
		}
		organization := organizations[0]
		on[organization] = true
		for key, most := range values {
			n, err := limit.Count(tx, key, account)
			must(t, err)
			if key == limit.Agents {
				if most == 0 {
					continue // the system's, which has no limit here
				}
				most *= max(has.Times, 1)
			}
			more := n - most
			if key == limit.Agents && more > 0 {
				beyond[organization] += more
				more = beyond[organization] - has.Extra
			}
			if more > 0 {
				if over[key] == nil {
					over[key] = map[int64]bool{}
				}
				over[key][organization] = true
			}
		}
	}
	out := impact{Organizations: int64(len(on)), Over: map[string]int64{}, All: true}
	for key, of := range over {
		out.Over[key] = int64(len(of))
	}
	return out
}

// What a plan's new limits would mean is counted for a page of accounts at a
// time: with the numbers that each account by itself gives, over more than one
// page and wherever an organization stands.
func TestTheImpactOfAPageIsThatOfEachAccount(t *testing.T) {
	const people, organizations, root = 450, 300, addon.RootAccountID
	// No other test here has the Limits add-on on.
	t.Cleanup(func() { limit.Keep(nil); limit.HaveValues(nil) })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		tested := AddOn
		tested.Build = func(h addon.Host) (addon.Parts, error) {
			t.Setenv(accountEnv, stripetest.Account)
			t.Setenv(keyEnv, stripetest.Key)
			t.Setenv(webhookSecretEnv, stripetest.Secret)
			return AddOn.Build(h)
		}
		// Teams and Projects have no license here, and count all the same.
		config = maps.Clone(config)
		for _, name := range []string{"stripe", "limits", "teams", "projects"} {
			config[name] = "enabled: true"
		}
		s := servertest.Start(t, servertest.Options{AddOns: append(accountidtest.SigningIn(authntest.AddOn(t, time.Time{}), tested), limits.AddOn, teams.AddOn, projects.AddOn), Config: config})
		db, now, r := s.DB(), time.Now().UTC(), rand.New(rand.NewPCG(1, 2))
		add := func(tx *gorm.DB, table string, rows ...map[string]any) {
			t.Helper()
			for _, row := range rows {
				row["created_at"] = now
				must(t, tx.Table(table).Create(row).Error)
			}
		}
		id := int64(1_000_000)
		next := func() int64 { id++; return id }
		accounts := []int64{root}
		must(t, db.Transaction(func(tx *gorm.DB) error {
			must(t, tx.Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error, tx.Exec("DELETE FROM addon_authn_members WHERE id = ?", root).Error)
			for i := range int64(organizations) {
				add(tx, "addon_authn_organizations", map[string]any{"id": 10_000 + i, "updated_at": now, "name": "o", "plan": 0})
				status := model.Status(1 + i%int64(model.StatusLast))
				if i%3 == 0 {
					status = model.StatusActive
				}
				row := model.Subscription{OrganizationID: 10_000 + i, CreatedAt: now, UpdatedAt: now, SyncedAt: &now, StripeAccount: stripetest.Account, Status: status,
					Seats: 1 + r.Int64N(3), ExtraAgents: r.Int64N(4), UnknownPrice: i%23 == 0, Reopened: i%17 == 0}
				switch status {
				case model.StatusTrial, model.StatusActive, model.StatusPastDue, model.StatusUnpaid, model.StatusEnded:
					row.PlanID = 2
				case model.StatusFree, model.StatusFreeEnded:
					row.PlanID = 1
				}
				if i%29 != 0 { // and some that nobody has decided on
					must(t, tx.Create(&row).Error)
				}
			}
			for i := range int64(people) {
				// The later accounts are second people in the first
				// organizations, a page or more after them.
				account, organization, role := 50_000+i, 10_000+i%organizations, 1+i/organizations
				if i == 0 {
					account = root
				} else {
					accounts = append(accounts, account)
				}
				person := account // as a founder's is
				if i >= organizations {
					person += 1_000_000
				}
				if i%19 == 5 {
					add(tx, "addon_authn_frozen", map[string]any{"id": account, "organization_id": organization, "user_id": person})
				} else {
					add(tx, "addon_authn_members", map[string]any{"id": account, "organization_id": organization, "user_id": person, "role": role})
				}
				for range r.IntN(7) {
					add(tx, "sessions", map[string]any{"id": next(), "updated_at": now, "user_id": account, "machine_id": 1, "workspace_id": 1,
						"kind": []string{"claude-code", "claude-code", "acp-login"}[r.IntN(3)], "status": []string{"starting", "running", "exited"}[r.IntN(3)]})
				}
				for range r.IntN(4) {
					n := next()
					add(tx, "machines", map[string]any{"id": n, "updated_at": now, "user_id": account, "name": "m", "token_hash": fmt.Sprint(n)})
				}
				for _, team := range r.Perm(40)[:r.IntN(4)] {
					add(tx, "addon_teams_members", map[string]any{"id": next(), "updated_at": now, "team_id": 1 + team, "user_id": account})
				}
			}
			for range 90 {
				add(tx, "addon_projects_projects", map[string]any{"id": next(), "updated_at": now, "team_id": 1 + r.IntN(40), "name": "p", "name_key": "p", "status": r.IntN(6)})
			}
			return nil
		}))

		tx := s.Host("limits").DB(t.Context())
		plans, err := limit.PlansOf(tx, accounts)
		must(t, err)
		seen := map[int16]int{}
		for _, account := range accounts {
			if want, err := limit.PlanOf(tx, account); err != nil || !reflect.DeepEqual(plans[account], want) {
				t.Errorf("%d has the plan %+v, want %+v, %v", account, plans[account], want, err)
			}
			seen[plans[account].ID]++
		}
		if len(seen) != 3 {
			t.Errorf("the plans are %v, want some of each and some without", seen)
		}
		keys := []string{"agents", "machines", "teams", "projects"}
		for _, key := range keys {
			each, err := limit.CountEach(tx, key, accounts)
			must(t, err)
			var all int64
			for _, account := range accounts {
				n, err := limit.Count(tx, key, account)
				if err != nil || each[account] != n {
					t.Errorf("%d has %d %s, want %d, %v", account, each[account], key, n, err)
				}
				all += n
			}
			if all == 0 {
				t.Errorf("there are no %s to count", key)
			}
		}
		slices.Sort(accounts)
		for _, plan := range []int16{1, 2} {
			for most := range int64(4) {
				values, query := map[string]int64{}, url.Values{}
				for _, key := range keys {
					values[key] = most
					query.Set(key, fmt.Sprint(most))
				}
				if plan == 1 { // whose agents are the system's
					delete(values, limit.Agents)
					query.Del(limit.Agents)
				}
				var got impact
				status, body := s.CallAdmin(http.MethodGet, fmt.Sprintf("/addons/limits/plans/%d/impact?%s", plan, query.Encode()), "")
				if want := oneByOne(t, tx, accounts, plan, values); status != http.StatusOK || json.Unmarshal([]byte(body), &got) != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("plan %d at %d: %d %s, want %+v", plan, most, status, body, want)
				} else if got.Organizations == 0 || most == 1 && len(got.Over) != len(values) {
					t.Errorf("plan %d at %d: %s compares nothing", plan, most, body)
				}
			}
		}
	})
}
