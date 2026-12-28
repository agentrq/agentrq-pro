// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/limit"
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

// inviting starts the server with the add-on on and people invited.
func (st *starts) inviting(then func(t *testing.T, s *site)) {
	st.t.Run("inviting", func(t *testing.T) {
		blocks := maps.Clone(st.config)
		blocks["authn"] = "{enabled: true, invitePeople: true}"
		then(t, serve(t, blocks, nil))
	})
}

// want fails the test unless a request on account answers status, with a body
// that holds holds.
func (s *site) want(person, account int64, method, path, body string, status int, holds string) string {
	s.t.Helper()
	got, answer := s.callOn(person, account, method, path, body)
	if got != status || !strings.Contains(answer, holds) {
		s.t.Errorf("%s %s by %d on %d: %d %s, want %d %s", method, path, person, account, got, answer, status, holds)
	}
	return answer
}

const invitationsPath = "/organization/invitations"

func membersPath(id int64) string { return "/organization/members/" + b62(id) }

// From the invitation to the removal: somebody new joins as they first sign
// in, somebody with an account as their accounts are listed, both keep their
// own, and one removed is refused at once. Whoever is no admin changes
// nothing.
func TestPeopleAreInvitedJoinAndGo(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.inviting(func(t *testing.T, s *site) {
			const founder, bob, outsider = 7, 8, 9
			for id, name := range map[int64]string{founder: "Fay", bob: "Bob", outsider: "Cy"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.AddWorkspace(700, founder, "Engine")

			s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"`+strings.ToUpper(ada.email)+`","role":"member"}`, http.StatusCreated, ada.email)
			s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"bob@example.com","role":"admin"}`, http.StatusCreated, `"role":"admin"`)
			s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"`+ada.email+`","role":"admin"}`, http.StatusConflict, "alreadyInvited")
			taken := s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"late@example.com","role":"admin"}`, http.StatusCreated, "")
			var late struct{ Invitation struct{ ID string } }
			must(t, json.Unmarshal([]byte(taken), &late))
			s.want(founder, founder, http.MethodGet, invitationsPath, "", http.StatusOK, `"people":4,"seats":0`)
			s.want(founder, founder, http.MethodDelete, invitationsPath+"/"+late.Invitation.ID, "", http.StatusNoContent, "")
			s.want(founder, founder, http.MethodDelete, invitationsPath+"/"+late.Invitation.ID, "", http.StatusNotFound, "")
			s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"Root@agentrq.local","role":"member"}`, http.StatusUnprocessableEntity, "email")
			// Invited is not in.
			s.want(bob, founder, http.MethodGet, "/workspaces", "", http.StatusForbidden, "")

			// Bob is signed in already: his list has it, with his own first.
			if _, body := s.Call(bob, http.MethodGet, "/organizations", ""); body != `{"accounts":[{"accountId":"`+b62(bob)+`","name":"Personal","role":"admin"},{"accountId":"`+b62(founder)+`","name":"Fay","role":"admin"}]}` {
				t.Errorf("Bob works on %s", body)
			}
			s.want(bob, founder, http.MethodGet, "/workspaces", "", http.StatusOK, "Engine")
			// Ada signs in for the first time.
			b := s.browser()
			b.signIn("google", "")
			member := monoflake.IDFromBase62(b.me().ID).Int64()
			s.want(member, founder, http.MethodGet, "/workspaces", "", http.StatusOK, "Engine")
			if own := s.organization(member); len(own.Members) != 1 || own.Members[0].Role != "admin" {
				t.Errorf("Ada's own: %+v", own)
			}
			s.want(founder, founder, http.MethodGet, invitationsPath, "", http.StatusOK, `"people":3,"seats":0,"invitations":[]`)

			// Who may not change anything, on every route.
			s.join(900, outsider, bob, 2)
			for _, r := range [][3]string{
				{http.MethodGet, invitationsPath, ""}, {http.MethodPost, invitationsPath, `{"email":"e@example.com","role":"admin"}`},
				{http.MethodDelete, invitationsPath + "/" + late.Invitation.ID, ""},
				{http.MethodPut, membersPath(member), `{"role":"admin"}`}, {http.MethodDelete, membersPath(bob), ""},
			} {
				s.want(member, founder, r[0], r[1], r[2], http.StatusForbidden, "notAdmin")
				s.want(outsider, founder, r[0], r[1], r[2], http.StatusForbidden, "account_not_allowed")
			}
			s.want(bob, founder, http.MethodPut, membersPath(founder), `{"role":"member"}`, http.StatusConflict, "founder")
			s.want(bob, founder, http.MethodDelete, membersPath(founder), "", http.StatusConflict, "founder")
			s.want(founder, founder, http.MethodDelete, membersPath(founder), "", http.StatusConflict, "founder")

			// Another role counts at once, both ways.
			s.want(founder, founder, http.MethodPut, membersPath(member), `{"role":"admin"}`, http.StatusNoContent, "")
			s.want(member, founder, http.MethodGet, invitationsPath, "", http.StatusOK, "")
			s.want(member, founder, http.MethodPut, membersPath(bob), `{"role":"member"}`, http.StatusNoContent, "")
			s.want(bob, founder, http.MethodGet, invitationsPath, "", http.StatusForbidden, "notAdmin")

			// The founder's account stays while others are in it.
			if status, body := s.Call(founder, http.MethodDelete, "/account", `{"confirmation":"DELETE ALL MY DATA"}`); status != http.StatusConflict || !strings.Contains(body, "other people work in your organization") {
				t.Errorf("the founder's account, with others in: %d %s", status, body)
			}

			over := s.stream(member, founder)
			s.want(founder, founder, http.MethodDelete, membersPath(member), "", http.StatusNoContent, "")
			s.want(member, founder, http.MethodGet, "/workspaces", "", http.StatusForbidden, "account_not_allowed")
			select {
			case <-over:
			case <-time.After(5 * time.Second):
				t.Error("the stream of the removed stays open")
			}
			b.signIn("google", "") // which does not bring them back
			s.want(member, founder, http.MethodGet, "/workspaces", "", http.StatusForbidden, "")
			if status, _ := s.Call(member, http.MethodGet, "/workspaces", ""); status != http.StatusOK {
				t.Errorf("the removed, on their own account: %d", status)
			}
			s.want(bob, founder, http.MethodDelete, membersPath(bob), "", http.StatusNoContent, "")
			s.want(bob, founder, http.MethodGet, "/workspaces", "", http.StatusForbidden, "")

			// The names another add-on keeps open are those of routes there are.
			for _, name := range RemovalRoutes() {
				if !strings.HasPrefix(name, "organization_") {
					t.Errorf("a route %q", name)
				}
			}

			// Alone again, with an address invited, which goes with the account.
			s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"e@example.com","role":"member"}`, http.StatusCreated, "")
			if status, body := s.Call(founder, http.MethodDelete, "/account", `{"confirmation":"DELETE ALL MY DATA"}`); status != http.StatusNoContent {
				t.Errorf("the founder's account, alone: %d %s", status, body)
			}
			var open int64
			must(t, s.DB().Table("addon_authn_invitations").Count(&open).Error)
			if open != 0 {
				t.Errorf("%d invitations stay", open)
			}
		})
	})
}

// The plan's seats hold, however many ask at once, and an invited address keeps
// a seat of the license.
func TestNoSeatIsGivenTwice(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.config["webhooks"] = "{enabled: false, licenseKey: a-key}"
		st.inviting(func(t *testing.T, s *site) {
			const founder = 7
			s.AddUser(founder, "Fay")
			s.organization(founder)
			limit.HavePlans(&limit.Plans{Of: func(_ *gorm.DB, account int64) (limit.Plan, error) {
				return limit.Plan{Seats: map[int64]int64{founder: 3}[account]}, nil
			}})
			defer limit.HavePlans(nil)
			var wg sync.WaitGroup
			made := make([]int, 8)
			for i := range made {
				wg.Go(func() {
					made[i], _ = s.callOn(founder, founder, http.MethodPost, invitationsPath, fmt.Sprintf(`{"email":"p%d@example.com","role":"member"}`, i))
				})
			}
			wg.Wait()
			slices.Sort(made)
			if !slices.Equal(made, []int{201, 201, 403, 403, 403, 403, 403, 403}) {
				t.Errorf("eight at once for two seats: %v", made)
			}
			s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"q@example.com","role":"member"}`, http.StatusForbidden, `"reason":"noSeat","url":"/settings?tab=addon-stripe-billing"`)
			s.want(founder, founder, http.MethodGet, invitationsPath, "", http.StatusOK, `"people":3,"seats":3`)
			if n, err := CountPeople(s.DB(), monoflake.IDFromBase62(s.organization(founder).ID).Int64()); n != 3 || err != nil {
				t.Errorf("another add-on counts %d, %v", n, err)
			}
			// The addresses keep their seats of the license.
			parts, err := AddOn.Build(s.Host("authn"))
			must(t, err)
			if kept, err := parts.ReservedSeats(t.Context(), time.Now()); err != nil || len(kept) != 2 {
				t.Errorf("%v, %v", kept, err)
			}
		})
	})
}

// Off, as it is until an admin turns it on, nobody is invited and nobody
// joins, and who is in can still be removed.
func TestInvitingIsOffAtFirst(t *testing.T) {
	s := serve(t, nil, nil)
	const founder, bob = 7, 8
	s.AddUser(founder, "Fay")
	s.AddUser(bob, "Bob")
	s.organization(founder)
	s.organization(bob)
	s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"e@example.com","role":"member"}`, http.StatusForbidden, "invitingOff")
	must(t, s.DB().Exec("INSERT INTO addon_authn_invitations (id, created_at, expires_at, invited_by, organization_id, email, role) SELECT 1, ?, ?, 7, m.organization_id, u.email, 2 FROM addon_authn_members m, addon_authn_users u WHERE m.id = 7 AND u.id = 8", time.Now().UTC(), time.Now().UTC().Add(time.Hour)).Error)
	if _, body := s.Call(bob, http.MethodGet, "/organizations", ""); strings.Contains(body, b62(founder)) {
		t.Errorf("Bob joined: %s", body)
	}
	s.want(founder, founder, http.MethodGet, invitationsPath, "", http.StatusOK, `"invitePeople":false,"people":2`)
	s.join(900, bob, founder, 2)
	s.want(founder, founder, http.MethodDelete, membersPath(bob), "", http.StatusNoContent, "")
	s.want(bob, founder, http.MethodGet, "/workspaces", "", http.StatusForbidden, "")
}
