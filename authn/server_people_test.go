// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq-pro/webhook"
	"github.com/agentrq/agentrq/backend/addon"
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

// callOn is Call of person's, who works on account. A session on one's own
// names none.
func (s *site) callOn(person, account int64, method, path, body string) (int, string) {
	s.t.Helper()
	if person == account {
		return s.Call(person, method, path, body)
	}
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

// accountIn is user's account in owner's organization.
func (s *site) accountIn(user, owner int64) (account int64) {
	s.t.Helper()
	must(s.t, s.DB().Raw("SELECT id FROM addon_authn_members WHERE user_id = ? AND organization_id = ?",
		user, monoflake.IDFromBase62(s.organization(owner).ID).Int64()).Scan(&account).Error)
	return account
}

// A member works on their own account in the organization: not on the
// founder's, nor the founder on theirs, and an outsider on neither. Who was
// removed no longer does: at the next request, and what they have open is
// closed. While the memberships cannot be read nobody is let in or taken for
// removed.
func TestAMemberWorksOnTheirOwnAccount(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("on", true, func(t *testing.T, s *site) {
			const founder, member, outsider, there = 7, 8, 9, 3
			for id, name := range map[int64]string{founder: "Ada", member: "Bob", outsider: "Cy"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.AddWorkspace(700, founder, "Engine")
			s.join(there, member, founder, 2)
			s.AddWorkspace(800, there, "Loom")
			sees := func(who string, person, account int64, name string, want int) {
				t.Helper()
				status, body := s.callOn(person, account, http.MethodGet, "/workspaces", "")
				if status != want || strings.Contains(body, name) != (want == http.StatusOK) {
					t.Errorf("%s reads %s: %d %s, want %d", who, name, status, body, want)
				}
			}
			sees("the member", member, there, "Loom", http.StatusOK)
			// The one the web app asks for, which no sign-up made there.
			s.want(member, there, http.MethodPost, "/workspaces/supervisor", "", http.StatusOK, `"workspace"`)
			if _, body := s.callOn(member, there, http.MethodGet, "/workspaces", ""); strings.Contains(body, "Engine") {
				t.Errorf("the member sees the founder's: %s", body)
			}
			sees("the founder", founder, founder, "Engine", http.StatusOK)
			// Nobody else works in the founder's account.
			s.want(founder, founder, http.MethodGet, "/account/paused-work", "", http.StatusOK, "")
			sees("the member", member, founder, "Engine", http.StatusForbidden)
			sees("the founder", founder, there, "Loom", http.StatusForbidden)
			sees("the outsider", outsider, founder, "Engine", http.StatusForbidden)
			sees("the outsider", outsider, there, "Loom", http.StatusForbidden)

			// The tab shows the organization worked in, and the list both of
			// the member's accounts.
			if _, body := s.callOn(member, there, http.MethodGet, "/organization", ""); !strings.Contains(body, s.organization(founder).ID) {
				t.Errorf("the member's tab shows %s", body)
			}
			list := `{"accounts":[{"accountId":"` + b62(member) + `","name":"Personal","role":"admin","founder":true},{"accountId":"` + b62(there) + `","name":"Ada","role":"member"}],"canCreate":false}`
			if status, body := s.callOn(member, there, http.MethodGet, "/organizations", ""); status != http.StatusOK || body != list {
				t.Errorf("the member's list, there: %d %s, want %s", status, body, list)
			}
			if _, body := s.Call(member, http.MethodGet, "/organizations", ""); body != list {
				t.Errorf("the member's list, on their own: %s, want %s", body, list)
			}
			if _, body := s.Call(founder, http.MethodGet, "/organizations", ""); body != `{"accounts":[{"accountId":"`+b62(founder)+`","name":"Personal","role":"admin","founder":true}],"canCreate":false}` {
				t.Errorf("the founder's list: %s", body)
			}

			over := s.stream(member, there)
			s.FailDB(func(op string, tx *gorm.DB) error {
				if tx.Statement.Table == "addon_authn_members" && op == "query" {
					return errors.New("database unavailable")
				}
				return nil
			})
			sees("the member, the memberships unread,", member, there, "Loom", http.StatusServiceUnavailable)
			sees("the outsider, the memberships unread,", outsider, there, "Loom", http.StatusServiceUnavailable)
			select {
			case <-over:
				t.Error("the stream closed while the memberships could not be read")
			case <-time.After(300 * time.Millisecond): // the test's server asks every 50 ms
			}
			s.FailDB(nil)
			sees("the member, read again,", member, there, "Loom", http.StatusOK)

			s.want(founder, founder, http.MethodDelete, membersPath(member), "", http.StatusNoContent, "")
			sees("the removed", member, there, "Loom", http.StatusForbidden)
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

// A member takes a workspace of their own to an organization they are in, with
// its tasks, and back. Nobody takes another's, or one to where they are not,
// and an agent there has to end first.
func TestAWorkspaceGoesToAnotherOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("on", true, func(t *testing.T, s *site) {
			const founder, member, there = 7, 8, 3
			for id, name := range map[int64]string{founder: "Ada", member: "Bob"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.join(there, member, founder, 2)
			s.AddWorkspace(700, founder, "Engine")
			s.AddWorkspace(800, member, "Loom")
			s.want(member, member, http.MethodPost, "/workspaces/"+b62(800)+"/tasks", `{"task":{"title":"Weave","createdBy":"human","assignee":"human"}}`, http.StatusCreated, "Weave")
			move := func(person, account, workspace, to int64, status int, holds string) {
				t.Helper()
				s.want(person, account, http.MethodPost, "/organization/workspaces/"+b62(workspace)+"/move", `{"accountId":"`+b62(to)+`"}`, status, holds)
			}
			has := func(account int64, want bool) {
				t.Helper()
				if _, body := s.callOn(member, account, http.MethodGet, "/workspaces", ""); strings.Contains(body, "Loom") != want {
					t.Errorf("the member's account %d: %s, want the workspace %v", account, body, want)
				}
				if _, body := s.callOn(member, account, http.MethodGet, "/workspaces/"+b62(800)+"/tasks", ""); strings.Contains(body, "Weave") != want {
					t.Errorf("the member's account %d: %s, want the task %v", account, body, want)
				}
			}

			move(member, member, 800, member, http.StatusConflict, "sameOrganization")
			move(member, member, 800, founder, http.StatusNotFound, "not found") // somebody else's account
			move(member, member, 800, 999, http.StatusNotFound, "not found")
			move(member, member, 700, there, http.StatusNotFound, "not found") // somebody else's workspace
			move(founder, founder, 700, there, http.StatusNotFound, "not found")
			has(member, true)

			move(member, member, 800, there, http.StatusNoContent, "")
			has(there, true)
			has(member, false)
			if _, body := s.Call(founder, http.MethodGet, "/workspaces", ""); strings.Contains(body, "Loom") {
				t.Errorf("the founder sees the member's: %s", body)
			}
			move(member, member, 800, there, http.StatusNotFound, "not found") // no more in that account
			move(member, there, 800, member, http.StatusNoContent, "")
			has(member, true)

			// Who was removed has no account there any more.
			s.want(founder, founder, http.MethodDelete, membersPath(member), "", http.StatusNoContent, "")
			move(member, member, 800, there, http.StatusNotFound, "not found")
			has(member, true)
		})
	})
}

// A move that waits too long for who holds an organization, or is ended for
// another's sake, says that it can be tried again.
func TestAMoveThatIsLockedOut(t *testing.T) {
	for code, busy := range map[string]bool{"55P03": true, "40P01": true, "40001": true, "23505": false} {
		move := moveWorkspace(func(context.Context, int64, int64, int64, func(*gorm.DB) error) error {
			return &pgconn.PgError{Code: code}
		})
		if err := move(t.Context(), 1, 2, 3, nil); err == nil || errors.Is(err, controller.ErrBusy) != busy {
			t.Errorf("%s: %v", code, err)
		}
		all := moveAccount(func(context.Context, addon.AccountMove, func(*gorm.DB) error) error {
			return &pgconn.PgError{Code: code}
		})
		if err := all(t.Context(), entity.AccountMove{From: 1, To: 2, Supervisor: "Supervisor (Acme)"}, nil); err == nil || errors.Is(err, controller.ErrBusy) != busy {
			t.Errorf("everything, %s: %v", code, err)
		}
	}
}

// Everything a member has goes from their own organization to another, the
// supervisor that came being that account's from then on, and the answers to
// the page say how far it is. Nobody moves another's.
func TestEverythingGoesToAnotherOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("on", true, func(t *testing.T, s *site) {
			const founder, member, there = 7, 8, 3
			for id, name := range map[int64]string{founder: "Ada", member: "Bob"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.join(there, member, founder, 2)
			s.AddWorkspace(700, founder, "Engine")
			s.AddWorkspace(800, member, "Loom")
			s.want(member, member, http.MethodPost, "/workspaces/"+b62(800)+"/tasks", `{"task":{"title":"Weave","createdBy":"human","assignee":"human"}}`, http.StatusCreated, "Weave")
			const path = "/organization/move"
			merges := "[]"
			start := func(person, account, to int64, name string, status int, holds string) {
				t.Helper()
				s.want(person, account, http.MethodPost, path, `{"accountId":"`+b62(to)+`","name":"`+name+`","merges":`+merges+`}`, status, holds)
			}
			s.want(member, member, http.MethodGet, path, "", http.StatusOK, `"state":""`)
			s.want(member, member, http.MethodGet, path+"/"+b62(there), "", http.StatusOK, `"name":"Ada","refusals":[]`)
			s.want(member, member, http.MethodGet, path+"/"+b62(founder), "", http.StatusNotFound, "not found")
			start(member, member, member, "Personal", http.StatusConflict, "sameOrganization")
			start(member, member, founder, "Ada", http.StatusNotFound, "not found")
			start(member, member, there, "Personal", http.StatusUnprocessableEntity, "nameNotTyped")
			start(founder, founder, there, "Ada", http.StatusNotFound, "not found")

			// The one of the same name there is taken in, which the person has to
			// have seen.
			s.AddWorkspace(801, there, "Loom")
			_, body := s.callOn(member, member, http.MethodGet, path+"/"+b62(there), "")
			var preview struct{ Merges json.RawMessage }
			if err := json.Unmarshal([]byte(body), &preview); err != nil || !strings.Contains(string(preview.Merges), `{"workspaceId":"`+b62(800)+`","otherId":"`+b62(801)+`","name":"Loom","allowsAll":false,"says":[]}`) {
				t.Errorf("the merges are in %s, %v", body, err)
			}
			start(member, member, there, "Ada", http.StatusConflict, "have changed since you looked")
			merges = string(preview.Merges)
			start(member, member, there, "Ada", http.StatusAccepted, `"state":"stopping"`)
			s.allMoved(member)
			for account, want := range map[int64]bool{there: true, member: false} {
				if _, body := s.callOn(member, account, http.MethodGet, "/workspaces", ""); strings.Contains(body, "Loom") != want {
					t.Errorf("the member's account %d: %s, want the workspace %v", account, body, want)
				}
			}
			s.want(member, there, http.MethodGet, "/workspaces/"+b62(800)+"/tasks", "", http.StatusOK, "Weave")
			if _, body := s.Call(founder, http.MethodGet, "/workspaces", ""); strings.Contains(body, "Loom") || !strings.Contains(body, "Engine") {
				t.Errorf("the founder sees %s", body)
			}
			// They are a member of both still.
			s.want(member, member, http.MethodGet, "/organizations", "", http.StatusOK, b62(there))
		})
	})
}

// allMoved waits until all of the person's own account has gone to another.
func (s *site) allMoved(person int64) {
	s.t.Helper()
	for until := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		_, body := s.callOn(person, person, http.MethodGet, "/organization/move", "")
		if strings.Contains(body, `"state":"moved"`) || strings.Contains(body, `"state":""`) {
			return
		}
		if time.Now().After(until) || strings.Contains(body, "failed") {
			s.t.Fatalf("the move is at %s", body)
		}
	}
}

// Of two workspaces of one name one is left, with the tasks and the webhooks of
// both, unless the one that was there is shared with a team. That holds while
// Teams and Webhooks are off too: their rows move all the same.
func TestAMoveMergesWorkspacesOfOneName(t *testing.T) {
	// TestMain silences Teams for the servers without it.
	accountmove.Have("teams", accountmove.Part{Stays: teamrepo.Staying, Uses: teamrepo.UsesWorkspace, Apart: teamrepo.SharedApart})
	t.Cleanup(func() { accountmove.Have("teams", accountmove.Part{}) })
	onEachDatabase(t, func(st *starts) {
		t := st.t
		const there, team = 900, 11
		blocks := maps.Clone(st.config)
		blocks["authn"] = "{enabled: true}"
		// The real Webhooks would check the key that stands in for a license.
		blocks["webhooks"], blocks["projects"] = "enabled: false", "{enabled: false, licenseKey: a-key}"
		s := serve(t, blocks, nil, teams.AddOn, webhook.AddOn)
		for id, name := range map[int64]string{fay: "Fay", pat: "Pat"} {
			s.AddUser(id, name)
			s.organization(id)
		}
		s.join(there, pat, fay, 2)
		for id, w := range map[int64]struct {
			account int64
			name    string
		}{700: {pat, "api"}, 701: {there, "api"}, 710: {pat, "web"}, 711: {there, "web"}} {
			s.AddWorkspace(id, w.account, w.name)
			s.want(pat, w.account, http.MethodPost, "/workspaces/"+b62(id)+"/tasks", fmt.Sprintf(`{"task":{"title":"Task %d","createdBy":"human","assignee":"human"}}`, id), http.StatusCreated, "Task")
			must(t, s.DB().Table("addon_webhook_webhooks").Create(map[string]any{"id": id, "workspace_id": id, "user_id": w.account, "url": "https://example.com", "description": "", "events": "[]",
				"secret": "", "prev_secret": "", "enabled": false, "disabled_reason": "", "last_status": 0}).Error)
		}
		// Only the share of the one that is there counts.
		for _, row := range []any{
			&teammodel.Team{ID: team, Name: "core", Version: 1},
			&teammodel.TeamMember{ID: 1, TeamID: team, UserID: pat}, &teammodel.TeamMember{ID: 2, TeamID: team, UserID: there}, &teammodel.TeamMember{ID: 3, TeamID: team, UserID: fay},
			&teammodel.WorkspaceShare{ID: 1, TeamID: team, WorkspaceID: 700, UserID: pat},
			&teammodel.WorkspaceShare{ID: 2, TeamID: team, WorkspaceID: 711, UserID: there},
		} {
			must(t, s.DB().Create(row).Error)
		}

		_, body := s.callOn(pat, pat, http.MethodGet, "/organization/move/"+b62(there), "")
		var preview struct {
			Merges json.RawMessage
			Apart  json.RawMessage
		}
		must(t, json.Unmarshal([]byte(body), &preview))
		if want := `[{"workspaceId":"` + b62(700) + `","otherId":"` + b62(701) + `","name":"api","allowsAll":false,"says":["Its webhooks then send the events of both to their addresses."]}]`; string(preview.Merges) != want {
			t.Errorf("merges %s, want %s", preview.Merges, want)
		}
		if want := `[{"name":"web","why":"The one there is shared with a team, which would see your tasks."}]`; string(preview.Apart) != want {
			t.Errorf("apart %s, want %s", preview.Apart, want)
		}
		s.want(pat, pat, http.MethodPost, "/organization/move", `{"accountId":"`+b62(there)+`","name":"Fay","merges":`+string(preview.Merges)+`}`, http.StatusAccepted, "stopping")
		s.allMoved(pat)

		for id, want := range map[int64][]string{700: {"Task 700", "Task 701"}, 710: {"Task 710"}, 711: {"Task 711"}} {
			_, body := s.callOn(pat, there, http.MethodGet, "/workspaces/"+b62(id)+"/tasks", "")
			if got := strings.Count(body, `"title":"Task `); got != len(want) {
				t.Errorf("workspace %d has %d tasks: %s", id, got, body)
			}
			for _, title := range want {
				if !strings.Contains(body, title) {
					t.Errorf("workspace %d lacks %s: %s", id, title, body)
				}
			}
		}
		// What an add-on saved under its id in that very moment is found by this.
		resets, err := s.Host("authn").WorkspaceIDResets(t.Context(), time.Time{})
		if err != nil || len(resets) != 1 || resets[0].OldID != 701 || resets[0].NewID != 700 || resets[0].UserID != there {
			t.Errorf("the id resets are %+v, %v", resets, err)
		}
		// The address of the one that was taken in leads to the one that is left.
		s.want(pat, there, http.MethodGet, "/workspaces/"+b62(701), "", http.StatusOK, `"id":"`+b62(700)+`"`)
		var hooks, shared []string
		must(t, s.DB().Raw("SELECT id || ' of ' || workspace_id || ' by ' || user_id FROM addon_webhook_webhooks ORDER BY id").Scan(&hooks).Error)
		must(t, s.DB().Raw("SELECT workspace_id || ' by ' || user_id FROM addon_teams_workspace_shares ORDER BY id").Scan(&shared).Error)
		if got, want := fmt.Sprint(hooks, shared), "[700 of 700 by 900 701 of 700 by 900 710 of 710 by 900 711 of 711 by 900] [711 by 900]"; got != want {
			t.Errorf("webhooks and shares are %s, want %s", got, want)
		}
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

// name gives founder's organization the name anybody is invited to.
func (s *site) name(founder int64) {
	s.t.Helper()
	s.want(founder, founder, http.MethodPut, "/organization", `{"name":"Engine Works"}`, http.StatusNoContent, "")
}

// invite has by, on account, invite the address, and is the invitation's id
// and its link's token: the test's server sends no email.
func (s *site) invite(by, account int64, email, role string) (id, token string) {
	s.t.Helper()
	return s.sent(s.want(by, account, http.MethodPost, invitationsPath, `{"email":"`+email+`","role":"`+role+`"}`, http.StatusCreated, `"link":"`))
}

func (s *site) sent(answer string) (id, token string) {
	s.t.Helper()
	var sent struct {
		Invitation struct{ ID string }
		Link       string
	}
	must(s.t, json.Unmarshal([]byte(answer), &sent))
	page, token, _ := strings.Cut(sent.Link, "#")
	if !strings.HasSuffix(page, "/organization-invitation") || len(token) < 40 {
		s.t.Errorf("the link is %s", sent.Link)
	}
	return sent.Invitation.ID, token
}

func tokenBody(token string) string { return `{"token":"` + token + `"}` }

// From the invitation to the removal: somebody new says yes by signing in,
// somebody with an account by a button, both get an account in the organization
// and keep their own, and one removed is refused at once. Whoever is no admin
// changes nothing.
func TestPeopleAreInvitedJoinAndGo(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.inviting(func(t *testing.T, s *site) {
			const founder, bob, outsider = 7, 8, 9
			for id, name := range map[int64]string{founder: "Fay", bob: "Bob", outsider: "Cy"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.AddWorkspace(700, founder, "Engine")

			// Nobody is invited to an organization without a name of its own.
			s.want(founder, founder, http.MethodGet, "/organization", "", http.StatusOK, `"name":"Personal","unnamed":true`)
			s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"bob@example.com","role":"member"}`, http.StatusConflict, `"reason":"unnamed"`)
			s.want(founder, founder, http.MethodPut, "/organization", `{"name":"evil.example"}`, http.StatusUnprocessableEntity, `"reason":"name"`)
			s.want(outsider, founder, http.MethodPut, "/organization", `{"name":"Theirs"}`, http.StatusForbidden, "")
			s.name(founder)

			_, toAda := s.invite(founder, founder, strings.ToUpper(ada.email), "member")
			toBob, _ := s.invite(founder, founder, "bob@example.com", "admin")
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

			// Nor is one who reads their accounts: Bob says yes first.
			if _, body := s.Call(bob, http.MethodGet, "/organizations", ""); strings.Contains(body, b62(founder)) {
				t.Errorf("Bob works on %s before he said yes", body)
			}
			s.want(bob, founder, http.MethodGet, "/workspaces", "", http.StatusForbidden, "")
			accepted := s.want(bob, bob, http.MethodPost, "/organization-invitations/"+toBob+"/accept", "", http.StatusOK, `{"accountId":"`)
			bobs := s.accountIn(bob, founder)
			if bobs == bob || bobs == founder || accepted != `{"accountId":"`+b62(bobs)+`"}` {
				t.Errorf("Bob is answered %s, and is %d there", accepted, bobs)
			}
			if _, body := s.Call(bob, http.MethodGet, "/organizations", ""); body != `{"accounts":[{"accountId":"`+b62(bob)+`","name":"Personal","role":"admin","founder":true},{"accountId":"`+b62(bobs)+`","name":"Engine Works","role":"admin"}],"canCreate":true}` {
				t.Errorf("Bob works on %s", body)
			}
			// The founder's account is the founder's still.
			s.want(bob, founder, http.MethodGet, "/workspaces", "", http.StatusForbidden, "account_not_allowed")
			// What a member's page shows: whose it is, and since when each is in.
			s.want(bob, bobs, http.MethodGet, "/organization", "", http.StatusOK, `"name":"Engine Works","plan":"licensed","invitePeople":true,"people":3,"invited":1,"seats":0,"members":[{"userId":"`+b62(founder)+`"`)
			s.want(bob, bobs, http.MethodGet, "/organization", "", http.StatusOK, `"role":"admin","founder":true,"joinedAt":"20`)
			s.want(founder, founder, http.MethodGet, "/organization", "", http.StatusOK, `"name":"Engine Works"`)
			// Ada signs in for the first time.
			b := s.browser()
			end := b.sayYes(toAda, "google")
			member := monoflake.IDFromBase62(b.me().ID).Int64()
			theirs := s.accountIn(member, founder)
			if theirs == member || !strings.HasSuffix(end, "/organization-invitation?joined="+b62(theirs)) {
				t.Errorf("Ada's sign-in ends at %s, with the account %d", end, theirs)
			}
			s.AddWorkspace(800, theirs, "Loom")
			s.want(member, theirs, http.MethodGet, "/workspaces", "", http.StatusOK, "Loom")
			s.want(member, member, http.MethodGet, "/organization", "", http.StatusForbidden, "no_account")
			s.want(founder, founder, http.MethodGet, invitationsPath, "", http.StatusOK, `"people":3,"seats":0,"invitations":[]`)

			// Who may not change anything, on every route.
			s.join(900, outsider, bob, 2)
			for _, r := range [][3]string{
				{http.MethodGet, invitationsPath, ""}, {http.MethodPost, invitationsPath, `{"email":"e@example.com","role":"admin"}`},
				{http.MethodDelete, invitationsPath + "/" + late.Invitation.ID, ""},
				{http.MethodPut, membersPath(member), `{"role":"admin"}`}, {http.MethodDelete, membersPath(bob), ""},
				{http.MethodPut, "/organization", `{"name":"Mine now"}`},
			} {
				s.want(member, theirs, r[0], r[1], r[2], http.StatusForbidden, "notAdmin")
				s.want(outsider, theirs, r[0], r[1], r[2], http.StatusForbidden, "account_not_allowed")
			}
			s.want(bob, bobs, http.MethodPut, membersPath(founder), `{"role":"member"}`, http.StatusConflict, "founder")
			s.want(bob, bobs, http.MethodDelete, membersPath(founder), "", http.StatusConflict, "founder")
			s.want(founder, founder, http.MethodDelete, membersPath(founder), "", http.StatusConflict, "founder")

			// Another role counts at once, both ways.
			s.want(founder, founder, http.MethodPut, membersPath(member), `{"role":"admin"}`, http.StatusNoContent, "")
			s.want(member, theirs, http.MethodGet, invitationsPath, "", http.StatusOK, "")
			s.want(member, theirs, http.MethodPut, membersPath(bob), `{"role":"member"}`, http.StatusNoContent, "")
			s.want(bob, bobs, http.MethodGet, invitationsPath, "", http.StatusForbidden, "notAdmin")

			// The founder's account stays while others are in their organization.
			if status, body := s.Call(founder, http.MethodDelete, "/account", `{"confirmation":"DELETE ALL MY DATA"}`); status != http.StatusConflict || !strings.Contains(body, "other people work in an organization of yours") {
				t.Errorf("the founder's account, with others in: %d %s", status, body)
			}

			over := s.stream(member, theirs)
			s.want(founder, founder, http.MethodDelete, membersPath(member), "", http.StatusNoContent, "")
			s.want(member, theirs, http.MethodGet, "/workspaces", "", http.StatusForbidden, "account_not_allowed")
			select {
			case <-over:
			case <-time.After(5 * time.Second):
				t.Error("the stream of the removed stays open")
			}
			b.signIn("google", "") // which does not bring them back
			s.want(member, theirs, http.MethodGet, "/workspaces", "", http.StatusForbidden, "")
			s.want(member, member, http.MethodGet, "/workspaces", "", http.StatusForbidden, "no_account")
			s.want(bob, bobs, http.MethodDelete, membersPath(bob), "", http.StatusNoContent, "")
			s.want(bob, bobs, http.MethodGet, "/workspaces", "", http.StatusForbidden, "")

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

// closed are the accounts the add-on has the server keep closed.
func (s *site) closed() []int64 {
	s.t.Helper()
	parts, err := AddOn.Build(s.Host("authn"))
	must(s.t, err)
	ids, err := parts.ClosedAccounts.List(s.t.Context())
	must(s.t, err)
	slices.Sort(ids)
	return ids
}

// Who is out of an organization leaves their account there closed, with all it
// holds, and has it again once they join once more. Nobody's own account is
// ever one of those.
func TestTheAccountOfWhoIsOutIsKept(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.inviting(func(t *testing.T, s *site) {
			const founder, bob, cy, cys = 7, 8, 9, 3
			for id, name := range map[int64]string{founder: "Fay", bob: "Bob", cy: "Cy"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.name(founder)
			join := func() string {
				t.Helper()
				invitation, _ := s.invite(founder, founder, "bob@example.com", "member")
				return s.want(bob, bob, http.MethodPost, invitedPath+"/"+invitation+"/accept", "", http.StatusOK, `"accountId":"`)
			}
			join()
			there := s.accountIn(bob, founder)
			s.AddWorkspace(800, there, "Loom")
			agent := s.launched(there, 800)
			// The server reads which accounts are closed soon after a change.
			agentIs := func(when string, shut bool) {
				t.Helper()
				for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					body := s.reads(agent)
					if strings.Contains(body, "Nothing runs in it.") == shut && strings.Contains(body, "Loom") != shut {
						return
					}
					if time.Now().After(end) {
						t.Fatalf("%s the agent is answered %s", when, body)
					}
				}
			}
			closed := func(when string, want ...int64) {
				t.Helper()
				if got := s.closed(); !slices.Equal(got, want) {
					t.Errorf("%s the closed accounts are %v, want %v", when, got, want)
				}
			}
			closed("with everybody in,")
			agentIs("with everybody in,", false)

			organizations := func() (n int64) {
				must(t, s.DB().Table("addon_authn_organizations").Count(&n).Error)
				return n
			}
			before := organizations()
			s.want(founder, founder, http.MethodDelete, membersPath(bob), "", http.StatusNoContent, "")
			s.want(bob, there, http.MethodGet, "/workspaces", "", http.StatusForbidden, "account_not_allowed")
			closed("once removed,", there)
			agentIs("once removed,", true)
			// A session of the account itself is nobody's, and makes it no
			// organization.
			if status, body := s.Call(there, http.MethodGet, "/organization", ""); status != http.StatusUnauthorized {
				t.Errorf("a session of the closed account: %d %s", status, body)
			}
			if n := organizations(); n != before {
				t.Errorf("%d organizations, of %d", n, before)
			}

			if got := join(); got != `{"accountId":"`+b62(there)+`"}` {
				t.Errorf("back in, Bob is answered %s, want the account %d", got, there)
			}
			s.want(bob, there, http.MethodGet, "/workspaces", "", http.StatusOK, "Loom")
			closed("back in,")
			agentIs("back in,", false)

			// Leaving does the same, and so does deleting one's account.
			s.want(bob, there, http.MethodDelete, membersPath(bob), "", http.StatusNoContent, "")
			closed("once left,", there)
			agentIs("once left,", true)
			s.join(cys, cy, founder, 2)
			if status, body := s.Call(cy, http.MethodDelete, "/account", `{"confirmation":"DELETE ALL MY DATA"}`); status != http.StatusNoContent {
				t.Fatalf("Cy's account: %d %s", status, body)
			}
			// What is left of it goes soon after, in the server's own time.
			for end := time.Now().Add(30 * time.Second); len(s.closed()) < 2 && time.Now().Before(end); {
				time.Sleep(50 * time.Millisecond)
			}
			closed("once Cy's account is deleted,", cys, there)
			var own int64
			must(t, s.DB().Raw("SELECT COUNT(*) FROM addon_authn_frozen WHERE id = user_id").Scan(&own).Error)
			if own != 0 {
				t.Errorf("%d of the closed are somebody's own", own)
			}
			if in := s.organization(founder).Members; len(in) != 1 {
				t.Errorf("in are %+v", in)
			}
		})
	})
}

// launched is a token as an agent launched for account's workspace has it: one
// from before the server marked those a person is given.
func (s *site) launched(account, workspace int64) string {
	s.t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": b62(account), "aud": []string{b62(workspace), "access"}, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("servertest-mcp"))
	must(s.t, err)
	return token
}

// agent is what an agent that connects with token is answered.
func (s *site) agent(token string) int {
	return s.post(token, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`).Code
}

// reads is what an agent that connects with token and reads its workspace is
// answered.
func (s *site) reads(token string) string {
	session := s.post(token, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`).Header().Get("Mcp-Session-Id")
	s.post(token, session, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return s.post(token, session, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"workspace","arguments":{"action":"get"}}}`).Body.String()
}

func (s *site) post(token, session, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "http://localhost/mcp/workspace", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("Authorization", "Bearer "+token)
	if session != "" {
		r.Header.Set("Mcp-Session-Id", session)
	}
	w := httptest.NewRecorder()
	s.Server.ServeHTTP(w, r)
	return w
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
			s.name(founder)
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
			s.want(founder, founder, http.MethodGet, "/organization", "", http.StatusOK, `"people":3,"invited":2,"seats":3,"plansUrl":"/settings?tab=addon-stripe-billing"`)
			if !Inviting() {
				t.Error("another add-on takes inviting for off")
			}
			if in, invited, err := CountPlaces(s.DB(), monoflake.IDFromBase62(s.organization(founder).ID).Int64()); in != 1 || invited != 2 || err != nil {
				t.Errorf("another add-on counts %d and %d, %v", in, invited, err)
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

// Two servers on one database, and more people invited than there are seats, as
// after the seats went down: of those who say yes at the same moment as many get
// in as there are free seats. The others keep their invitation, which works once
// there is a seat, and nobody who is in goes.
func TestNobodyJoinsWithoutASeat(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.inviting(func(t *testing.T, first *site) {
			const founder = 7
			first.AddUser(founder, "Fay")
			first.organization(founder)
			var plan atomic.Pointer[limit.Plan]
			seats := func(n int64) { plan.Store(&limit.Plan{Seats: n}) }
			limit.HavePlans(&limit.Plans{Of: func(_ *gorm.DB, account int64) (limit.Plan, error) {
				if account != founder {
					return limit.Plan{}, nil
				}
				return *plan.Load(), nil
			}})
			defer limit.HavePlans(nil)
			blocks := maps.Clone(st.config)
			blocks["authn"] = "{enabled: true, invitePeople: true}"
			// On one machine they would make the same ids.
			blocks["idgen"] = "node: 1023"
			second := serve(t, blocks, nil)

			first.name(founder)
			seats(9)
			people := []int64{11, 12, 13, 14, 15, 16}
			accept := map[int64]string{}
			for _, id := range people {
				first.AddUser(id, fmt.Sprint("P", id))
				first.organization(id)
				var email string
				must(t, first.DB().Raw("SELECT email FROM addon_authn_users WHERE id = ?", id).Scan(&email).Error)
				invitation, _ := first.invite(founder, founder, email, "member")
				accept[id] = invitedPath + "/" + invitation + "/accept"
			}
			_, token := first.invite(founder, founder, ada.email, "member")

			// all has everybody who is not in say yes at once, half on each server,
			// and is how many each answer came for.
			all := func() map[int]int {
				t.Helper()
				in := first.organization(founder).Members
				var wg sync.WaitGroup
				var mu sync.Mutex
				answers := map[int]int{}
				for i, id := range people {
					if slices.ContainsFunc(in, func(m struct{ UserID, Name, Email, Role string }) bool { return m.UserID == b62(id) }) {
						continue
					}
					on := []*site{first, second}[i%2]
					wg.Go(func() {
						status, body := on.callOn(id, id, http.MethodPost, accept[id], "")
						if status != http.StatusOK && !strings.Contains(body, `"reason":"notNow"`) {
							t.Errorf("%d: %d %s", id, status, body)
						}
						mu.Lock()
						defer mu.Unlock()
						answers[status]++
					})
				}
				wg.Wait()
				return answers
			}
			members := func(want int) {
				t.Helper()
				if in := second.organization(founder).Members; len(in) != want {
					t.Errorf("%d are in, want %d", len(in), want)
				}
			}
			seats(2)
			if got := all(); !maps.Equal(got, map[int]int{http.StatusOK: 1, http.StatusConflict: 5}) {
				t.Errorf("six for the last seat: %v", got)
			}
			members(2)
			// Those left are invited still, and the admins see how many too many.
			first.want(founder, founder, http.MethodGet, invitationsPath, "", http.StatusOK, `"people":8,"seats":2`)
			if got := all(); !maps.Equal(got, map[int]int{http.StatusConflict: 5}) {
				t.Errorf("five for none: %v", got)
			}
			seats(4)
			if got := all(); !maps.Equal(got, map[int]int{http.StatusOK: 2, http.StatusConflict: 3}) {
				t.Errorf("five for two more: %v", got)
			}
			members(4)
			// Fewer than are in: nobody goes.
			seats(1)
			members(4)

			// Somebody new, who says yes by signing in, is told on the page.
			b := second.browser() // which has the providers, as it started last
			if end := b.sayYes(token, "google"); !strings.HasSuffix(end, "/organization-invitation?wait=1") {
				t.Errorf("a yes without a seat ends at %s", end)
			}
			me := monoflake.IDFromBase62(b.me().ID).Int64()
			first.want(me, me, http.MethodPost, invitedPath+"/open", tokenBody(token), http.StatusOK, `"emailMatches":true`)

			// Nor while nobody can say how many seats there are, or without a plan,
			// where there is no number: whoever got in then would have no seat of
			// it. It is one answer for all.
			mine := first.want(me, me, http.MethodGet, invitedPath, "", http.StatusOK, `"id":"`)
			_, mine, _ = strings.Cut(mine, `"id":"`)
			mine, _, _ = strings.Cut(mine, `"`)
			mine = invitedPath + "/" + mine + "/accept"
			for _, is := range []limit.Plan{{Seats: 9, SeatsUnknown: true}, {Closed: true}} {
				plan.Store(&is)
				if end := second.browser().sayYes(token, "google"); !strings.HasSuffix(end, "/organization-invitation?wait=1") {
					t.Errorf("%+v: a yes ends at %s", is, end)
				}
				first.want(me, me, http.MethodPost, mine, "", http.StatusConflict, `"message":"you can’t join right now: `)
			}
			first.want(founder, founder, http.MethodGet, "/organization", "", http.StatusOK, `"seats":0`)
			members(4)
			// Without a limit everybody is let in.
			seats(0)
			joined := first.want(me, me, http.MethodPost, mine, "", http.StatusOK, `"accountId":"`)
			if joined != `{"accountId":"`+b62(first.accountIn(me, founder))+`"}` {
				t.Errorf("a yes with room is answered %s", joined)
			}
			if got := all(); !maps.Equal(got, map[int]int{http.StatusOK: 3}) {
				t.Errorf("without a limit: %v", got)
			}
		})
	})
}

// Off, as it is until an admin turns it on, nobody is invited and no yes
// counts, and who is in can still be removed.
func TestInvitingIsOffAtFirst(t *testing.T) {
	s := serve(t, nil, nil)
	const founder, bob = 7, 8
	s.AddUser(founder, "Fay")
	s.AddUser(bob, "Bob")
	s.organization(founder)
	s.organization(bob)
	s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"e@example.com","role":"member"}`, http.StatusForbidden, "invitingOff")
	must(t, s.DB().Exec("INSERT INTO addon_authn_invitations (id, created_at, expires_at, invited_by, organization_id, email, role) SELECT 1, ?, ?, 7, m.organization_id, u.email, 2 FROM addon_authn_members m, addon_authn_users u WHERE m.id = 7 AND u.id = 8", time.Now().UTC(), time.Now().UTC().Add(time.Hour)).Error)
	s.want(bob, bob, http.MethodGet, invitedPath, "", http.StatusOK, `{"invitations":[]}`)
	s.want(bob, bob, http.MethodPost, invitedPath+"/"+b62(1)+"/accept", "", http.StatusNotFound, "")
	s.want(founder, founder, http.MethodPost, invitationsPath+"/"+b62(1)+"/send", "", http.StatusForbidden, "invitingOff")
	s.want(founder, founder, http.MethodGet, invitationsPath, "", http.StatusOK, `"invitePeople":false,"people":2`)
	s.join(900, bob, founder, 2)
	s.want(founder, founder, http.MethodDelete, membersPath(bob), "", http.StatusNoContent, "")
	s.want(bob, founder, http.MethodGet, "/workspaces", "", http.StatusForbidden, "")
}

const invitedPath = "/organization-invitations"

// public is a POST of JSON to a route under /auth by the browser.
func (b *browser) public(path, body string) (int, string) {
	b.s.t.Helper()
	res, err := b.Post(b.s.at+authPath+strings.TrimPrefix(path, "/"), "application/json", strings.NewReader(body))
	must(b.s.t, err)
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	must(b.s.t, err)
	return res.StatusCode, string(answer)
}

// sayYes presses a sign-in button of the invitation's page, and is where the
// sign-in ends.
func (b *browser) sayYes(token, way string) string {
	b.s.t.Helper()
	if status, body := b.public("/invitation/yes", tokenBody(token)); status != http.StatusNoContent {
		b.s.t.Fatalf("saying yes: %d %s", status, body)
	}
	return b.signIn(way, "?invitation=yes")
}

// Nobody is a member before they said yes, and the link alone makes nobody one:
// each way to answer, and each that is no answer.
func TestNobodyJoinsWithoutAYes(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.inviting(func(t *testing.T, s *site) {
			const founder, bob, cy = 7, 8, 9
			for id, name := range map[int64]string{founder: "Fay", bob: "Bob", cy: "Cy"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			members := func(want int) {
				t.Helper()
				if in := s.organization(founder).Members; len(in) != want {
					t.Errorf("%d are in, want %d: %+v", len(in), want, in)
				}
			}
			gone := func(token string) {
				t.Helper()
				if status, body := s.browser().public("/invitation", tokenBody(token)); status != http.StatusGone || !strings.Contains(body, "invitationGone") {
					t.Errorf("a link of no use: %d %s", status, body)
				}
			}

			// The page of a link, for anybody: no full address, and no id.
			s.name(founder)
			toAda, token := s.invite(founder, founder, ada.email, "member")
			b := s.browser()
			if status, body := b.public("/invitation", tokenBody(token)); status != http.StatusOK ||
				!strings.Contains(body, `{"invitation":{"organizationName":"Engine Works","invitedByName":"Fay","role":"member","email":"a•••@example.com","expiresAt":"`) || strings.Contains(body, "emailMatches") {
				t.Errorf("the page: %d %s", status, body)
			}
			gone("")
			gone("not-a-token")
			// The database has no token.
			var hash string
			must(t, s.DB().Raw("SELECT token_hash FROM addon_authn_invitations").Scan(&hash).Error)
			if len(hash) != 64 || strings.Contains(hash, token) {
				t.Errorf("stored as %q", hash)
			}
			// A form of another site says no yes.
			res, err := b.Post(s.at+authPath+"invitation/yes", "text/plain", strings.NewReader(tokenBody(token)))
			must(t, err)
			res.Body.Close()
			if res.StatusCode != http.StatusGone {
				t.Errorf("a yes that is no JSON: %d", res.StatusCode)
			}

			// Somebody else with the link, signed in: told so, with no id, and in
			// by neither.
			s.want(cy, cy, http.MethodPost, invitedPath+"/open", tokenBody(token), http.StatusOK, `"emailMatches":false`)
			if body := s.want(cy, cy, http.MethodPost, invitedPath+"/open", tokenBody(token), http.StatusOK, "a•••@example.com"); strings.Contains(body, toAda) {
				t.Errorf("Cy is told the id: %s", body)
			}
			for _, answer := range []string{"accept", "decline"} {
				s.want(cy, cy, http.MethodPost, invitedPath+"/"+toAda+"/"+answer, "", http.StatusNotFound, "")
			}
			members(1)

			// Signing in without the link asks, and joins nobody.
			end := b.signIn("google", "?redirect_url=%2Fworkspaces%3Fa%3D1")
			if !strings.HasSuffix(end, "/organization-invitation?ask=1&redirect_url=%2Fworkspaces%3Fa%3D1") {
				t.Errorf("a sign-in with an open invitation ends at %s", end)
			}
			me := monoflake.IDFromBase62(b.me().ID).Int64()
			members(1)
			s.want(me, me, http.MethodGet, invitedPath, "", http.StatusOK, `"id":"`+toAda+`"`)
			// Later: it stays, and is not asked about again.
			s.want(me, me, http.MethodPost, invitedPath+"/later", "", http.StatusNoContent, "")
			if end := b.signIn("google", "?redirect_url=%2Fworkspaces"); !strings.HasSuffix(end, "/workspaces") {
				t.Errorf("asked again: %s", end)
			}
			s.want(me, me, http.MethodGet, invitedPath, "", http.StatusOK, `"id":"`+toAda+`"`)

			// Nor from the login page, which sends the whole address, and before
			// that it asks.
			must(t, s.DB().Exec("UPDATE addon_authn_invitations SET asked_at = NULL").Error)
			if end := b.signIn("google", "?redirect_url="+url.QueryEscape(s.at+"/workspaces")); !strings.HasSuffix(end, "/organization-invitation?ask=1&redirect_url=%2Fworkspaces") {
				t.Errorf("from the login page: %s", end)
			}

			// A yes that was not followed by its sign-in counts for no other.
			if status, _ := b.public("/invitation/yes", tokenBody(token)); status != http.StatusNoContent {
				t.Errorf("yes: %d", status)
			}
			b.signIn("google", "")
			b.signIn("google", "?invitation=yes")
			members(1)

			// Nor for one that was under way as it was said.
			callback := b.leave("google")
			if status, _ := b.public("/invitation/yes", tokenBody(token)); status != http.StatusNoContent {
				t.Errorf("yes: %d", status)
			}
			b.open(callback)
			members(1)

			// No ends it, for the link too.
			s.want(me, me, http.MethodPost, invitedPath+"/"+toAda+"/decline", "", http.StatusNoContent, "")
			gone(token)
			s.want(me, me, http.MethodPost, invitedPath+"/"+toAda+"/accept", "", http.StatusNotFound, "")

			// Bob's link, with Ada signing in by it: she has an account and no
			// place, and the page says why.
			toBob, bobs := s.invite(founder, founder, "bob@example.com", "admin")
			if end := b.sayYes(bobs, "google"); !strings.HasSuffix(end, "/organization-invitation") {
				t.Errorf("another address's yes ends at %s", end)
			}
			members(1)

			// Sent again, which waits a minute: the first link is of no use then.
			s.want(founder, founder, http.MethodPost, invitationsPath+"/"+toBob+"/send", "", http.StatusTooManyRequests, "sentRecently")
			must(t, s.DB().Exec("UPDATE addon_authn_invitations SET expires_at = ?", time.Now().UTC().Add(6*24*time.Hour)).Error)
			s.want(bob, bob, http.MethodPost, invitationsPath+"/"+toBob+"/send", "", http.StatusNotFound, "")
			_, again := s.sent(s.want(founder, founder, http.MethodPost, invitationsPath+"/"+toBob+"/send", "", http.StatusOK, `"link":"`))
			gone(bobs)
			s.want(bob, bob, http.MethodPost, invitedPath+"/open", tokenBody(again), http.StatusOK, `"emailMatches":true`)

			// Yes, once: a new invitation needs a new one after they left.
			accepted := s.want(bob, bob, http.MethodPost, invitedPath+"/"+toBob+"/accept", "", http.StatusOK, `"accountId":"`)
			there := s.accountIn(bob, founder)
			if accepted != `{"accountId":"`+b62(there)+`"}` {
				t.Errorf("Bob is answered %s, and is %d there", accepted, there)
			}
			members(2)
			gone(again)
			s.want(bob, there, http.MethodDelete, membersPath(bob), "", http.StatusNoContent, "")
			s.want(bob, bob, http.MethodPost, invitedPath+"/"+toBob+"/accept", "", http.StatusNotFound, "")
			toBob, bobs = s.invite(founder, founder, "bob@example.com", "member")
			members(1)

			// Taken back, and past its end.
			s.want(founder, founder, http.MethodDelete, invitationsPath+"/"+toBob, "", http.StatusNoContent, "")
			gone(bobs)
			toBob, bobs = s.invite(founder, founder, "bob@example.com", "member")
			must(t, s.DB().Exec("UPDATE addon_authn_invitations SET expires_at = ?", time.Now().UTC().Add(-time.Minute)).Error)
			gone(bobs)
			s.want(bob, bob, http.MethodGet, invitedPath, "", http.StatusOK, `{"invitations":[]}`)
			s.want(bob, bob, http.MethodPost, invitedPath+"/"+toBob+"/accept", "", http.StatusNotFound, "")
			members(1)

			for _, name := range AnswerRoutes() {
				if !strings.HasPrefix(name, "invited:") {
					t.Errorf("a route %q", name)
				}
			}
		})
	})
}

// With the server's license full, an admin does not learn who has an account:
// both are invited, and nobody else is locked out by it. One address gets
// three emails a day, whoever sends them.
func TestInvitingTellsNobodyWhoHasAnAccount(t *testing.T) {
	var mailed []string
	s := serve(t, map[string]string{"authn": "{enabled: true, invitePeople: true}"}, func(h *addon.Host) {
		h.Seats = func(context.Context) (addon.Seats, error) { return addon.Seats{Max: 2, Taken: 2}, nil }
		h.Mail = func(_ context.Context, to, _, _ string) error { mailed = append(mailed, to); return nil }
	})
	const founder, bob = 7, 8
	for id, name := range map[int64]string{founder: "Fay", bob: "Bob"} {
		s.AddUser(id, name)
		s.organization(id)
	}
	s.name(founder)
	id := regexp.MustCompile(`"(id|email|createdAt|expiresAt)":"[^"]*"`)
	var answers []string
	for _, email := range []string{"bob@example.com", "new@example.com"} {
		answers = append(answers, id.ReplaceAllString(s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"`+email+`","role":"member"}`, http.StatusCreated, email), ""))
	}
	if answers[0] != answers[1] {
		t.Errorf("one with an account %s, one with none %s", answers[0], answers[1])
	}
	var kept []string
	must(t, s.DB().Raw("SELECT email FROM addon_authn_invitations WHERE NOT unreserved").Scan(&kept).Error)
	if len(kept) != 0 { // Bob needs none, and one kept would tell by the time the next takes
		t.Errorf("a place is kept for %q", kept)
	}
	for i := range 4 {
		var open []struct{ ID int64 }
		must(t, s.DB().Raw("SELECT id FROM addon_authn_invitations WHERE email = 'new@example.com'").Scan(&open).Error)
		s.want(founder, founder, http.MethodDelete, invitationsPath+"/"+b62(open[0].ID), "", http.StatusNoContent, "")
		answer := s.want(founder, founder, http.MethodPost, invitationsPath, `{"email":"new@example.com","role":"member"}`, http.StatusCreated, "")
		if strings.Contains(answer, `"link"`) != (i > 1) {
			t.Errorf("email %d: %s", i+2, answer)
		}
	}
	if len(mailed) != 4 {
		t.Errorf("mailed %q", mailed)
	}
}

// Somebody new who is invited gets no organization of their own until they
// answer, not by a start either, and starts where they are in.
func TestSomebodyInvitedNeedsNoOrganizationOfTheirOwn(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		const founder, bob = 7, 8
		var member int64
		id := func(b *browser) int64 { return monoflake.IDFromBase62(b.me().ID).Int64() }
		// at are the names of the organization a browser is on, and of those it
		// can be on.
		at := func(b *browser) string {
			_, user, _ := b.open(b.s.at + authPath + "user")
			var who struct{ ID, AccountID string }
			must(b.s.t, json.Unmarshal([]byte(user), &who))
			read := func(path string) string {
				// A page names the account it is of, which another's has to.
				r, err := http.NewRequest(http.MethodGet, b.s.at+"/api/v1"+path, nil)
				must(b.s.t, err)
				r.Header.Set("X-AgentRQ-Page-Account", cmp.Or(who.AccountID, who.ID))
				res, err := b.Do(r)
				must(b.s.t, err)
				defer res.Body.Close()
				body, err := io.ReadAll(res.Body)
				must(b.s.t, err)
				return string(body)
			}
			on, list := read("/organization"), read("/organizations")
			var one struct{ Organization organization }
			var all struct{ Accounts []struct{ Name string } }
			must(b.s.t, json.Unmarshal([]byte(on), &one), json.Unmarshal([]byte(list), &all))
			names := []string{one.Organization.Name + " of"}
			for _, a := range all.Accounts {
				names = append(names, a.Name)
			}
			return strings.Join(names, " ")
		}
		as := func(s *site, name string) *browser {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.who = person{email: strings.ToLower(name) + "@example.com", name: name}
			return s.browser()
		}
		st.inviting(func(t *testing.T, s *site) {
			for id, name := range map[int64]string{founder: "Fay", bob: "Bob"} {
				s.AddUser(id, name)
				s.organization(id)
				must(t, s.DB().Exec("UPDATE addon_authn_organizations SET name = ? WHERE id = (SELECT organization_id FROM addon_authn_members WHERE id = ?)", name+"s", id).Error)
			}
			fays, bobs := s.organization(founder).ID, s.organization(bob).ID
			if fays == bobs {
				t.Fatal("one organization")
			}

			// Yes: in the one that invited them, now and at the next sign-in.
			_, token := s.invite(founder, founder, "gil@example.com", "member")
			b := as(s, "Gil")
			b.sayYes(token, "google")
			member = id(b)
			for _, b := range []*browser{b, as(s, "Gil")} {
				b.signIn("google", "")
				if got := at(b); got != "Fays of Fays" {
					t.Errorf("Gil is in %q", got)
				}
			}

			// Asked, and nothing is made before the answer; then their own is.
			for name, answer := range map[string]string{"Hal": "/decline", "Ida": "later"} {
				invitation, _ := s.invite(founder, founder, strings.ToLower(name)+"@example.com", "member")
				b := as(s, name)
				if end := b.signIn("google", ""); !strings.Contains(end, "?ask=1") {
					t.Errorf("%s ends at %s", name, end)
				}
				person := id(b)
				s.want(person, person, http.MethodGet, "/organizations", "", http.StatusOK, `{"accounts":[],"canCreate":true}`)
				if answer == "/decline" {
					answer = invitation + answer
				}
				s.want(person, person, http.MethodPost, invitedPath+"/"+answer, "", http.StatusNoContent, "")
				s.want(person, person, http.MethodGet, "/organizations", "", http.StatusOK, `"name":"Personal"`)
			}

			// Another address's link: none until they go on without it.
			_, token = s.invite(founder, founder, "kim@example.com", "member")
			b = as(s, "Leo")
			if end := b.sayYes(token, "google"); !strings.HasSuffix(end, "/organization-invitation") {
				t.Errorf("Leo ends at %s", end)
			}
			leo := id(b)
			s.want(leo, leo, http.MethodGet, "/organization", "", http.StatusForbidden, "no_account")
			s.want(leo, leo, http.MethodPost, invitedPath+"/later", "", http.StatusNoContent, "")
			s.want(leo, leo, http.MethodGet, "/organization", "", http.StatusOK, `"name":"Personal"`)

			// Nora leaves the page on her phone, where only the answers are open,
			// and says yes on another device: the phone goes there too.
			invitation, _ := s.invite(founder, founder, "nora@example.com", "member")
			phone := as(s, "Nora")
			phone.signIn("google", "")
			nora := id(phone)
			if _, user, _ := phone.open(s.at + authPath + "user"); !strings.Contains(user, `"noAccount":{"pages":["/no-organization","/organization-invitation"]}`) {
				t.Errorf("Nora is told %s", user)
			}
			for _, path := range []string{"/workspaces", "/organization", "/organization/invitations"} {
				s.want(nora, nora, http.MethodGet, path, "", http.StatusForbidden, "no_account")
			}
			s.want(nora, nora, http.MethodGet, invitedPath, "", http.StatusOK, invitation)
			s.want(nora, nora, http.MethodPost, invitedPath+"/"+invitation+"/accept", "", http.StatusOK, `"accountId":"`)
			s.want(nora, nora, http.MethodGet, "/workspaces", "", http.StatusForbidden, "no_account")
			phone.signIn("google", "")
			if got := at(phone); got != "Fays of Fays" {
				t.Errorf("on her phone Nora is in %q", got)
			}

			// Somebody who left the page has their own once the invitation is
			// gone, at the next request.
			invitation, _ = s.invite(founder, founder, "max@example.com", "member")
			b = as(s, "Max")
			b.signIn("google", "")
			max := id(b)
			s.want(max, max, http.MethodGet, "/organization", "", http.StatusForbidden, "no_account")
			s.want(founder, founder, http.MethodDelete, invitationsPath+"/"+invitation, "", http.StatusNoContent, "")
			s.want(max, max, http.MethodGet, "/organization", "", http.StatusOK, `"name":"Personal"`)
			if got := at(b); got != "Personal of Personal" {
				t.Errorf("Max is in %q", got)
			}

			// A link of no use is no invitation, and while it is not known who is
			// invited nobody signs in.
			b = as(s, "Pam")
			invitation, token = s.invite(founder, founder, "pam@example.com", "member")
			b.public("/invitation/yes", tokenBody(token))
			s.want(founder, founder, http.MethodDelete, invitationsPath+"/"+invitation, "", http.StatusNoContent, "")
			b.signIn("google", "?invitation=yes")
			if got := at(b); got != "Personal of Personal" {
				t.Errorf("Pam is in %q", got)
			}
			s.FailDB(func(op string, tx *gorm.DB) error {
				if strings.Contains(fmt.Sprint(tx.Statement.TableExpr), "addon_authn_invitations") {
					return errors.New("database unavailable")
				}
				return nil
			})
			b = as(s, "Quy")
			if end := b.signIn("google", ""); end != "/login?error=signInFailed" {
				t.Errorf("Quy's sign-in ends at %s", end)
			}
			s.FailDB(nil)
			b.signIn("google", "")
			if got := at(b); got != "Personal of Personal" {
				t.Errorf("Quy is in %q", got)
			}
		})
		// A start makes none either.
		st.inviting(func(t *testing.T, s *site) {
			gils := s.accountIn(member, founder)
			s.want(member, gils, http.MethodGet, "/organizations", "", http.StatusOK, `{"accounts":[{"accountId":"`+b62(gils)+`","name":"Fays","role":"member"}],"canCreate":true}`)
			// Bob has his own, and is in Fay's too: his own while it can work.
			_, token := s.invite(founder, founder, "bob@example.com", "member")
			as(s, "Bob").sayYes(token, "google")
			var closed []int64
			limit.HavePlans(&limit.Plans{
				Of:     func(*gorm.DB, int64) (limit.Plan, error) { return limit.Plan{}, nil },
				All:    func(context.Context) ([]limit.NamedPlan, error) { return nil, nil },
				Closed: func(context.Context) ([]int64, error) { return closed, nil },
			})
			t.Cleanup(func() { limit.HavePlans(nil) })
			there := s.accountIn(bob, founder)
			for _, c := range []struct {
				closed []int64
				want   string
			}{{nil, "Bobs of Bobs Fays"}, {[]int64{bob}, "Fays of Bobs Fays"}, {[]int64{there}, "Bobs of Bobs Fays"}, {[]int64{there, bob}, "Bobs of Bobs Fays"}} {
				closed = c.closed
				b := as(s, "Bob")
				b.signIn("google", "")
				if got := at(b); got != c.want {
					t.Errorf("Bob, with %v closed, is in %q, want %q", c.closed, got, c.want)
				}
			}

			// Removed, Gil has none, and none is made but by themselves.
			s.want(founder, founder, http.MethodDelete, membersPath(member), "", http.StatusNoContent, "")
			as(s, "Gil").signIn("google", "")
			s.want(member, member, http.MethodGet, "/organizations", "", http.StatusOK, `{"accounts":[],"canCreate":true}`)
			for range 2 {
				s.want(member, member, http.MethodPost, "/organization", "", http.StatusOK, `"name":"Personal"`)
			}
			b := as(s, "Gil")
			b.signIn("google", "")
			if got := at(b); got != "Personal of Personal" {
				t.Errorf("Gil is in %q", got)
			}
			var guests int64
			must(t, s.DB().Raw("SELECT COUNT(*) FROM addon_authn_guests").Scan(&guests).Error)
			if guests != 1 {
				t.Errorf("%d guests are left, beside Nora", guests-1)
			}
		})
	})
}
