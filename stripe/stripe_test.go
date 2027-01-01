// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/authntest"
	"github.com/agentrq/agentrq-pro/authz"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// These tests ask the released server (addon/servertest), with the sign-in
// add-on and this one.

const ada, bob, eve, dan = int64(482467435371298817), int64(482467435371298818), int64(482467435371298819), int64(482467435371298820)

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// deletes is what the environment of the next server says of deleting.
var deletes string

// following is what the next server's block says of following up, one setting a
// line.
var following string

// pretended are other hosts that the next server reaches, each by its name.
var pretended map[string]http.Handler

// authorizing has the next server ask the permissions add-on too.
var authorizing bool

// start starts the server on config, which stays the same database for the
// next, with the add-on on or not, and with key as Stripe's.
func start(t *testing.T, config map[string]string, on bool, key string, pretend ...*stripetest.Stripe) *servertest.Server {
	t.Helper()
	hosts := maps.Clone(pretended)
	if hosts == nil {
		hosts = map[string]http.Handler{}
	}
	for _, p := range pretend {
		hosts[strings.TrimPrefix(p.URL, "http://")] = p
	}
	codes := os.Getenv(codesEnv)
	tested := AddOn
	tested.Build = func(h addon.Host) (addon.Parts, error) {
		// Here, as the test's server starts with none of the server's own
		// environment.
		t.Setenv(accountEnv, stripetest.Account)
		t.Setenv(keyEnv, key)
		t.Setenv(webhookSecretEnv, stripetest.Secret)
		t.Setenv(deletesEnv, deletes)
		t.Setenv(codesEnv, codes)
		return AddOn.Build(h)
	}
	config = maps.Clone(config)
	config["stripe"] = fmt.Sprintf("enabled: %v\n%s", on, following)
	addOns := accountidtest.SigningIn(authntest.AddOn(t, time.Time{}), tested)
	if teaming {
		addOns, config["teamroutes"] = append(addOns, teamsRoutes), "enabled: true"
	}
	if authorizing {
		addOns, config["authz"] = append(addOns, authz.AddOn), "enabled: true"
	}
	s := servertest.Start(t, servertest.Options{AddOns: addOns, Config: config, Hosts: hosts})
	// The server keeps the first config it is given; the next start has its own.
	must(t, s.DB().Exec("DELETE FROM _app_configurations WHERE config_key IN ('stripe', 'smtp')").Error)
	return s
}

// statuses are where the organizations of people stand, by the account; one
// with no row is not among them.
func statuses(t *testing.T, s *servertest.Server) map[int64]model.Status {
	t.Helper()
	var rows []struct {
		UserID int64
		Status model.Status
	}
	must(t, s.DB().Table("addon_stripe_subscriptions AS s").Select([]string{"m.user_id", "s.status"}).
		Joins("JOIN addon_authn_members AS m ON m.organization_id = s.organization_id").Scan(&rows).Error)
	out := map[int64]model.Status{}
	for _, r := range rows {
		out[r.UserID] = r.Status
	}
	return out
}

// comes signs somebody up and asks for their organization, as the app does.
func comes(t *testing.T, s *servertest.Server, id int64, name string) {
	t.Helper()
	s.AddUser(id, name)
	// What its plan is only this add-on knows, on the Billing page. Without it
	// the server's license is what everybody works on.
	plan := `"plan":"licensed"`
	if limit.HasPlans() {
		plan = `"plan":"unknown"`
	}
	if status, body := s.Call(id, "GET", "/organization", ""); status != 200 || !strings.Contains(body, plan) {
		t.Fatalf("%s: %d %s", name, status, body)
	}
}

// Who comes while the add-on is on has no plan. Who was there before, or came
// while it was off, has no row: they are an admin's to decide on, and open.
func TestWhoHasARow(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		wants := func(s *servertest.Server, want map[int64]model.Status) {
			t.Helper()
			got := statuses(t, s)
			for id, status := range want {
				if got[id] != status {
					t.Errorf("%d stands at %d, want %d", id, got[id], status)
				}
			}
		}
		// As the Limits add-on asks, in a process that has just started.
		away := func(s *servertest.Server, want bool) {
			t.Helper()
			if got, err := limit.PlansAway(s.DB()); err != nil || got != want {
				t.Errorf("the plans are away: %v, %v, want %v", got, err, want)
			}
		}
		t.Run("off", func(t *testing.T) {
			limit.HavePlans(nil)
			s := start(t, config, false, stripetest.Key)
			comes(t, s, ada, "Ada")
			away(s, false)
			wants(s, map[int64]model.Status{ada: 0})
		})
		t.Run("on without a key", func(t *testing.T) {
			s := start(t, config, true, "")
			comes(t, s, bob, "Bob")
			wants(s, map[int64]model.Status{ada: 0, bob: 0})
		})
		t.Run("on", func(t *testing.T) {
			s := start(t, config, true, stripetest.Key)
			comes(t, s, eve, "Eve")
			away(s, false)
			wants(s, map[int64]model.Status{ada: 0, bob: 0, eve: model.StatusNone})
			var plans []string
			if must(t, s.DB().Table("addon_stripe_plans").Order("id").Pluck("name", &plans).Error); !slices.Equal(plans, []string{"Free", "Pro"}) {
				t.Errorf("plans %v", plans)
			}
		})
		t.Run("off again", func(t *testing.T) {
			limit.HavePlans(nil)
			s := start(t, config, false, stripetest.Key)
			comes(t, s, dan, "Dan")
			away(s, true)
			wants(s, map[int64]model.Status{ada: 0, eve: model.StatusNone, dan: 0})
		})
		// Their row goes with them, also while the add-on is off.
		t.Run("deleted", func(t *testing.T) {
			s := start(t, config, false, "")
			if status, body := s.Call(eve, "DELETE", "/account", `{"confirmation":"DELETE ALL MY DATA"}`); status != 204 {
				t.Fatalf("%d %s", status, body)
			}
			// The server deletes the rest behind its answer.
			for i, n := 0, int64(1); n > 0; i++ {
				if must(t, s.DB().Table("addon_stripe_subscriptions").Count(&n).Error); i > 500 {
					t.Fatalf("%d rows are left", n)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
		t.Run("on again", func(t *testing.T) {
			s := start(t, config, true, stripetest.Key)
			wants(s, map[int64]model.Status{ada: 0, eve: 0, dan: 0})
		})
	})
}

// An admin puts Pro on sale: it is made in Stripe once, and stays so when the
// server starts again.
func TestPlansOfAnAdmin(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		had := len(pretend.Prices())
		read := func(s *servertest.Server) map[string]any {
			t.Helper()
			var got struct{ Plans []map[string]any }
			status, body := s.CallAdmin("GET", "/addons/stripe/plans", "")
			if must(t, json.Unmarshal([]byte(body), &got)); status != 200 || len(got.Plans) != 2 {
				t.Fatalf("%d %s", status, body)
			}
			return got.Plans[1]
		}
		s := start(t, config, true, stripetest.Key, pretend)
		s.AddUser(ada, "Ada")
		if status, body := s.Call(ada, "GET", "/addons/stripe/plans", ""); status == 200 {
			t.Errorf("who is no admin reads them: %s", body)
		}
		pro := read(s)
		if pro["state"] != "draft" || pro["seatMonth"] != 2000.0 {
			t.Errorf("the first Pro is %v", pro)
		}
		pro["state"], pro["warned"] = "onSale", 1
		body, err := json.Marshal(pro)
		must(t, err)
		if status, got := s.CallAdmin("PUT", "/addons/stripe/plans/2", string(body)); status != 200 {
			t.Fatalf("%d %s", status, got)
		}
		// Read before the last save.
		if status, got := s.CallAdmin("PUT", "/addons/stripe/plans/2", string(body)); status != 409 {
			t.Errorf("an older one: %d %s", status, got)
		}
		s = start(t, config, true, stripetest.Key, pretend)
		pro = read(s)
		if pro["state"] != "onSale" {
			t.Errorf("after a restart: %v", pro)
		}
		body, err = json.Marshal(pro)
		must(t, err)
		if status, got := s.CallAdmin("PUT", "/addons/stripe/plans/2", string(body)); status != 200 {
			t.Errorf("%d %s", status, got)
		}
		if n := len(pretend.Prices()) - had; n != 4 {
			t.Errorf("%d prices were made", n)
		}
	})
}

// Ada subscribes, and her account is deleted: she sees where she stands at each
// step, and nobody goes on paying.
func TestSubscribing(t *testing.T) {
	t.Setenv(codesEnv, "true")
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		had := len(pretend.Checkouts())
		s := start(t, config, true, stripetest.Key, pretend)
		comes(t, s, ada, "Ada")
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		call := func(method, path, body string) (int, map[string]any) {
			t.Helper()
			status, answer := s.Call(ada, method, path, body)
			var got map[string]any
			must(t, json.Unmarshal([]byte(answer), &got))
			return status, got
		}
		if status, b := call("GET", "/billing", ""); status != 200 || b["status"] != "none" || len(b["offers"].([]any)) != 1 {
			t.Fatalf("%d %v", status, b)
		}
		// Its prices are not in Stripe yet: they are made now.
		status, page := call("POST", "/billing/checkout", order(1, 14))
		if status != 200 || !strings.HasPrefix(page["url"].(string), "https://checkout.example/") {
			t.Fatalf("%d %v", status, page)
		}
		made := pretend.Checkouts()[had:]
		var mine int64
		must(t, s.DB().Table("addon_authn_members").Where("id = ?", ada).Select("organization_id").Scan(&mine).Error)
		if len(made) != 1 || made[0].TrialDays != 14 || !made[0].Managed || made[0].PromotionCodes != "true" || !strings.HasSuffix(made[0].Done, "/settings?tab=addon-stripe-billing&organization="+monoflake.ID(mine).String()+"&checkout=done") {
			t.Fatalf("%+v", made)
		}
		pretend.Pay(made[0].ID)
		if status, b := call("POST", "/billing/refresh", ""); status != 200 || b["status"] != "trial" || b["period"] != "month" || b["plan"].(map[string]any)["name"] != "Pro" {
			t.Errorf("%d %v", status, b)
		}
		if p, err := limit.PlanOf(s.DB(), ada); err != nil || p.ID != 2 || p.Agents != 10 || p.Since.IsZero() || p.KeepsData {
			t.Errorf("limited as %+v, %v", p, err)
		}
		if all, err := limit.AllPlans(t.Context()); err != nil || len(all) != 2 {
			t.Errorf("%+v, %v", all, err)
		}
		if status, b := call("POST", "/billing/checkout", `{"planId":2,"period":"month"}`); status != 409 {
			t.Errorf("a second one: %d %v", status, b)
		}
		if status, page := call("POST", "/billing/portal", ""); status != 200 || page["url"] == "" {
			t.Errorf("%d %v", status, page)
		}
		// Long before the next round, which is every five minutes.
		if status, answer := s.Call(ada, "DELETE", "/account", `{"confirmation":"DELETE ALL MY DATA"}`); status >= 300 {
			t.Fatalf("%d %s", status, answer)
		}
		customer := made[0].Customer
		for until := time.Now().Add(20 * time.Second); pretend.Held(customer)[0].Status != "canceled"; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(until) {
				t.Fatal("she still pays")
			}
		}
	})
}

// Who comes while a plan is on sale can do nothing but choose one, from their
// first request on, and works as soon as they have one.
func TestWhoHasNoPlanIsClosed(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		had := len(pretend.Checkouts())
		s := start(t, config, true, stripetest.Key, pretend)
		stands := func(id int64, want int) {
			t.Helper()
			status, body := s.Call(id, "GET", "/workspaces", "")
			if status != want || want == 403 && !strings.Contains(body, `"account_closed"`) {
				t.Errorf("%d: %d %s, want %d", id, status, body, want)
			}
		}
		// Nobody is while there is nothing to buy.
		comes(t, s, ada, "Ada")
		stands(ada, 200)
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		s.AddUser(bob, "Bob")
		s.Call(bob, "GET", "/organization", "")
		stands(bob, 403)
		for _, path := range []string{"/billing", "/billing/payment", "/auth/user", "/organization"} {
			if status, body := s.Call(bob, "GET", path, ""); status != 200 {
				t.Errorf("%s: %d %s", path, status, body)
			}
		}
		// Nobody follows up here, so there is no choice to keep open.
		if status, _ := s.Call(bob, "PUT", "/account/settings", `{"email":{"news":"on"}}`); status != 403 {
			t.Errorf("the settings: %d", status)
		}
		if status, body := s.Call(bob, "POST", "/billing/checkout", order(1, 14)); status != 200 {
			t.Fatalf("%d %s", status, body)
		}
		pretend.Pay(pretend.Checkouts()[had].ID)
		if status, body := s.Call(bob, "POST", "/billing/refresh", ""); status != 200 || !strings.Contains(body, `"closed":false`) {
			t.Fatalf("%d %s", status, body)
		}
		stands(bob, 200)
		if status, body := s.Call(bob, "POST", "/workspaces", `{"workspace":{"name":"Work"}}`); status >= 300 {
			t.Fatalf("a workspace: %d %s", status, body)
		}

		// Once it is over, an admin sees whose it was.
		must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = 7, ended_at = ? WHERE subscription_id <> ''", time.Now().UTC()).Error)
		if status, body := s.CallAdmin("GET", "/addons/stripe/canceled", ""); status != 200 || !strings.Contains(body, `"count":1`) || !strings.Contains(body, `"admins":["bob@example.com"]`) || !strings.Contains(body, `"deletes":false`) {
			t.Errorf("canceled: %d %s", status, body)
		}
		// The server's own names for what is counted are those known here.
		var of int64
		must(t, s.DB().Raw("SELECT organization_id FROM addon_stripe_subscriptions WHERE status = 7").Scan(&of).Error)
		must(t, s.DB().Exec("INSERT INTO tasks (id, created_at, updated_at, user_id, workspace_id, title, status) VALUES (901, ?, ?, ?, 1, 'one', 'completed')", time.Now().UTC(), time.Now().UTC(), bob).Error)
		if status, body := s.CallAdmin("GET", "/addons/stripe/canceled/"+monoflake.ID(of).String()+"/contents", ""); status != 200 || !strings.Contains(body, `"workspaces":1,"tasks":1,"files":0`) {
			t.Errorf("contents: %d %s", status, body)
		}

		// Who closes the page after paying is let in by Stripe's webhook.
		s.AddUser(eve, "Eve")
		s.Call(eve, "GET", "/organization", "")
		stands(eve, 403)
		if status, body := s.Call(eve, "POST", "/billing/checkout", order(1, 14)); status != 200 {
			t.Fatalf("%d %s", status, body)
		}
		page := pretend.Checkouts()[had+1]
		pretend.Pay(page.ID)
		tells := func(signature string, body []byte, want int) {
			t.Helper()
			rq := httptest.NewRequest("POST", "http://localhost/api/v1/public/addons/stripe/webhook", bytes.NewReader(body))
			rq.Header.Set("Stripe-Signature", signature)
			w := httptest.NewRecorder()
			if s.ServeHTTP(w, rq); w.Code != want {
				t.Errorf("the webhook was answered %d %s, want %d", w.Code, w.Body, want)
			}
		}
		body, signature := stripetest.Changed(page.Customer)
		tells("t=1,v1=00", body, 400)
		stands(eve, 403)
		tells(signature, body, 204)
		stands(eve, 200)
	})
}

// callOn is s.Call of person's, who works on account.
func callOn(t *testing.T, s *servertest.Server, person, account int64, method, path, body string) (int, string) {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": monoflake.ID(person).String(), "acc": monoflake.ID(account).String(), "aud": []string{"actor:human:account"}, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("servertest-api"))
	must(t, err)
	rq := httptest.NewRequest(method, "http://localhost/api/v1"+path, strings.NewReader(body))
	rq.AddCookie(&http.Cookie{Name: "at", Value: token})
	rq.Header.Set("X-AgentRQ-Page-Account", monoflake.ID(account).String())
	if body != "" {
		rq.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, rq)
	return w.Code, w.Body.String()
}

// Bob is a member of Ada's organization, which is closed, and the admin of his
// own, which has a plan. On his account there he sees that an admin can change
// it, buys nothing for either of the two, and can leave it for his own.
func TestAMemberOfAClosedOrganization(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		had := len(pretend.Checkouts())
		s := start(t, config, true, stripetest.Key, pretend)
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		for id, name := range map[int64]string{ada: "Ada", bob: "Bob"} {
			s.AddUser(id, name)
			s.Call(id, "GET", "/organization", "")
		}
		joins := func(role int) {
			t.Helper()
			var hers int64
			must(t, s.DB().Table("addon_authn_members").Where("id = ?", ada).Select("organization_id").Scan(&hers).Error,
				s.DB().Exec("DELETE FROM addon_authn_members WHERE id = 3").Error,
				s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (3, ?, ?, ?, ?)", time.Now(), hers, bob, role).Error)
		}
		// Before Bob pays, whose plan has the server read who is closed.
		joins(2)
		order := order(1, 14)
		if status, body := s.Call(bob, "POST", "/billing/checkout", order); status != 200 {
			t.Fatalf("%d %s", status, body)
		}
		pretend.Pay(pretend.Checkouts()[had].ID)
		if status, body := s.Call(bob, "POST", "/billing/refresh", ""); status != 200 || !strings.Contains(body, `"status":"trial"`) {
			t.Fatalf("%d %s", status, body)
		}
		// Bob's account in her organization has the membership's id.
		const hers = int64(3)

		if ids, err := limit.ClosedAccounts(t.Context()); err != nil || !slices.Contains(ids, ada) || !slices.Contains(ids, hers) || slices.Contains(ids, bob) {
			t.Errorf("closed are %v, %v", ids, err)
		}
		if status, body := callOn(t, s, bob, hers, "GET", "/workspaces", ""); status != 403 || !strings.Contains(body, `"account_closed"`) {
			t.Errorf("his account there is open: %d %s", status, body)
		}
		for _, c := range everyBillingRoute(order) {
			status, body := callOn(t, s, bob, hers, c[0], c[1], c[2])
			if status != 403 || !strings.Contains(body, "Your organization has no active plan. An admin can change that.") {
				t.Errorf("a member's %s %s: %d %s", c[0], c[1], status, body)
			}
		}
		if n := len(pretend.Checkouts()); n != had+1 {
			t.Errorf("%d pages to pay on were made", n-had)
		}

		// The way out, and where it leads.
		if status, body := callOn(t, s, bob, hers, "GET", "/organizations", ""); status != 200 || !strings.Contains(body, `"accountId":"`+monoflake.ID(bob).String()+`"`) {
			t.Errorf("where he can work: %d %s", status, body)
		}
		if status, body := s.Call(bob, "GET", "/billing", ""); status != 200 || !strings.Contains(body, `"status":"trial"`) {
			t.Errorf("his own: %d %s", status, body)
		}

		// As an admin there he pays for that one, not again for his own.
		joins(1)
		if status, body := callOn(t, s, bob, hers, "GET", "/billing", ""); status != 200 || !strings.Contains(body, `"closed":true`) || !strings.Contains(body, `"people":2`) {
			t.Errorf("an admin of hers: %d %s", status, body)
		}

		// With his own deleted, he makes a new one from hers, closed as it is.
		joins(2)
		if status, body := s.Call(bob, "DELETE", "/organization", `{"name":"Personal"}`); status != 204 {
			t.Fatalf("%d %s", status, body)
		}
		must(t, s.DB().Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE deleted_at IS NOT NULL", time.Now().UTC().Add(-time.Hour)).Error)
		if status, body := callOn(t, s, bob, hers, "POST", "/organization", ""); status != 200 {
			t.Errorf("creating one from a closed account: %d %s", status, body)
		}
	})
}

// No plan closes an account, not the answers to the invitations to its
// person, nor the ways out of an organization.
func TestAClosedAccountAnswersInvitationsAndLetsPeopleGo(t *testing.T) {
	pretend := stripetest.New(t)
	stripeURL = pretend.URL
	t.Cleanup(func() { stripeURL = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		config = maps.Clone(config)
		config["authn"] = "{enabled: true, invitePeople: true}"
		had := len(pretend.Checkouts())
		s := start(t, config, true, stripetest.Key, pretend)
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		for id, name := range map[int64]string{ada: "Ada", bob: "Bob"} {
			s.AddUser(id, name)
			s.Call(id, "GET", "/organization", "")
		}
		wants := func(person, account int64, method, path, body string, status int, holds string) string {
			t.Helper()
			got, answer := callOn(t, s, person, account, method, path, body)
			if got != status || !strings.Contains(answer, holds) {
				t.Errorf("%s %s by %d on %d: %d %s, want %d %s", method, path, person, account, got, answer, status, holds)
			}
			return answer
		}
		// Ada buys two seats and invites Bob, who has no plan of his own.
		order := order(2, 14)
		wants(ada, ada, "POST", "/billing/checkout", order, 200, "")
		pretend.Pay(pretend.Checkouts()[had].ID)
		wants(ada, ada, "POST", "/billing/refresh", "", 200, `"closed":false`)
		wants(ada, ada, "PUT", "/organization", `{"name":"Engine Works"}`, 204, "")
		invites := func() (id, token string) {
			t.Helper()
			var sent struct {
				Invitation struct{ ID string }
				Link       string
			}
			must(t, json.Unmarshal([]byte(wants(ada, ada, "POST", "/organization/invitations", `{"email":"bob@example.com","role":"member"}`, 201, `"link":"`)), &sent))
			_, token, _ = strings.Cut(sent.Link, "#")
			return sent.Invitation.ID, token
		}

		wants(bob, bob, "GET", "/workspaces", "", 403, `"account_closed"`)
		id, token := invites()
		wants(bob, bob, "GET", "/organization-invitations", "", 200, `"Engine Works"`)
		wants(bob, bob, "POST", "/organization-invitations/open", `{"token":"`+token+`"}`, 200, `"emailMatches":true`)
		wants(bob, bob, "POST", "/organization-invitations/later", "", 204, "")
		wants(bob, bob, "POST", "/organization-invitations/"+id+"/decline", "", 204, "")
		id, _ = invites()
		var joined struct{ AccountID string }
		must(t, json.Unmarshal([]byte(wants(bob, bob, "POST", "/organization-invitations/"+id+"/accept", "", 200, `"accountId"`)), &joined))
		wants(bob, monoflake.IDFromBase62(joined.AccountID).Int64(), "GET", "/workspaces", "", 200, "")

		// Bob's own organization is closed: its people still go from it, and
		// nobody new is invited.
		var his int64
		must(t, s.DB().Table("addon_authn_members").Where("id = ?", bob).Select("organization_id").Scan(&his).Error)
		s.AddUser(eve, "Eve")
		joins := func() {
			t.Helper()
			must(t, s.DB().Exec("DELETE FROM addon_authn_members WHERE id = 3").Error,
				s.DB().Exec("DELETE FROM addon_authn_frozen WHERE id = 3").Error,
				s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (3, ?, ?, ?, 2)", time.Now(), his, eve).Error)
		}
		joins()
		wants(bob, bob, "GET", "/organization/invitations", "", 200, `"invitations":[]`)
		wants(bob, bob, "DELETE", "/organization/invitations/0000000000z", "", 404, "")
		wants(bob, bob, "POST", "/organization/invitations", `{"email":"cy@example.com","role":"member"}`, 403, `"account_closed"`)
		wants(bob, bob, "DELETE", "/organization/members/"+monoflake.ID(eve).String(), "", 204, "")
		joins()
		// She leaves from her account there, the membership's.
		wants(eve, 3, "DELETE", "/organization/members/"+monoflake.ID(eve).String(), "", 204, "")
	})
}

type blocks map[string]string

func (b blocks) Populate(block string, v any) error {
	if block == "app" && b[block] == "" {
		return nil // the server's own is always there
	}
	if b[block] == "" {
		return errors.New("no such block")
	}
	return json.Unmarshal([]byte(b[block]), v)
}

// Without what it needs, the server starts without the add-on, and says why
// without a word of the key.
func TestBuildRefuses(t *testing.T) {
	was := authnBuilt
	t.Cleanup(func() { authnBuilt = was })
	const live = "sk_live_very_secret"
	t.Setenv(accountEnv, stripetest.Account)
	for name, tc := range map[string]struct {
		authn bool
		key   string
		block string
		says  string
	}{
		"no sign-in add-on": {false, stripetest.Key, `{}`, "Sign-in add-on"},
		"no key":            {true, "", `{}`, "there is no key"},
		"a live key":        {true, live, `{}`, "live key"},
		"no secret key":     {true, "pk_test_1", `{}`, "not a secret key"},
	} {
		authnBuilt = func() bool { return tc.authn }
		t.Setenv(keyEnv, tc.key)
		_, err := build(addon.Host{Config: blocks{block: tc.block}})
		if !errors.Is(err, addon.ErrDependencyOff) || !strings.Contains(err.Error(), tc.says) || strings.Contains(err.Error(), "very_secret") {
			t.Errorf("%s: %v", name, err)
		}
	}
	authnBuilt = func() bool { return true }
	t.Setenv(keyEnv, stripetest.Key)
	t.Setenv(accountEnv, "")
	if _, err := build(addon.Host{Config: blocks{block: `{}`}}); !errors.Is(err, addon.ErrDependencyOff) || !strings.Contains(err.Error(), "no id of the account") {
		t.Errorf("no account: %v", err)
	}
	t.Setenv(accountEnv, stripetest.Account)
	// An admin cannot save what would stop the next start.
	if err := check(blocks{block: `{"AllowLiveKey":"sandbox only"}`}); err == nil {
		t.Error("a block that cannot be read is accepted")
	}
	if err := check(blocks{block: `{"TermsVersion":"` + strings.Repeat("v", 65) + `"}`}); err == nil {
		t.Error("a version that cannot be stored is accepted")
	}
	// Terms that lack something stop no start.
	of := blocks{block: `{}`, "app": `{"TermsURL":"https://a.example/terms"}`}
	if err := check(of); err != nil {
		t.Errorf("terms of no version: %v", err)
	}
	if _, terms, err := load(of); err != nil || terms != (entity.Terms{URL: "https://a.example/terms"}) {
		t.Errorf("%+v, %v", terms, err)
	}
	if err := check(blocks{block: `{"SupportEmail":"ask us"}`}); err == nil {
		t.Error("an address that nobody can write to is accepted")
	}
	if err := check(blocks{block: `{"FollowUpAlerts":true}`}); err == nil || !strings.Contains(err.Error(), "followUpAlertsTo") {
		t.Errorf("nobody to tell: %v", err)
	}
	if err := check(blocks{block: `{}`}); err != nil {
		t.Errorf("a good block is refused: %v", err)
	}
	if _, err := build(addon.Host{Config: blocks{}}); err == nil || errors.Is(err, addon.ErrDependencyOff) {
		t.Errorf("a block that cannot be read: %v", err)
	}
	t.Setenv(keyEnv, live)
	h := addon.Host{Config: blocks{block: `{"AllowLiveKey":true}`, "app": `{"TermsURL":"https://a.example/terms"}`}}
	down := errors.New("down")
	h.AccountIDResets = func(context.Context, time.Time) ([]addon.AccountIDReset, error) { return nil, down }
	if _, err := build(h); !errors.Is(err, down) {
		t.Errorf("root's id cannot be followed: %v", err)
	}
	h.AccountIDResets = func(context.Context, time.Time) ([]addon.AccountIDReset, error) { return nil, nil }
	if parts, err := build(h); err != nil || parts.Start == nil || parts.Stop == nil {
		t.Errorf("a live key that is allowed: %v", err)
	}
}

// The server's hook moves the trial of an account whose id is reset.
func TestAccountIDReset(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, false, "")
		must(t, s.DB().Create(&model.Trial{UserID: ada, CreatedAt: time.Now()}).Error,
			s.DB().Transaction(func(tx *gorm.DB) error { return AddOn.Hooks.AccountIDReset(tx, ada, bob) }))
		var of []int64
		if must(t, s.DB().Model(&model.Trial{}).Pluck("user_id", &of).Error); !slices.Equal(of, []int64{bob}) {
			t.Errorf("trials of %v", of)
		}
	})
}

func TestMissingSecret(t *testing.T) {
	if says := missingSecret(""); !strings.Contains(says, webhookSecretEnv) {
		t.Errorf("without one: %q", says)
	}
	if says := missingSecret(stripetest.Secret); says != "" {
		t.Errorf("with one: %q", says)
	}
}

// An admin has the Free plan end for one person's organization, whom they find
// by the email address.
func TestMailer(t *testing.T) {
	down := errors.New("down")
	sent := 0
	h := addon.Host{
		Users: func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
			if ids[0] == 3 {
				return nil, down
			}
			return map[int64]addon.User{ada: {Email: "ada@example.com"}, 2: {}}, nil
		},
		Email: func(context.Context, int64, string, string) error { sent++; return nil },
	}
	for id, want := range map[int64]error{ada: nil, 2: entity.ErrNoAddress, 4: entity.ErrNoAddress, 3: down} {
		if err := mailer(h)(t.Context(), id, "", ""); !errors.Is(err, want) {
			t.Errorf("to %d: %v, want %v", id, err, want)
		}
	}
	if sent != 1 {
		t.Errorf("sent %d", sent)
	}
	if got, err := emails(t.Context(), h, []int64{ada}); err != nil || got[ada] != "ada@example.com" || got[2] != "" {
		t.Errorf("addresses %v, %v", got, err)
	}
	if _, err := emails(t.Context(), h, []int64{3}); !errors.Is(err, down) {
		t.Errorf("addresses that cannot be read: %v", err)
	}
}

func TestEndOfFree(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, false, stripetest.Key)
		comes(t, s, ada, "Ada")
		s = start(t, config, true, stripetest.Key)
		if status, body := s.CallAdmin("POST", "/addons/stripe/undecided", `{"free":true}`); status != 200 {
			t.Fatalf("%d %s", status, body)
		}
		var found struct{ Organizations []struct{ ID string } }
		status, body := s.CallAdmin("POST", "/addons/stripe/free/find", `{"email":"ada@example.com"}`)
		if must(t, json.Unmarshal([]byte(body), &found)); status != 200 || len(found.Organizations) != 1 {
			t.Fatalf("Ada: %d %s", status, body)
		}
		if status, body := s.CallAdmin("POST", "/addons/stripe/free/find", `{"email":"nobody@example.com"}`); status != 404 {
			t.Errorf("nobody: %d %s", status, body)
		}
		if status, body := s.Call(ada, "GET", "/addons/stripe/free", ""); status == 200 {
			t.Errorf("who is no admin reads it: %s", body)
		}
		ends := time.Now().Add(20 * 24 * time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
		status, body = s.CallAdmin("PUT", "/addons/stripe/free", fmt.Sprintf(`{"endsAt":%q,"organizationId":%q}`, ends, found.Organizations[0].ID))
		if status != 200 || !strings.Contains(body, `"changed":1`) || !strings.Contains(body, `"mail":false`) || !strings.Contains(body, ends) {
			t.Errorf("set: %d %s", status, body)
		}
		if status, body := s.Call(ada, "GET", "/billing", ""); status != 200 || !strings.Contains(body, `"freeEndsAt":"`+ends) {
			t.Errorf("their page: %d %s", status, body)
		}
		// The date is there for those that end then, as the page sends it back.
		status, body = s.CallAdmin("PUT", "/addons/stripe/free", fmt.Sprintf(`{"was":%q}`, ends))
		if status != 200 || !strings.Contains(body, `"changed":1`) || !strings.Contains(body, `"endings":[]`) {
			t.Errorf("taken back: %d %s", status, body)
		}
	})
}
