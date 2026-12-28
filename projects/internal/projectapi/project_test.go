// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectapi

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	projectctrl "github.com/agentrq/agentrq-pro/projects/internal/project"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamtest"
	"github.com/agentrq/agentrq/backend/addon"
)

// noEvents drops the changes' events.
type noEvents struct{}

func (noEvents) Publish(context.Context, projectevent.Event) {}

// projectServer is the project routes over the real controller and a
// SQLite database with AgentRQ's schema. Alice (1) and Bob (2) are in team
// 10, which has no issue key; Dave (3) is not. Alice's workspace 100 is
// shared with it, and her doc 7 is not.
func projectServer(t *testing.T) (*fiber.App, *gorm.DB) {
	t.Helper()
	db, err := columnstest.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "p.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"),
		&gorm.Config{TranslateError: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := teamtest.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(projectmodel.Models()...); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&teammodel.Team{ID: 10, Name: "core", Version: 1},
		&teammodel.TeamMember{ID: 1, TeamID: 10, UserID: 1},
		&teammodel.TeamMember{ID: 2, TeamID: 10, UserID: 2},
		&coremodel.Workspace{ID: 100, UserID: 1, Name: "backend"},
		&teammodel.TeamWorkspace{ID: 50, TeamID: 10, Name: "Backend", NameKey: "backend"},
		&teammodel.WorkspaceShare{ID: 1, TeamID: 10, WorkspaceID: 100, UserID: 1, TeamWorkspaceID: 50},
		&coremodel.PanoDoc{ID: 7, UserID: 1, Title: "plan", ExpiresAt: time.Now().Add(time.Hour)},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := projectrepo.New(func(context.Context) *gorm.DB { return db }, func(context.Context) addon.Caller { return addon.Caller{Origin: "api"} })
	next := int64(5000)
	projects := projectctrl.New(projectctrl.Params{Repository: repo, NextID: func() int64 { next++; return next }, Events: noEvents{},
		Caller: func(context.Context) addon.Caller { return addon.Caller{Origin: "api"} }, Origin: "https://rq",
		Users: peopletest.Users(addon.User{ID: 1, Name: "Alice"}, addon.User{ID: 2, Name: "Bob"}, addon.User{ID: 3, Name: "Dave"}),
		Caps:  projectctrl.Caps{MaxProjectsPerTeam: 5, MaxMilestonesPerProject: 1}})
	app := fiber.New()
	Routes(projects, nil, testUser, testUser, testRequest)(app.Group("/api/v1"))
	return app, db
}

// issueKey is the team's issue key, as stored.
func issueKey(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var keys []string
	if err := db.Model(&projectmodel.TeamKey{}).Where("team_id = ?", 10).Pluck("issue_key", &keys).Error; err != nil {
		t.Fatal(err)
	}
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

var (
	coreID = monoflake.ID(10).String()
	planID = monoflake.ID(7).String()
)

func TestProjectRoutes(t *testing.T) {
	app, db := projectServer(t)
	teams := "/teams/" + coreID + "/projects"

	status, body := call(t, app, aliceID, http.MethodPost, teams, `{"name":"Launch"}`)
	if status != http.StatusUnprocessableEntity || errorMessage(body) != "set the team's issue key first: 3 capital letters, like ENG" {
		t.Errorf("a project with no key answered %d %v", status, body)
	}
	status, body = call(t, app, aliceID, http.MethodPost, teams, `{"name":"Launch","issueKey":"ENG","teamVersion":7,"leadUserId":"`+bobID+`","targetDate":"2027-02-01","color":"sky"}`)
	expectStatus(t, "creating a project, setting the key", status, http.StatusCreated, body)
	p, _ := body["project"].(map[string]any)
	id, _ := p["id"].(string)
	lead, _ := p["lead"].(map[string]any)
	if _, ok := body["teamVersion"]; ok || p["status"] != "backlog" || p["color"] != "sky" || p["targetDate"] != "2027-02-01" || lead["name"] != "Bob" ||
		p["version"] != float64(1) || fmt.Sprint(body["milestones"], body["links"], body["workspaces"]) != "[] [] []" {
		t.Errorf("the new project answered %v", body)
	}
	if key := issueKey(t, db); key != "ENG" {
		t.Errorf("the team's key is %v", key)
	}
	for what, b := range map[string]string{"not JSON": `[`, "a lead that is no id": `{"name":"x","leadUserId":"!"}`} {
		status, body = call(t, app, aliceID, http.MethodPost, teams, b)
		expectStatus(t, "creating from "+what, status, http.StatusBadRequest, body)
	}
	status, body = call(t, app, aliceID, http.MethodPost, "/teams/!/projects", `{"name":"x"}`)
	expectStatus(t, "creating in a team that is no id", status, http.StatusBadRequest, body)
	status, body = call(t, app, daveID, http.MethodPost, teams, `{"name":"x"}`)
	expectStatus(t, "Dave creating", status, http.StatusNotFound, body)

	status, body = call(t, app, bobID, http.MethodGet, teams+"?q=LAUN&status=active,completed&limit=5", "")
	if list, _ := body["projects"].([]any); status != http.StatusOK || len(list) != 1 || body["nextCursor"] != "" {
		t.Errorf("searching answered %d %v", status, body)
	}
	if caps, _ := body["caps"].(map[string]any); caps["maxProjects"] != float64(5) || caps["projectCount"] != float64(1) {
		t.Errorf("the search's caps are %v", body["caps"])
	}
	for _, q := range []string{"?status=done", "?limit=0", "?limit=x", "?cursor=!"} {
		status, body = call(t, app, bobID, http.MethodGet, teams+q, "")
		expectStatus(t, "searching with "+q, status, http.StatusBadRequest, body)
	}
	status, body = call(t, app, bobID, http.MethodGet, teams+"?status=archived&cursor="+id, "")
	if list, _ := body["projects"].([]any); status != http.StatusOK || len(list) != 0 {
		t.Errorf("archived after a cursor answered %d %v", status, body)
	}

	one := teams + "/" + id
	status, body = call(t, app, bobID, http.MethodGet, one, "")
	if p, _ := body["project"].(map[string]any); status != http.StatusOK || p["name"] != "Launch" {
		t.Errorf("reading it answered %d %v", status, body)
	}
	status, body = call(t, app, daveID, http.MethodGet, one, "")
	expectStatus(t, "Dave reading it", status, http.StatusNotFound, body)
	status, body = call(t, app, bobID, http.MethodGet, teams+"/!", "")
	expectStatus(t, "reading a project that is no id", status, http.StatusBadRequest, body)

	status, body = call(t, app, bobID, http.MethodPatch, one, `{"version":1,"status":"ongoing","leadUserId":""}`)
	if status != http.StatusOK || body["status"] != "ongoing" || body["lead"] != nil || body["version"] != float64(2) {
		t.Errorf("changing it answered %d %v", status, body)
	}
	status, body = call(t, app, bobID, http.MethodPatch, one, `{"version":1,"name":"x"}`)
	if status != http.StatusConflict || body["conflict"] != true || body["version"] != float64(2) ||
		errorMessage(body) != "someone changed this project: reload it and try again" {
		t.Errorf("a stale change answered %d %v", status, body)
	}
	status, body = call(t, app, bobID, http.MethodPatch, one, `[`)
	expectStatus(t, "changing from a body that is not JSON", status, http.StatusBadRequest, body)

	// Milestones; the cap is 1.
	status, body = call(t, app, bobID, http.MethodPost, one+"/milestones", `{"name":"Beta","targetDate":"2027-01-20"}`)
	expectStatus(t, "adding a milestone", status, http.StatusCreated, body)
	ms, _ := body["id"].(string)
	if body["projectId"] != id || body["targetDate"] != "2027-01-20" {
		t.Errorf("the milestone answered %v", body)
	}
	status, body = call(t, app, bobID, http.MethodPost, one+"/milestones", `{"name":"GA"}`)
	if status != http.StatusTooManyRequests || errorMessage(body) != "this project has reached its limit of 1 milestone: delete one first" {
		t.Errorf("a second milestone answered %d %v", status, body)
	}
	status, body = call(t, app, bobID, http.MethodPost, one+"/milestones", `[`)
	expectStatus(t, "a milestone that is not JSON", status, http.StatusBadRequest, body)
	status, body = call(t, app, bobID, http.MethodPatch, one+"/milestones/"+ms, `{"version":1,"name":"Beta 1"}`)
	if status != http.StatusOK || body["name"] != "Beta 1" || body["version"] != float64(2) {
		t.Errorf("changing the milestone answered %d %v", status, body)
	}
	status, body = call(t, app, bobID, http.MethodPatch, one+"/milestones/"+ms, `{"version":1,"name":"x"}`)
	if status != http.StatusConflict || errorMessage(body) != "someone changed this milestone: reload it and try again" {
		t.Errorf("a stale milestone change answered %d %v", status, body)
	}
	status, body = call(t, app, bobID, http.MethodPatch, one+"/milestones/"+ms, `[`)
	expectStatus(t, "a milestone change that is not JSON", status, http.StatusBadRequest, body)
	status, body = call(t, app, bobID, http.MethodDelete, one+"/milestones/"+ms+"?version=2", "")
	expectStatus(t, "deleting the milestone", status, http.StatusNoContent, body)

	// Links.
	status, body = call(t, app, bobID, http.MethodPost, one+"/links", `{"url":"https://github.com/o/r/pull/3"}`)
	expectStatus(t, "linking a pull request", status, http.StatusCreated, body)
	link, _ := body["id"].(string)
	if body["kind"] != "pullRequest" || body["provider"] != "github" || body["title"] != "r#3" || body["docId"] != nil {
		t.Errorf("the link answered %v", body)
	}
	status, body = call(t, app, aliceID, http.MethodPost, one+"/links", `{"docId":"`+planID+`"}`)
	if status != http.StatusCreated || body["kind"] != "pano" || body["docId"] != planID || body["url"] != nil {
		t.Errorf("linking Alice's doc answered %d %v", status, body)
	}
	status, body = call(t, app, aliceID, http.MethodPost, one+"/links", `{"url":"https://rq/pano/`+planID+`"}`)
	if status != http.StatusConflict || errorMessage(body) != "the project has this link already" {
		t.Errorf("the doc by its link again answered %d %v", status, body)
	}
	for what, b := range map[string]string{"not JSON": `[`, "a docId that is no id": `{"docId":"!"}`} {
		status, body = call(t, app, bobID, http.MethodPost, one+"/links", b)
		expectStatus(t, "a link from "+what, status, http.StatusBadRequest, body)
	}
	status, body = call(t, app, bobID, http.MethodPost, one+"/links", `{"url":"ftp://x"}`)
	expectStatus(t, "an ftp link", status, http.StatusUnprocessableEntity, body)
	status, body = call(t, app, bobID, http.MethodDelete, one+"/links/"+link, "")
	expectStatus(t, "removing a link", status, http.StatusNoContent, body)
	status, body = call(t, app, bobID, http.MethodDelete, one+"/links/"+link, "")
	expectStatus(t, "removing it again", status, http.StatusNotFound, body)

	// Workspaces: only their owner adds or takes one off.
	status, body = call(t, app, aliceID, http.MethodPost, one+"/workspaces", `{"workspaceId":"`+wsID+`"}`)
	if status != http.StatusCreated || body["workspaceId"] != wsID || body["sharedName"] != "Backend" {
		t.Errorf("adding a workspace answered %d %v", status, body)
	}
	status, body = call(t, app, bobID, http.MethodPost, one+"/workspaces", `{"workspaceId":"`+wsID+`"}`)
	expectStatus(t, "Bob adding Alice's workspace", status, http.StatusNotFound, body)
	for what, b := range map[string]string{"not JSON": `[`, "no workspace": `{}`} {
		status, body = call(t, app, aliceID, http.MethodPost, one+"/workspaces", b)
		expectStatus(t, "a workspace from "+what, status, http.StatusBadRequest, body)
	}
	status, body = call(t, app, bobID, http.MethodDelete, one+"/workspaces/"+wsID, "")
	expectStatus(t, "Bob taking it off", status, http.StatusNotFound, body)
	status, body = call(t, app, aliceID, http.MethodDelete, one+"/workspaces/"+wsID, "")
	expectStatus(t, "Alice taking it off", status, http.StatusNoContent, body)

	status, body = call(t, app, bobID, http.MethodDelete, one+"?version=1", "")
	expectStatus(t, "a stale delete", status, http.StatusConflict, body)
	status, body = call(t, app, bobID, http.MethodDelete, one, "")
	expectStatus(t, "a delete with no version", status, http.StatusUnprocessableEntity, body)
	status, body = call(t, app, bobID, http.MethodDelete, one+"?version=2", "")
	expectStatus(t, "deleting it", status, http.StatusNoContent, body)
	status, body = call(t, app, bobID, http.MethodGet, one, "")
	expectStatus(t, "reading it after", status, http.StatusNotFound, body)
}

func TestIssueKeyRoutes(t *testing.T) {
	app, db := projectServer(t)
	key := "/teams/" + coreID + "/issue-key"
	status, body := call(t, app, bobID, http.MethodGet, key, "")
	if status != http.StatusOK || body["issueKey"] != "" {
		t.Errorf("reading no key answered %d %v", status, body)
	}
	for what, c := range map[string]struct {
		user, path, body string
		status           int
	}{
		"Dave reading it":          {daveID, key, "", http.StatusNotFound},
		"a team that is no id":     {bobID, "/teams/!/issue-key", "", http.StatusBadRequest},
		"a team there is not":      {bobID, "/teams/" + monoflake.ID(99).String() + "/issue-key", "", http.StatusNotFound},
		"Dave setting it":          {daveID, key, `{"issueKey":"ENG"}`, http.StatusNotFound},
		"a body that is not JSON":  {bobID, key, `[`, http.StatusBadRequest},
		"a key in lower case":      {bobID, key, `{"issueKey":"eng"}`, http.StatusUnprocessableEntity},
		"a key of 4 letters":       {bobID, key, `{"issueKey":"ENGG"}`, http.StatusUnprocessableEntity},
		"a key in a team not seen": {bobID, "/teams/" + monoflake.ID(99).String() + "/issue-key", `{"issueKey":"ENG"}`, http.StatusNotFound},
	} {
		method := http.MethodGet
		if c.body != "" {
			method = http.MethodPut
		}
		status, body = call(t, app, c.user, method, c.path, c.body)
		expectStatus(t, what, status, c.status, body)
	}
	status, body = call(t, app, bobID, http.MethodPut, key, `{"issueKey":"eng"}`)
	if errorMessage(body) != "an issue key is exactly 3 capital letters, like ENG" {
		t.Errorf("a bad key answered %d %v", status, body)
	}
	status, body = call(t, app, bobID, http.MethodPut, key, `{"issueKey":"ENG"}`)
	if status != http.StatusOK || body["issueKey"] != "ENG" || issueKey(t, db) != "ENG" {
		t.Errorf("setting it answered %d %v", status, body)
	}
	status, body = call(t, app, aliceID, http.MethodPut, key, `{"issueKey":"ENG"}`)
	if status != http.StatusOK || body["issueKey"] != "ENG" {
		t.Errorf("setting it again answered %d %v", status, body)
	}
	status, body = call(t, app, aliceID, http.MethodPut, key, `{"issueKey":"OPS"}`)
	if status != http.StatusConflict || errorMessage(body) != "the team's issue key is set already and never changes" || issueKey(t, db) != "ENG" {
		t.Errorf("changing it answered %d %v", status, body)
	}
	status, body = call(t, app, aliceID, http.MethodGet, key, "")
	if status != http.StatusOK || body["issueKey"] != "ENG" {
		t.Errorf("reading it answered %d %v", status, body)
	}
	// A project with another key is refused; with the team's, it is made.
	teams := "/teams/" + coreID + "/projects"
	status, body = call(t, app, aliceID, http.MethodPost, teams, `{"name":"Launch","issueKey":"OPS"}`)
	expectStatus(t, "a project with another key", status, http.StatusConflict, body)
	status, body = call(t, app, aliceID, http.MethodPost, teams, `{"name":"Launch","issueKey":"ENG"}`)
	expectStatus(t, "a project with the team's key", status, http.StatusCreated, body)
}

// A project whose issues are under a milestone answers that milestone's
// progress, on the project and on a milestone change: it once answered
// 0 / 0 whatever its issues were.
func TestMilestoneProgressIsAnswered(t *testing.T) {
	app, db := projectServer(t)
	teams := "/teams/" + coreID + "/projects"
	status, body := call(t, app, aliceID, http.MethodPost, teams, `{"name":"Launch","issueKey":"ENG"}`)
	expectStatus(t, "creating a project", status, http.StatusCreated, body)
	id, _ := body["project"].(map[string]any)["id"].(string)
	one := teams + "/" + id
	status, body = call(t, app, aliceID, http.MethodPost, one+"/milestones", `{"name":"Beta"}`)
	expectStatus(t, "adding a milestone", status, http.StatusCreated, body)
	ms, _ := body["id"].(string)
	if body["done"] != float64(0) || body["total"] != float64(0) {
		t.Errorf("a new milestone answered %v", body)
	}
	projectID, milestoneID := monoflake.IDFromBase62(id).Int64(), monoflake.IDFromBase62(ms).Int64()
	for i, st := range []projectmodel.IssueStatus{projectmodel.IssueStatusCompleted, projectmodel.IssueStatusOngoing, projectmodel.IssueStatusRejected} {
		n := int64(i + 1)
		if err := db.Create(&projectmodel.Issue{ID: 8000 + n, TeamID: 10, Number: n, ProjectID: projectID, MilestoneID: milestoneID,
			Title: "i", TitleKey: "i", Status: st, Version: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	status, body = call(t, app, aliceID, http.MethodGet, one, "")
	expectStatus(t, "reading the project", status, http.StatusOK, body)
	m, _ := body["milestones"].([]any)[0].(map[string]any)
	if m["done"] != float64(1) || m["total"] != float64(2) {
		t.Errorf("the milestone is %v / %v, want 1 / 2", m["done"], m["total"])
	}
	status, body = call(t, app, aliceID, http.MethodPatch, one+"/milestones/"+ms, `{"version":1,"name":"Beta 1"}`)
	if status != http.StatusOK || body["done"] != float64(1) || body["total"] != float64(2) {
		t.Errorf("changing the milestone answered %d %v", status, body)
	}
}
