// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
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
	var docs int64
	if err := db.Model(&teammodel.PanoDocShare{}).Count(&docs).Error; err != nil || docs != 0 {
		t.Errorf("%d shared docs, %v", docs, err)
	}
}
