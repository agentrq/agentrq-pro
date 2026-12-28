// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/worksontest"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// The account's own agent links the account's docs only while it is alone in
// it: linking one shares it with the team, and who gave the agent its task may
// be in that team and would keep it there.
func TestServer_AnAgentOfASharedAccountSharesNoNewDoc(t *testing.T) {
	const alice, carol = int64(482467435371298817), int64(482467435371298820)
	fakeCover(t)
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		return AddOn.Build(h)
	}
	team := teams.AddOn
	team.Build = func(h addon.Host) (addon.Parts, error) {
		return addon.Parts{}, accountid.CatchUp(context.Background(), h, team.Hooks.AccountIDReset)
	}
	members := map[int64]int64{}
	s := servertest.Start(t, servertest.Options{
		AddOns:   []addon.AddOn{team, licensed, worksontest.AddOn(members), addontest.AccountsAddOn()},
		Config:   map[string]string{"projects": "enabled: true"},
		Postgres: os.Getenv("AGENTRQ_TEST_POSTGRES_DSN") != "",
	})
	s.AddUser(alice, "Alice")
	s.AddUser(carol, "Carol")
	db := s.DB()
	rows := []any{&teammodel.Team{ID: 10, Name: "core", Version: 1}, &teammodel.TeamMember{ID: 1, TeamID: 10, UserID: alice}}
	for _, id := range []int64{7, 8} {
		rows = append(rows, &coremodel.PanoDoc{ID: id, UserID: alice, Title: "plan", ExpiresAt: time.Now().Add(time.Hour)})
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var made struct{ Project struct{ ID string } }
	status, raw := s.Call(alice, http.MethodPost, "/teams/"+b62(10)+"/projects", `{"name":"Launch","issueKey":"ENG"}`)
	if err := json.Unmarshal([]byte(raw), &made); err != nil || status != http.StatusCreated {
		t.Fatalf("the project: %d %s", status, raw)
	}
	project := made.Project.ID

	tool := agentOfTheAccount(t, s, alice)
	link := func(payload string) string {
		return tool("project", "addLink", `{"projectId":"`+project+`",`+payload+`}`)
	}
	shared := func() int64 {
		t.Helper()
		var n int64
		if err := db.Model(&teammodel.PanoDocShare{}).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Alone, it shares as it links.
	if raw := link(`"docId":"` + b62(7) + `"`); strings.Contains(raw, `"isError":true`) || shared() != 1 {
		t.Fatalf("alone: %s, %d shared", raw, shared())
	}

	members[carol] = alice
	for what, payload := range map[string]string{
		"by its id":      `"docId":"` + b62(8) + `"`,
		"by its address": `"url":"http://localhost:3000/pano/` + b62(8) + `"`,
	} {
		if raw := link(payload); !strings.Contains(raw, "several people work in this account") || shared() != 1 {
			t.Errorf("shared, %s: %s, %d shared", what, raw, shared())
		}
	}
	// A link of an address, and of a doc the team already reads, share nothing.
	if raw := link(`"url":"https://example.com/spec"`); strings.Contains(raw, `"isError":true`) {
		t.Errorf("shared, an address: %s", raw)
	}
	created := tool("issue", "create", `{"projectId":"`+project+`","title":"Ship"}`)
	if strings.Contains(created, `"isError":true`) {
		t.Errorf("shared, an issue: %s", created)
	}
	issue := regexp.MustCompile(`ENG-[0-9]+`).FindString(created)
	if raw := tool("issue", "addLink", `{"issueId":"`+issue+`","docId":"`+b62(8)+`"}`); !strings.Contains(raw, "linking a doc shares it: several people work in this account") || shared() != 1 {
		t.Errorf("shared, a doc on %q: %s, %d shared", issue, raw, shared())
	}

	delete(members, carol)
	if raw := link(`"docId":"` + b62(8) + `"`); strings.Contains(raw, `"isError":true`) || shared() != 2 {
		t.Errorf("alone again: %s, %d shared", raw, shared())
	}
}

// agentOfTheAccount is the account's tools as an app it allowed on the consent
// page calls them.
func agentOfTheAccount(t *testing.T, s *servertest.Server, account int64) func(tool, action, payload string) string {
	t.Helper()
	const verifier = "a-code-verifier-long-enough-for-the-check-0123456789"
	sum := sha256.Sum256([]byte(verifier))
	page := "http://localhost/mcp/oauth2/authorize?client_id=someone&redirect_uri=http://localhost:9999/cb&code_challenge_method=S256&code_challenge=" +
		base64.RawURLEncoding.EncodeToString(sum[:])
	send := func(r *http.Request) *httptest.ResponseRecorder {
		s.SignIn(r, account)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	form := func(to string, v url.Values) *http.Request {
		r := httptest.NewRequest(http.MethodPost, to, strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return r
	}
	asked := send(httptest.NewRequest(http.MethodGet, page, nil))
	consent := regexp.MustCompile(`name="consent" value="([^"]+)"`).FindStringSubmatch(asked.Body.String())
	access := regexp.MustCompile(`name="access" value="([^"]+)" checked`).FindStringSubmatch(asked.Body.String())
	if consent == nil || access == nil {
		t.Fatalf("the consent page answered %d %s", asked.Code, asked.Body)
	}
	allowed := send(form(page, url.Values{"consent": {consent[1]}, "access": {access[1]}, "decision": {"allow"}}))
	to, err := url.Parse(allowed.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, form("http://localhost/mcp/oauth2/token", url.Values{"grant_type": {"authorization_code"}, "code": {to.Query().Get("code")}, "code_verifier": {verifier}}))
	var got struct {
		Token string `json:"access_token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Token == "" {
		t.Fatalf("no token: %d %s", w.Code, w.Body)
	}
	return func(tool, action, payload string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", strings.NewReader(
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":{"action":"`+action+`","payload":`+payload+`}}}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", "Bearer "+got.Token)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Body.String()
	}
}
