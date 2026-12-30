// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

const erin = int64(482467435371298820)

// moving is a server where Alice, who made everything by the server's own
// routes, is in a team with Bob: her workspace site and her doc are shared
// with it, and so is Bob's workspace.
func moving(t *testing.T) (s *served, site, team string) {
	t.Helper()
	s = serve(t, serving{empty: true})
	s.AddUser(alice, "Alice")
	s.AddUser(bob, "Bob Builder")
	s.AddUser(dave, "Dave")
	made := func(user int64, path, body string) string {
		t.Helper()
		return madeID(t, s.ok(user, http.MethodPost, path, body))
	}
	site = made(alice, "/workspaces", `{"workspace":{"name":"site","description":"Alice's mission"}}`)
	bobs := made(bob, "/workspaces", `{"workspace":{"name":"shop","description":"Bob's mission"}}`)
	made(bob, "/workspaces", `{"workspace":{"name":"bobs-secret"}}`)
	team = made(alice, "/teams", `{"name":"core"}`)
	// Dave's team, which Alice is not in.
	made(dave, "/teams", `{"name":"daves-own"}`)
	id := accountdata.ParseID(team)
	s.rows(&teammodel.TeamMember{ID: s.Host("teams").NextID(), TeamID: id, UserID: bob},
		&teammodel.TeamInvitation{ID: s.Host("teams").NextID(), TeamID: id, Email: "carol@example.com", InvitedBy: bob, TokenHash: "tokenhash", ExpiresAt: s.db.NowFunc().AddDate(0, 0, 3)})
	s.share(alice, site, team, `{"version":1,"tasks":true,"memory":false,"autoOptInSkills":true,"teamMission":true,"teamSelfLearningNote":true}`)
	s.share(bob, bobs, team, `{"version":2,"tasks":true,"memory":true}`)

	agent := s.Agent(alice, accountdata.ParseID(site))
	for _, call := range []struct {
		tool, action string
		payload      map[string]any
	}{
		{"task", "create", map[string]any{"title": "Alice's task", "body": "work"}},
		{"pano", "save", map[string]any{"title": "Plan", "markdown": "words"}},
		{"skills", "save", map[string]any{"uri": "skill://deploy", "content": md("deploy", "About deploy.")}},
	} {
		if text, refused := agent.Tool(call.tool, call.action, call.payload); refused {
			t.Fatal(text)
		}
	}
	var doc int64
	if err := s.db.Table("pano_docs").Where("user_id = ?", alice).Pluck("id", &doc).Error; err != nil || doc == 0 {
		t.Fatalf("no doc: %v", err)
	}
	s.rows(&teammodel.PanoDocShare{ID: s.Host("teams").NextID(), TeamID: id, DocID: doc, UserID: alice, CreatedAt: s.db.NowFunc()})
	return s, site, team
}

func (s *served) share(user int64, workspace, team, body string) {
	s.t.Helper()
	s.ok(user, http.MethodPut, "/workspaces/"+workspace+"/shares/"+team, body)
}

func field(v any, path ...any) (string, bool) {
	id, ok := at(v, path...).(string)
	return id, ok && id != ""
}

// An account's team goes to another, empty server with what is the account's
// own in it, and with nobody and nothing of anybody else.
func TestServer_ATeamMovesWithItsAccount(t *testing.T) {
	old, site, team := moving(t)
	status, file := accountdatatest.Export(old.Server, alice)
	section := accountdatatest.Section(file, "teams")
	if status != http.StatusOK || section == "" {
		t.Fatalf("exported %d %s", status, file)
	}
	// A member reads the team workspaces of all, and the file has them: that
	// Bob's shop is behind one it does not say.
	if want, got := []string{"shop", "site"}, old.places(alice, team); !slices.Equal(got, want) || !strings.Contains(section, `"name":"shop"`) {
		t.Errorf("Alice reads the team workspaces %v, want %v", got, want)
	}
	for _, others := range []string{"Bob Builder", "bobs-secret", shop(t, old), "carol@", "tokenhash", b62(bob), "daves-own"} {
		if strings.Contains(section, others) {
			t.Errorf("Alice's section holds %q: %s", others, section)
		}
	}
	// Bob's has his own workspace, and not hers.
	if _, bobs := accountdatatest.Export(old.Server, bob); strings.Contains(accountdatatest.Section(bobs, "teams"), site) {
		t.Error("Bob's section holds a workspace of Alice's")
	}
	if _, none := accountdatatest.Export(old.Server, erin); accountdatatest.Section(none, "teams") != "" {
		t.Error("somebody in no team has a section")
	}

	s := serve(t, serving{empty: true})
	s.AddUser(erin, "Alice, moved")
	// Another account there has the id of one in the file.
	s.AddUser(bob, "Somebody else")
	tables := []string{"addon_teams_teams", "addon_teams_members", "addon_teams_workspaces", "addon_teams_workspace_shares", "addon_teams_pano_doc_shares", "addon_teams_management_activities", "addon_teams_imported_teams"}
	count := func() (out []int64) {
		for _, table := range tables {
			var n int64
			if err := s.db.Table(table).Count(&n).Error; err != nil {
				t.Fatal(err)
			}
			out = append(out, n)
		}
		return out
	}
	status, checked := accountdatatest.Upload(s.Server, erin, file, false)
	if status != http.StatusOK || checked.Counts()["Teams"] != 1 || checked.Counts()["Workspaces shared with a team"] != 1 || checked.Counts()["Pano docs shared with a team"] != 1 {
		t.Fatalf("checked: %d %+v", status, checked)
	}
	said := strings.Join(checked.Import.Counts.Skipped, "\n")
	for _, want := range []string{"1 other member and 1 person with an open invitation", "no skill files: deploy", "there are two teams after it"} {
		if !strings.Contains(said, want) {
			t.Errorf("the check does not say %q:\n%s", want, said)
		}
	}
	if n := count(); !slices.Equal(n, []int64{0, 0, 0, 0, 0, 0, 0}) {
		t.Errorf("the check left %v rows", n)
	}

	done := accountdatatest.Import(s.Server, erin, file)
	if done.Import.Status != "done" || strings.Join(done.Import.Counts.Skipped, "\n") != said {
		t.Fatalf("imported: %+v", done)
	}
	teams := s.ok(erin, http.MethodGet, "/teams", "")
	if names := each(teams, "name", "teams"); !slices.Equal(names, []string{"core"}) {
		t.Fatalf("the teams are %v", teams)
	}
	id, _ := field(teams, "teams", 0, "id")
	if id == team {
		t.Error("the team kept an id of another server's")
	}
	if members := each(s.ok(erin, http.MethodGet, "/teams/"+id+"/members", ""), "userId", "members"); !slices.Equal(members, []string{b62(erin)}) {
		t.Errorf("its members are %v", members)
	}
	if status, _ := s.Call(bob, http.MethodGet, "/teams/"+id, ""); status != http.StatusNotFound {
		t.Errorf("an account with an id of the file's is answered %d", status)
	}
	var share teammodel.WorkspaceShare
	var place teammodel.TeamWorkspace
	if err := errors.Join(s.db.Take(&share).Error, s.db.Take(&place, "id = ?", share.TeamWorkspaceID).Error); err != nil {
		t.Fatal(err)
	}
	if share.UserID != erin || b62(share.WorkspaceID) == site || share.HideTasks || !share.HideMemory || share.OwnMission || place.Name != "site" || place.Mission != "Alice's mission" {
		t.Errorf("shared as %+v into %+v", share, place)
	}
	if tasks := each(s.ok(erin, http.MethodGet, "/teams/"+id+"/tasks", ""), "title", "tasks"); !slices.Equal(tasks, []string{"Alice's task"}) {
		t.Errorf("the team reads the tasks %v", tasks)
	}

	// The same file again makes nothing.
	was := count()
	if status, again := accountdatatest.Upload(s.Server, erin, file, true); status != http.StatusUnprocessableEntity || !slices.Equal(count(), was) {
		t.Errorf("again: %d %+v, %v rows, had %v", status, again, count(), was)
	}
	// A later one adds what is new to the team that came in.
	lab := madeID(t, old.ok(alice, http.MethodPost, "/workspaces", `{"workspace":{"name":"lab"}}`))
	version, _ := at(old.ok(alice, http.MethodGet, "/teams/"+team, ""), "version").(float64)
	old.share(alice, lab, team, `{"version":`+quoted(int(version))+`,"tasks":true}`)
	_, later := accountdatatest.Export(old.Server, alice)
	if done := accountdatatest.Import(s.Server, erin, later); done.Import.Status != "done" || done.Counts()["Teams"] != 0 ||
		done.Counts()[`Workspaces everybody in the team "core" will see ("lab" with its tasks and memory, its agents taking the team's mission, self-learning note, skills)`] != 1 {
		t.Fatalf("a later file: %+v", done)
	}
	if n := count(); n[0] != 1 || n[1] != 1 || n[2] != was[2]+1 || n[3] != was[3]+1 || n[4] != was[4] || n[6] != 1 {
		t.Errorf("a later file left %v rows, had %v", n, was)
	}
}

// places are the names of the team's team workspaces whose texts the server
// lets user read, in order.
func (s *served) places(user int64, team string) (names []string) {
	s.t.Helper()
	var rows []teammodel.TeamWorkspace
	if err := s.db.Where("team_id = ?", accountdata.ParseID(team)).Order("name").Find(&rows).Error; err != nil {
		s.t.Fatal(err)
	}
	for _, w := range rows {
		s.ok(user, http.MethodGet, "/teams/"+team+"/team-workspaces/"+b62(w.ID), "")
		names = append(names, w.Name)
	}
	return names
}

// shop is the id of Bob's workspace that he shares.
func shop(t *testing.T, s *served) string {
	t.Helper()
	var share teammodel.WorkspaceShare
	if err := s.db.Take(&share, "user_id = ?", bob).Error; err != nil {
		t.Fatal(err)
	}
	return b62(share.WorkspaceID)
}

// madeID is the id of what an answer says was made.
func madeID(t *testing.T, v any) string {
	t.Helper()
	for _, path := range [][]any{{"id"}, {"workspace", "id"}, {"team", "id"}} {
		if id, ok := field(v, path...); ok {
			return id
		}
	}
	t.Fatalf("no id in %v", v)
	return ""
}

// A person past the organization's limit is told which teams stay out before
// they approve, and the rest of the file still comes in.
func TestServer_AnImportKeepsToTheLimit(t *testing.T) {
	old, _, _ := moving(t)
	old.ok(alice, http.MethodPost, "/teams", `{"name":"second"}`)
	_, file := accountdatatest.Export(old.Server, alice)
	s := serve(t, serving{empty: true})
	s.AddUser(erin, "Alice, moved")
	t.Cleanup(func() { limit.Keep(nil) })
	limit.Keep(func(tx *gorm.DB, account int64, _ []int64, k limit.Kind) (int64, int64, error) {
		if k.Key != "teams" {
			return 0, 0, nil
		}
		n, err := k.Count(tx, account)
		return 1, max(n-1, 0), err
	})
	done := accountdatatest.Import(s.Server, erin, file)
	if done.Import.Status != "done" || done.Counts()["Teams"] != 1 || done.Import.Counts.Tasks != 1 ||
		!strings.Contains(strings.Join(done.Import.Counts.Skipped, "\n"), `team "second" is left out, with its projects: You have reached your limit of teams (1).`) {
		t.Errorf("imported: %+v", done)
	}
	// With more places, a file made since brings the team that had none. The
	// one deleted here does not come back.
	limit.Keep(nil)
	list := s.ok(erin, http.MethodGet, "/teams", "")
	id, _ := field(list, "teams", 0, "id")
	version, _ := at(list, "teams", 0, "version").(float64)
	s.ok(erin, http.MethodDelete, "/teams/"+id+"?version="+quoted(int(version)), "")
	_, later := accountdatatest.Export(old.Server, alice)
	done = accountdatatest.Import(s.Server, erin, later)
	if names := each(s.ok(erin, http.MethodGet, "/teams", ""), "name", "teams"); !slices.Equal(names, []string{"second"}) ||
		!strings.Contains(strings.Join(done.Import.Counts.Skipped, "\n"), `team "core" is left out: an earlier file brought it in, and you left or deleted it here`) {
		t.Errorf("with more places, in %v: %+v", names, done)
	}
}

// Whatever fails in an import leaves nothing of it, and a file changed by hand
// is refused with the reason.
func TestServer_AnImportIsAllOrNothing(t *testing.T) {
	old, _, _ := moving(t)
	_, file := accountdatatest.Export(old.Server, alice)
	var data *addon.AccountData
	s := serve(t, serving{empty: true, parts: func(p *addon.Parts) { data = p.AccountData }})
	s.AddUser(erin, "Alice, moved")
	status, a := accountdatatest.Upload(s.Server, erin, accountdatatest.WithSection(file, "teams", `{"teams":[{"id":"x","name":"n"}]}`), true)
	if status != http.StatusUnprocessableEntity || !slices.Equal(a.Error.Reasons, []string{`team "n" has no id AgentRQ made`}) {
		t.Errorf("a file changed by hand: %d %+v", status, a)
	}
	if status, a := accountdatatest.Upload(s.Server, erin, accountdatatest.WithSection(file, "teams", `[]`), true); status != http.StatusUnprocessableEntity || !slices.Equal(a.Error.Reasons, []string{"the teams section cannot be read"}) {
		t.Errorf("another shape: %d %+v", status, a)
	}

	in := addon.AccountDataImport{AccountID: erin, PersonID: erin, Version: 1, Data: json.RawMessage(accountdatatest.Section(file, "teams"))}
	down := errors.New("down")
	tables := []any{&teammodel.Team{}, &teammodel.TeamMember{}, &teammodel.ImportedTeam{}, &teammodel.TeamWorkspace{}, &teammodel.TeamManagementActivity{}}
	for _, m := range tables {
		s.FailDB(func(op string, tx *gorm.DB) error {
			if name, ok := m.(interface{ TableName() string }); ok && op == "create" && tx.Statement.Table == name.TableName() {
				return down
			}
			return nil
		})
		err := s.db.Transaction(func(tx *gorm.DB) error { _, err := data.Write(tx, in); return err })
		s.FailDB(nil)
		if !errors.Is(err, down) {
			t.Errorf("%T failing: %v", m, err)
		}
		for _, left := range tables {
			var n int64
			if err := s.db.Model(left).Count(&n).Error; err != nil || n != 0 {
				t.Errorf("%T failing left %d of %T, %v", m, n, left, err)
			}
		}
	}
	s.FailDB(func(op string, tx *gorm.DB) error { return down })
	_, err := data.Export(context.Background(), erin)
	s.FailDB(nil)
	if !errors.Is(err, down) {
		t.Errorf("an export with no database: %v", err)
	}
}
