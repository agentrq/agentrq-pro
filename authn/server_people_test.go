// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"
)

// on makes r a request of person's, in a page of account's, as the server's
// switch of accounts leaves the browser.
func (s *site) on(r *http.Request, person, account int64) {
	s.t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": b62(person), "acc": b62(account), "aud": []string{"actor:human:account"}, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("servertest-api"))
	must(s.t, err)
	r.AddCookie(&http.Cookie{Name: "at", Value: token})
	r.Header.Set("X-AgentRQ-Page-Account", b62(account))
}

// callOn is Call of person's, who works on account.
func (s *site) callOn(person, account int64, method, path, body string) (int, string) {
	s.t.Helper()
	r := httptest.NewRequest(method, "http://localhost/api/v1"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	s.on(r, person, account)
	w := httptest.NewRecorder()
	s.Server.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// join has user be in account's organization, by the membership id.
func (s *site) join(id, user, account int64, role int) {
	s.t.Helper()
	must(s.t, s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, ?)",
		id, time.Now(), monoflake.IDFromBase62(s.organization(account).ID).Int64(), user, role).Error)
}

// A member works on the founder's account, an outsider never does, and who was
// removed no longer: at the next request, and what they have open is closed.
// While the memberships cannot be read nobody is let in or taken for removed.
func TestAMemberWorksOnTheFoundersAccount(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("on", true, func(t *testing.T, s *site) {
			const founder, member, outsider = 7, 8, 9
			for id, name := range map[int64]string{founder: "Ada", member: "Bob", outsider: "Cy"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.AddWorkspace(700, founder, "Engine")
			s.join(3, member, founder, 2)
			sees := func(who string, person int64, want int) {
				t.Helper()
				status, body := s.callOn(person, founder, http.MethodGet, "/workspaces", "")
				if status != want || strings.Contains(body, "Engine") != (want == http.StatusOK) {
					t.Errorf("%s reads the founder's workspaces: %d %s, want %d", who, status, body, want)
				}
			}
			sees("the member", member, http.StatusOK)
			sees("the outsider", outsider, http.StatusForbidden)

			// The tab shows the organization worked in, and the list both.
			if _, body := s.callOn(member, founder, http.MethodGet, "/organization", ""); !strings.Contains(body, s.organization(founder).ID) {
				t.Errorf("the member's tab shows %s", body)
			}
			list := `{"accounts":[{"accountId":"` + b62(member) + `","name":"Personal","role":"admin"},{"accountId":"` + b62(founder) + `","name":"Ada","role":"member"}]}`
			if status, body := s.callOn(member, founder, http.MethodGet, "/organizations", ""); status != http.StatusOK || body != list {
				t.Errorf("the member's list, on the founder's account: %d %s, want %s", status, body, list)
			}
			if _, body := s.Call(member, http.MethodGet, "/organizations", ""); body != list {
				t.Errorf("the member's list, on their own: %s, want %s", body, list)
			}
			if _, body := s.Call(founder, http.MethodGet, "/organizations", ""); body != `{"accounts":[{"accountId":"`+b62(founder)+`","name":"Personal","role":"admin"}]}` {
				t.Errorf("the founder's list: %s", body)
			}

			over := s.stream(member, founder)
			s.FailDB(func(op string, tx *gorm.DB) error {
				if tx.Statement.Table == "addon_authn_members" && op == "query" {
					return errors.New("database unavailable")
				}
				return nil
			})
			sees("the member, the memberships unread,", member, http.StatusServiceUnavailable)
			sees("the outsider, the memberships unread,", outsider, http.StatusServiceUnavailable)
			select {
			case <-over:
				t.Error("the stream closed while the memberships could not be read")
			case <-time.After(300 * time.Millisecond): // the test's server asks every 50 ms
			}
			s.FailDB(nil)
			sees("the member, read again,", member, http.StatusOK)

			must(t, s.DB().Exec("DELETE FROM addon_authn_members WHERE id = 3").Error)
			sees("the removed", member, http.StatusForbidden)
			select {
			case <-over:
			case <-time.After(5 * time.Second):
				t.Error("the stream of the removed stays open")
			}
			if status, body := s.Call(member, http.MethodGet, "/workspaces", ""); status != http.StatusOK {
				t.Errorf("the removed, on their own account: %d %s", status, body)
			}
		})
	})
}

// stream opens the event stream of person's page of account's, and answers a
// channel closed once it is over.
func (s *site) stream(person, account int64) <-chan struct{} {
	s.t.Helper()
	srv := httptest.NewServer(s.Server)
	s.t.Cleanup(srv.Close) // after the stream is closed, which it waits for
	r, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/events/stream?pageAccount="+b62(account), nil)
	must(s.t, err)
	s.on(r, person, account)
	res, err := (&http.Client{Transport: &http.Transport{}}).Do(r)
	must(s.t, err)
	s.t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != http.StatusOK {
		s.t.Fatalf("the event stream answers %d", res.StatusCode)
	}
	over := make(chan struct{})
	go func() {
		defer close(over)
		_, _ = io.Copy(io.Discard, res.Body)
	}()
	return over
}
