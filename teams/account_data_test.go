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
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

const erin = int64(482467435371298820)

// moving is a server where Alice, who made everything by the server's own
// routes, is in a team with Bob: her workspace site and her doc are shared
// with it, and so is Bob's workspace.
func moving(t *testing.T, parts func(*addon.Parts)) (s *served, site, team string) {
	t.Helper()
	s = serve(t, serving{empty: true, parts: parts})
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

// dataFile is the kind of file Teams owns, of the server serve starts with it.
func dataFile(into *addon.Parts) func(*addon.Parts) { return func(p *addon.Parts) { *into = *p } }

// movingWith is moving, with what Teams gave the server.
func movingWith(t *testing.T) (s *served, site, team string, p *addon.Parts) {
	t.Helper()
	p = &addon.Parts{}
	s, site, team = moving(t, dataFile(p))
	return s, site, team, p
}

// A team's file has all of the team, whoever's it is, with the addresses of
// its members, and nothing from outside of it.
func TestServer_ATeamHasAFileOfItsOwn(t *testing.T) {
	s, site, team, p := movingWith(t)
	kind, id := p.DataFiles[0], accountdata.ParseID(team)
	if len(p.DataFiles) != 1 || kind.Kind != "team" || kind.Version != 1 || kind.PerDay != 10 || kind.Name == "" || kind.Where == "" {
		t.Fatalf("Teams' files are %+v", p.DataFiles)
	}
	var place teammodel.TeamWorkspace
	if err := s.db.Take(&place, "name = ?", "site").Error; err != nil {
		t.Fatal(err)
	}
	s.ok(bob, http.MethodPost, "/teams/"+team+"/team-workspaces/"+b62(place.ID)+"/skills", `{"content":`+quoted(md("ship", "The team's."))+`}`)

	ctx, q := t.Context(), addon.DataFileQuery{AccountID: alice, PersonID: alice, Of: id}
	if err := kind.MayExport(ctx, q); err != nil {
		t.Errorf("a member may not export: %v", err)
	}
	for name, not := range map[string]addon.DataFileQuery{"somebody not in it": {AccountID: dave, PersonID: dave, Of: id}, "a team that is not": {AccountID: alice, PersonID: alice, Of: 404}} {
		if err := kind.MayExport(ctx, not); !errors.Is(err, addon.ErrNotFound) {
			t.Errorf("%s may export: %v", name, err)
		}
		f := &accountdatatest.File{}
		if _, err := kind.Export(ctx, not, f); !errors.Is(err, addon.ErrNotFound) || len(f.Names()) != 0 {
			t.Errorf("%s exports %s, %v", name, f.Data(), err)
		}
	}
	f := &accountdatatest.File{}
	notes, err := kind.Export(ctx, q, f)
	if err != nil || len(notes) != 0 {
		t.Fatalf("exported with %v, %v", notes, err)
	}
	for _, want := range []string{b62(alice), b62(bob), "alice@example.com", "bob builder@example.com", site, shop(t, s), "Alice's mission", "The team's.", "About deploy.", `"openInvitations":1`} {
		if !strings.Contains(f.Data(), want) {
			t.Errorf("the file does not have %q: %s", want, f.Data())
		}
	}
	for _, others := range []string{"carol@", "tokenhash", "bobs-secret", "daves-own", b62(dave), "Alice's task", `"markdown"`} {
		if strings.Contains(f.Data(), others) {
			t.Errorf("the file has %q: %s", others, f.Data())
		}
	}

	// By its route too, which whoever is not in the team does not find.
	if status, file := accountdatatest.ExportKind(s.Server, alice, "team", team); status != http.StatusOK || !strings.HasPrefix(file, `{"kind":"team","version":1,`) || !strings.Contains(file, "bob builder@example.com") {
		t.Errorf("the route answers %d %s", status, file)
	}
	if status, file := accountdatatest.ExportKind(s.Server, dave, "team", team); status != http.StatusNotFound || strings.Contains(file, "core") {
		t.Errorf("the route answers somebody not in the team %d %s", status, file)
	}

	// Its members read of it in the team's activity, and the log has it.
	acts := s.ok(bob, http.MethodGet, "/teams/"+team+"/activities", "")
	if at(acts, "activities", 0, "action") != "team.exported" || at(acts, "activities", 0, "actor", "userId") != b62(alice) || at(acts, "activities", 0, "details", "addresses") != "2" {
		t.Errorf("the team's activity is %v", acts)
	}
	s.FailDB(func(op string, tx *gorm.DB) error {
		if op == "create" && tx.Statement.Table == "addon_teams_management_activities" {
			return errors.New("row alice@example.com")
		}
		return nil
	})
	status, _ := accountdatatest.ExportKind(s.Server, alice, "team", team)
	s.FailDB(nil)
	if status != http.StatusInternalServerError {
		t.Errorf("an export its team cannot be told of answers %d", status)
	}
	lines := slices.DeleteFunc(s.Log(), func(l map[string]any) bool { return l["action"] != "team.export" || l["reason"] == "not_found" })
	if len(lines) != 2 || lines[0]["audit"] != 1.0 || lines[0]["user_id"] != b62(alice) || lines[0]["team_id"] != team || lines[0]["account_id"] != b62(alice) || lines[0]["sha256"] == "" || lines[0]["addresses"] != 2.0 || lines[0]["projects"] != 0.0 ||
		lines[1]["outcome"] != "failure" || lines[1]["reason"] != "error" || strings.Contains(quoted(lines), "example.com") {
		t.Errorf("logged %v", lines)
	}
}

// A skill whose files are lost stays out, and the person is told.
func TestServer_ATeamsFileSaysWhatIsMissing(t *testing.T) {
	s, _, team, p := movingWith(t)
	var place teammodel.TeamWorkspace
	if err := s.db.Take(&place, "name = ?", "site").Error; err != nil {
		t.Fatal(err)
	}
	s.ok(alice, http.MethodPost, "/teams/"+team+"/team-workspaces/"+b62(place.ID)+"/skills", `{"content":`+quoted(md("ship", "The team's."))+`}`)
	var key string
	if err := s.db.Model(&teamrepo.SkillFile{}).Where("skill_id IN (?)", s.db.Model(&teammodel.TeamSkill{}).Select("id").Where("name = ?", "ship")).Pluck("storage_id", &key).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.files.Delete(key); err != nil {
		t.Fatal(err)
	}
	f := &accountdatatest.File{}
	notes, err := p.DataFiles[0].Export(t.Context(), addon.DataFileQuery{AccountID: alice, Of: accountdata.ParseID(team)}, f)
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0].Text, `"ship"`) || f.Records()["skills"] != 1 {
		t.Errorf("exported %v with %+v, %v", f.Records(), notes, err)
	}
}

// Until a server imports teams, it takes none.
func TestServer_NoTeamIsImportedYet(t *testing.T) {
	_, _, _, p := movingWith(t)
	kind, refused := p.DataFiles[0], new(addon.Refusal)
	_, check := kind.Check(nil, addon.DataFileImport{})
	_, write := kind.Write(nil, addon.DataFileImport{})
	for name, err := range map[string]error{"may": kind.MayImport(t.Context(), addon.DataFileQuery{}), "check": check, "write": write} {
		if !errors.As(err, &refused) || refused.Status != http.StatusNotImplemented {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An account's file has its teams by name alone, says so before and after, and
// what its workspaces were called is kept for the team's file.
func TestServer_AnAccountsFileNamesItsTeams(t *testing.T) {
	old, site, team, p := movingWith(t)
	status, file := accountdatatest.Export(old.Server, alice)
	if section := accountdatatest.Section(file, "teams"); status != http.StatusOK || section != `{"teams":[{"id":"`+team+`","name":"core"}]}` {
		t.Fatalf("exported %d %s", status, section)
	}
	notes, err := p.ExportNotes(t.Context(), alice, alice)
	if err != nil || len(notes) != 1 || !strings.Contains(notes[0].Text, `"core"`) || notes[0].Link != "/teams/"+team+"/settings?tab=data" {
		t.Errorf("before the export it says %+v, %v", notes, err)
	}
	if notes, err := p.ExportNotes(t.Context(), erin, erin); err != nil || len(notes) != 0 {
		t.Errorf("somebody in no team is told %+v, %v", notes, err)
	}

	s := serve(t, serving{empty: true})
	s.AddUser(erin, "Alice, moved")
	status, checked := accountdatatest.Upload(s.Server, erin, file, false)
	if said := checked.Import.AddOnNotes; status != http.StatusOK || len(said) != 1 || !strings.Contains(said[0].Text, `1 team is in this file only by name: "core"`) {
		t.Fatalf("checked: %d %+v", status, checked)
	}
	var kept []teammodel.ImportedWorkspace
	if err := s.db.Find(&kept).Error; err != nil || len(kept) != 0 {
		t.Errorf("the check kept %v, %v", kept, err)
	}
	if done := accountdatatest.Import(s.Server, erin, file); done.Import.Status != "done" {
		t.Fatalf("imported: %+v", done)
	}
	id, _ := field(s.ok(erin, http.MethodGet, "/workspaces", ""), "workspaces", 0, "id")
	if err := s.db.Find(&kept).Error; err != nil || len(kept) != 1 || kept[0] != (teammodel.ImportedWorkspace{UserID: erin, FileWorkspaceID: accountdata.ParseID(site), WorkspaceID: accountdata.ParseID(id)}) {
		t.Errorf("kept %+v for the workspace %s, %v", kept, id, err)
	}
	if list := s.ok(erin, http.MethodGet, "/teams", ""); at(list, "teams", 0) != nil {
		t.Errorf("a team came with the account: %v", list)
	}
}

// A file changed by hand is refused with the reason, and what fails is an
// error.
func TestServer_AnAccountsSectionFails(t *testing.T) {
	s, _, _, p := movingWith(t)
	_, file := accountdatatest.Export(s.Server, alice)
	s.AddUser(erin, "Erin")
	if status, a := accountdatatest.Upload(s.Server, erin, accountdatatest.WithSection(file, "teams", `[]`), true); status != http.StatusUnprocessableEntity || !slices.Equal(a.Error.Reasons, []string{"the teams section cannot be read"}) {
		t.Errorf("another shape: %d %+v", status, a)
	}
	if _, err := p.AccountData.Write(s.db, addon.AccountDataImport{Data: json.RawMessage(`[]`)}); !errors.As(err, new(*addon.Refusal)) {
		t.Errorf("written: %v", err)
	}
	down := errors.New("down")
	s.FailDB(func(string, *gorm.DB) error { return down })
	defer s.FailDB(nil)
	_, section := p.AccountData.Export(context.Background(), alice)
	_, notes := p.ExportNotes(context.Background(), alice, alice)
	if !errors.Is(section, down) || !errors.Is(notes, down) {
		t.Errorf("with no database: %v, %v", section, notes)
	}
}
