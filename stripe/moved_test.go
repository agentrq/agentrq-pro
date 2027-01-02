// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// callIn is a request of person's, who works on their account in another
// organization, as the switch of accounts leaves their browser.
func callIn(t *testing.T, s *servertest.Server, person, account int64, method, path, body string) (int, string) {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": monoflake.ID(person).String(), "acc": monoflake.ID(account).String(), "aud": []string{"actor:human:account"}, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("servertest-api"))
	must(t, err)
	r := httptest.NewRequest(method, "http://localhost/api/v1"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-AgentRQ-Page-Account", monoflake.ID(account).String())
	r.AddCookie(&http.Cookie{Name: "at", Value: token})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// Two people without a subscription move everything to Bob's organization. What
// each chose about the emails stays their choice, and what the admins wrote down
// stays with the organization they founded, once each, and says nothing of Bob's.
func TestAMoveKeepsTheEmailChoiceAndTheLeads(t *testing.T) {
	t.Cleanup(func() { following = "" })
	// Limits of an earlier test would be asked with its server's database.
	accountmove.Have("limits", accountmove.Part{})
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		const cid, adas, cids = 303, 900, 901 // accounts in Bob's organization
		pretend := stripetest.New(t)
		stripeURL = pretend.URL
		t.Cleanup(func() { stripeURL = "" })
		following = ""
		s := start(t, config, true, stripetest.Key, pretend)
		for id, name := range map[int64]string{ada: "Ada", bob: "Bob", cid: "Cid"} {
			comes(t, s, id, name)
		}
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
		subscribes(t, s, pretend, bob, 3, trialOnSale(t, s))
		config["smtp"] = fmt.Sprintf("enabled: true\nhost: 127.0.0.1\nport: %d\nusername: u\npassword: p\nfrom: no-reply@example.com\n", newMailbox(t).port)
		following = setUp
		s = start(t, config, true, stripetest.Key, pretend)
		for person, account := range map[int64]int64{ada: adas, cid: cids} {
			must(t, s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) SELECT ?, ?, organization_id, ?, 2 FROM addon_authn_members WHERE id = ?", account, time.Now(), person, bob).Error)
			s.AddWorkspace(account+1000, person, "api")
		}

		// Ada wants no emails. An admin has a note about each, and wrote to Cid.
		if status, body := s.Call(ada, "PUT", "/account/settings", `{"email":{"news":"off"}}`); status != 200 {
			t.Fatalf("turned off: %d %s", status, body)
		}
		for person, note := range map[int64]string{ada: "asked for a call", cid: "waits for a budget"} {
			path := "/addons/stripe/follow-up/" + monoflake.ID(organizationOf(t, s, person)).String()
			if status, body := s.CallAdmin("PUT", path, `{"note":"`+note+`"}`); status != 200 {
				t.Fatalf("the note: %d %s", status, body)
			}
			if person == cid {
				if status, body := s.CallAdmin("POST", path+"/letter", `{"subject":"s","body":"Hi"}`); status != 200 {
					t.Fatalf("written to: %d %s", status, body)
				}
			}
		}

		// Each asks where they work: who moves, in Bob's organization, which they
		// are in already.
		in := map[int64]int64{ada: adas, bob: bob, cid: cids}
		news := func(person int64) string {
			_, body := callIn(t, s, person, in[person], "GET", "/account/settings", "")
			return regexp.MustCompile(`"news":"(on|off)"`).FindString(body)
		}
		list := func() string {
			t.Helper()
			status, body := s.CallAdmin("GET", "/addons/stripe/follow-up", "")
			if status != 200 {
				t.Fatalf("the list: %d %s", status, body)
			}
			return body
		}
		rows := func() (out string) {
			t.Helper()
			for _, table := range []string{"addon_stripe_leads", "addon_stripe_mail_people", "addon_stripe_unsubscribes"} {
				var all []map[string]any
				must(t, s.DB().Table(table).Order("created_at, 1").Find(&all).Error)
				text, err := json.Marshal(all)
				must(t, err)
				out += table + " " + string(text) + "\n"
			}
			return out
		}
		recipients := func() string {
			_, body := s.CallAdmin("GET", "/email/mailings", "")
			return regexp.MustCompile(`"newsRecipients":\d+`).FindString(body)
		}
		eventually(t, "everybody is known here", func() bool {
			var n int64
			must(t, s.DB().Table("addon_stripe_mail_people").Count(&n).Error)
			return n == 3
		})
		was := []string{news(ada), news(bob), news(cid), recipients(), list(), rows()}
		if was[0] != `"news":"off"` || was[2] != `"news":"on"` || was[3] != `"newsRecipients":2` || strings.Count(was[4], "asked for a call") != 1 || strings.Count(was[4], "waits for a budget") != 1 {
			t.Fatalf("before the move: %s", strings.Join(was, "\n"))
		}

		for person, account := range map[int64]int64{ada: adas, cid: cids} {
			to := monoflake.ID(account).String()
			if status, body := s.Call(person, "POST", "/organization/move", `{"accountId":"`+to+`","name":"Bob"}`); status != 202 {
				t.Fatalf("the move: %d %s", status, body)
			}
			eventually(t, "all has moved", func() bool {
				_, body := s.Call(person, "GET", "/organization/move", "")
				if strings.Contains(body, "failed") {
					t.Fatalf("the move: %s", body)
				}
				return strings.Contains(body, `"state":"moved"`) || strings.Contains(body, `"state":""`)
			})
		}
		var moved int64
		must(t, s.DB().Raw("SELECT COUNT(*) FROM workspaces WHERE user_id IN (?, ?)", adas, cids).Scan(&moved).Error)
		if moved < 2 {
			t.Fatalf("%d workspaces moved", moved)
		}
		for i, now := range []string{news(ada), news(bob), news(cid), recipients(), list(), rows()} {
			if now != was[i] {
				t.Errorf("after the move\n%s\nbefore it\n%s", now, was[i])
			}
		}

		// Ada deletes the organization she left: the note goes, her no stays, and
		// she can take it back.
		if status, body := s.Call(ada, "DELETE", "/organization", `{"name":"Personal"}`); status != 204 {
			t.Fatalf("deleted: %d %s", status, body)
		}
		if got := list(); strings.Contains(got, "asked for a call") || !strings.Contains(got, "waits for a budget") || strings.Contains(rows(), "asked for a call") {
			t.Errorf("listed once it is deleted: %s\n%s", got, rows())
		}
		if got, n := news(ada), recipients(); got != was[0] || n != was[3] {
			t.Errorf("once it is deleted %s, %s", got, n)
		}
		if status, body := callIn(t, s, ada, adas, "PUT", "/account/settings", `{"email":{"news":"on"}}`); status != 200 || news(ada) != `"news":"on"` || recipients() != `"newsRecipients":3` {
			t.Errorf("on again: %d %s, %s, %s", status, body, news(ada), recipients())
		}
	})
}
