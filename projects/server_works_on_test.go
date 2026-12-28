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
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// Somebody working in another account changes its issues as the account,
// and an issue's history names them.
func TestServer_SomebodyWorkingInAnotherAccount(t *testing.T) {
	const alice, carol = int64(482467435371298817), int64(482467435371298820)
	fakeCover(t)
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		return AddOn.Build(h)
	}
	// Teams without its license, which only its own tests can stand in for:
	// its tables are what Projects reads.
	team := teams.AddOn
	team.Build = func(h addon.Host) (addon.Parts, error) {
		return addon.Parts{}, accountid.CatchUp(context.Background(), h, team.Hooks.AccountIDReset)
	}
	s := servertest.Start(t, servertest.Options{
		AddOns:   []addon.AddOn{team, licensed, worksontest.AddOn(map[int64]int64{carol: alice}), addontest.AccountsAddOn()},
		Config:   map[string]string{"projects": "enabled: true"},
		Postgres: os.Getenv("AGENTRQ_TEST_POSTGRES_DSN") != "",
	})
	s.AddUser(alice, "Alice")
	s.AddUser(carol, "Carol")
	db := s.DB()
	for _, row := range []any{&teammodel.Team{ID: 10, Name: "core", Version: 1}, &teammodel.TeamMember{ID: 1, TeamID: 10, UserID: alice}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	team10 := "/teams/" + b62(10)
	id := func(raw, key string) string {
		t.Helper()
		var v map[string]struct{ ID string }
		_ = json.Unmarshal([]byte(raw), &v)
		if v[key].ID == "" {
			t.Fatalf("no %s in %s", key, raw)
		}
		return v[key].ID
	}
	// as is what carol, working on alice's account, is answered.
	as := func(method, path, body string) string {
		t.Helper()
		status, raw := worksontest.Call(t, s, carol, alice, method, team10+path, body)
		if status/100 != 2 {
			t.Fatalf("%s %s answered %d %s", method, path, status, raw)
		}
		return raw
	}
	project := id(as("POST", "/projects", `{"name":"Launch","issueKey":"ENG"}`), "project")
	issue := id(as("POST", "/issues", `{"title":"Ship","projectId":"`+project+`"}`), "issue")
	if status, raw := s.Call(alice, "PATCH", team10+"/issues/"+issue, `{"version":1,"title":"Ship it"}`); status != http.StatusOK {
		t.Fatalf("alice's change answered %d %s", status, raw)
	}

	var rows []projectmodel.IssueActivity
	if err := db.Select("actor_user_id, by_user_id").Where("issue_id <> 0").Order("created_at, id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ActorUserID != alice || rows[0].ByUserID != carol || rows[1].ActorUserID != alice || rows[1].ByUserID != 0 {
		t.Errorf("the rows = %+v", rows)
	}
	var history struct {
		Activities []struct {
			Actor struct{ UserID, Name string }
		}
	}
	raw := as("GET", "/issues/"+issue+"/history", "")
	_ = json.Unmarshal([]byte(raw), &history)
	if a := history.Activities; len(a) != 2 || a[0].Actor.UserID != b62(carol) || a[0].Actor.Name != "Carol" || a[1].Actor.UserID != b62(alice) {
		t.Errorf("the history reads %s", raw)
	}

	// A task they start on it names them, as one made on the server's pages.
	if err := db.Create(&coremodel.Workspace{ID: 100, UserID: alice, Name: "backend"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{&teammodel.TeamWorkspace{ID: 50, TeamID: 10, Name: "Backend", NameKey: "backend"}, &teammodel.WorkspaceShare{ID: 1, TeamID: 10, WorkspaceID: 100, UserID: alice, TeamWorkspaceID: 50}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	as("POST", "/issues/"+issue+"/work", `{"workspaceId":"`+b62(100)+`","assignee":"human"}`)
	var by []int64
	if err := db.Table("tasks").Where("workspace_id = ?", 100).Pluck("created_by_user_id", &by).Error; err != nil || len(by) != 1 || by[0] != carol {
		t.Errorf("the task was made by %v, %v", by, err)
	}

	// Linking the account's own doc shares it with the team: not with one they
	// are in themself.
	if err := db.Create(&coremodel.PanoDoc{ID: 7, UserID: alice, Title: "plan", ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&teammodel.TeamMember{ID: 2, TeamID: 10, UserID: carol}).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/issues/" + issue + "/links", "/projects/" + project + "/links"} {
		status, raw := worksontest.Call(t, s, carol, alice, "POST", team10+path, `{"docId":"`+b62(7)+`"}`)
		if status != http.StatusUnprocessableEntity || !strings.Contains(raw, "you are in this team yourself") {
			t.Errorf("%s answered %d %s", path, status, raw)
		}
	}
	// So is an agent of theirs, which the history names them for too.
	tool := agentOf(t, s, carol, alice)
	if raw := tool("issue", "update", `{"issueId":"`+issue+`","version":4,"title":"Shipped"}`); !strings.Contains(raw, "Shipped") {
		t.Errorf("the agent's change answered %s", raw)
	}
	var last projectmodel.IssueActivity
	if err := db.Where("issue_id <> 0").Order("created_at DESC, id DESC").First(&last).Error; err != nil || last.ActorUserID != alice || last.ByUserID != carol {
		t.Errorf("the agent's row = %+v, %v", last, err)
	}
	for name, payload := range map[string]string{"issue": `{"issueId":"` + issue + `","docId":"` + b62(7) + `"}`, "project": `{"projectId":"` + project + `","docId":"` + b62(7) + `"}`} {
		if raw := tool(name, "addLink", payload); !strings.Contains(raw, "you are in this team yourself") {
			t.Errorf("the agent's %s link answered %s", name, raw)
		}
	}
	var docs int64
	if err := db.Model(&teammodel.PanoDocShare{}).Count(&docs).Error; err != nil || docs != 0 {
		t.Errorf("%d shared docs, %v", docs, err)
	}
}

// agentOf is the account's tools as an agent calls them that person, working
// on account or being it, allowed on the consent page.
func agentOf(t *testing.T, s *servertest.Server, person, account int64) func(tool, action, payload string) string {
	t.Helper()
	const verifier = "a-code-verifier-long-enough-for-the-check-0123456789"
	sum := sha256.Sum256([]byte(verifier))
	page := "http://localhost/mcp/oauth2/authorize?client_id=someone&redirect_uri=http://localhost:9999/cb&code_challenge_method=S256&code_challenge=" +
		base64.RawURLEncoding.EncodeToString(sum[:])
	form := func(to string, v url.Values) *http.Request {
		r := httptest.NewRequest(http.MethodPost, to, strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return r
	}
	send := func(r *http.Request) *httptest.ResponseRecorder {
		if person != account {
			return worksontest.Send(s, person, account, r)
		}
		s.SignIn(r, account)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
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
