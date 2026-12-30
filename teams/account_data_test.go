// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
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
	if len(p.DataFiles) != 1 || kind.Kind != "team" || kind.Version != 1 || kind.PerDay != 50 || kind.Name == "" || kind.Where == "" {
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

// Whoever imports a team is alone in a new one, sees before all that comes in,
// and has their own workspaces shared with it once their account is here too, in
// either order. The same file never makes a second team.
func TestServer_ATeamMoves(t *testing.T) {
	old, site, team, _ := movingWith(t)
	var place teammodel.TeamWorkspace
	if err := old.db.Take(&place, "name = ?", "site").Error; err != nil {
		t.Fatal(err)
	}
	old.ok(bob, http.MethodPost, "/teams/"+team+"/team-workspaces/"+b62(place.ID)+"/skills", `{"content":`+quoted(md("ship", "The team's."))+`}`)
	_, file := accountdatatest.ExportKind(old.Server, alice, "team", team)
	_, account := accountdatatest.Export(old.Server, alice)

	s := serve(t, serving{empty: true})
	s.AddUser(erin, "Alice, moved")
	s.AddUser(dave, "Dave")
	file = strings.Replace(file, "alice@example.com", "ALICE, moved@Example.com", 1)
	status, checked := accountdatatest.UploadKind(s.Server, erin, "team", file, false)
	if status != http.StatusOK || !slices.Equal(checked.Shown("Team"), []string{`"core", a new team with you alone in it`}) || !strings.Contains(strings.Join(checked.Shown("You in this file"), ""), `"Alice"`) ||
		len(checked.Import.Counts.AgentTexts) == 0 || !strings.Contains(quoted(checked), "The team's.") || len(checked.Import.AddOnNotes) != 1 || !strings.Contains(checked.Import.AddOnNotes[0].Text, teamentity.ImportOrder) {
		t.Fatalf("checked: %d %s", status, quoted(checked))
	}
	var teams int64
	if err := s.db.Model(&teammodel.Team{}).Count(&teams).Error; err != nil || teams != 0 {
		t.Fatalf("the check made %d teams, %v", teams, err)
	}
	done := accountdatatest.ImportKind(s.Server, erin, "team", file)
	if done.Import.Status != "done" || done.Counts()["Teams"] != 1 || done.Counts()["Team skills"] != 2 {
		t.Fatalf("imported: %s", quoted(done))
	}
	list := s.ok(erin, http.MethodGet, "/teams", "")
	id, _ := field(list, "teams", 0, "id")
	if at(list, "teams", 1) != nil || at(list, "teams", 0, "name") != "core" || id == team {
		t.Fatalf("Erin's teams are %v", list)
	}
	if members := s.ok(erin, http.MethodGet, "/teams/"+id+"/members", ""); at(members, "members", 1) != nil || strings.Contains(quoted(members), "bob") {
		t.Errorf("somebody came with the file: %v", members)
	}
	acts := s.ok(erin, http.MethodGet, "/teams/"+id+"/activities", "")
	if at(acts, "activities", 0, "action") != "team.imported" {
		t.Errorf("the team's activity is %v", acts)
	}
	// The skill's file is in this server's store, under the skill's own rows.
	var skill teammodel.TeamSkillFile
	if err := s.db.Take(&skill, "skill_id IN (?)", s.db.Model(&teammodel.TeamSkill{}).Select("id").Where("name = ?", "ship")).Error; err != nil {
		t.Fatal(err)
	}
	if text, err := s.files.Load(skill.StorageID); err != nil || !strings.Contains(string(text), "The team's.") {
		t.Errorf("the skill is %q, %v", text, err)
	}

	// Her account, and then the same file, connect what was missing.
	if done := accountdatatest.Import(s.Server, erin, account); done.Import.Status != "done" {
		t.Fatalf("the account: %+v", done)
	}
	done = accountdatatest.ImportKind(s.Server, erin, "team", file)
	if done.Import.Status != "done" || done.Counts()["Teams"] != 0 || done.Counts()["Workspaces of yours shared with the team"] != 1 {
		t.Fatalf("imported again: %s", quoted(done))
	}
	var shares []teammodel.WorkspaceShare
	if err := s.db.Find(&shares).Error; err != nil || len(shares) != 1 || shares[0].UserID != erin || !shares[0].HideMemory || shares[0].HideTasks || b62(shares[0].WorkspaceID) == site {
		t.Errorf("shared %+v, %v", shares, err)
	}
	if err := s.db.Model(&teammodel.Team{}).Count(&teams).Error; err != nil || teams != 1 {
		t.Errorf("there are %d teams, %v", teams, err)
	}
	lines := slices.DeleteFunc(s.Log(), func(l map[string]any) bool { return l["action"] != "team.import" })
	if len(lines) != 2 || lines[0]["user_id"] != b62(erin) || lines[0]["account_id"] != b62(erin) || lines[0]["team_id"] != id || lines[0]["new"] != true || lines[1]["new"] != false ||
		lines[0]["job_id"] == "" || lines[0]["sha256"] == "" || strings.Contains(quoted(lines), "example.com") || strings.Contains(quoted(lines), "core") {
		t.Errorf("logged %s", quoted(lines))
	}
	// Somebody else, of no organization with her, gets a team of their own, and
	// is not told of hers.
	status, checked = accountdatatest.UploadKind(s.Server, dave, "team", file, false)
	if status != http.StatusOK || !slices.Equal(checked.Shown("Team"), []string{`"core", a new team with you alone in it`}) || checked.Shown("You in this file") != nil || strings.Contains(quoted(checked), "moved") {
		t.Errorf("Dave's check: %d %s", status, quoted(checked))
	}
}

// Whoever a file names comes in by an invitation alone, and what they did is
// linked to them as they join. The log says who joined by which import, and has
// no address.
func TestServer_WhomATeamsFileNamesIsInvited(t *testing.T) {
	old, _, team, _ := movingWith(t)
	_, file := accountdatatest.ExportKind(old.Server, alice, "team", team)
	file = strings.NewReplacer("Bob Builder@example.com", "bob@example.com", "bob builder@example.com", "bob@example.com").Replace(file)
	s := serve(t, serving{empty: true})
	s.AddUser(erin, "Erin")
	s.AddUser(dave, "bob") // with the address Bob had
	if done := accountdatatest.ImportKind(s.Server, erin, "team", file); done.Import.Status != "done" {
		t.Fatalf("imported: %s", quoted(done))
	}
	id, _ := field(s.ok(erin, http.MethodGet, "/teams", ""), "teams", 0, "id")
	listed := s.ok(erin, http.MethodGet, "/teams/"+id+"/invitations", "")
	if at(listed, "imported", 1, "email") != "bob@example.com" || at(listed, "imported", 1, "work") != "nothing in the projects" || at(listed, "imported", 2) != nil || at(listed, "invitations", 0) != nil {
		t.Fatalf("the team's invitations are %v", listed)
	}
	if mine := s.ok(dave, http.MethodGet, "/invitations", ""); at(mine, "invitations", 0) != nil {
		t.Errorf("before anybody invites him he has %v", mine)
	}
	invited := s.ok(erin, http.MethodPost, "/teams/"+id+"/invitations", `{"email":"bob@example.com","version":`+fmt.Sprint(at(listed, "version"))+`}`)
	_, token, _ := strings.Cut(fmt.Sprint(at(invited, "link")), "#")
	mine := s.ok(dave, http.MethodPost, "/invitations/preview", `{"token":`+quoted(token)+`}`)
	if at(mine, "imported", "name") != "Bob Builder" {
		t.Errorf("his invitation is %v", mine)
	}
	s.ok(dave, http.MethodPost, "/invitations/accept", `{"token":`+quoted(token)+`}`)
	if listed := s.ok(erin, http.MethodGet, "/teams/"+id+"/invitations", ""); at(listed, "imported", 1) != nil {
		t.Errorf("once he joined, still named are %v", listed)
	}
	by := map[any]map[string]any{}
	for _, l := range s.Log() {
		by[l["action"]] = l
		if strings.Contains(quoted(l), "example.com") {
			t.Errorf("an address is in the log: %v", l)
		}
	}
	job := by["team.import"]["job_id"]
	linked := by["team.import.link"]
	if job == nil || by["team.import"]["matched"] != float64(0) || by["team.invitation.create"]["job_id"] != job || by["team.invitation.create"]["matched_account_id"] != nil || by["team.invitation.accept"]["job_id"] != job ||
		linked["job_id"] != job || linked["account_id"] != b62(dave) || linked["imported_by"] != b62(erin) || linked["team_id"] != id || linked["issues"] != float64(0) {
		t.Errorf("logged %v", by)
	}
}

// What a file claims never gives anybody anything: a refused one leaves nothing,
// an import that fails leaves no files, and the log says why it is not in.
func TestServer_ATeamThatIsNotImported(t *testing.T) {
	old, _, team, _ := movingWith(t)
	_, file := accountdatatest.ExportKind(old.Server, alice, "team", team)
	parts := &addon.Parts{}
	s := serve(t, serving{empty: true, parts: dataFile(parts)})
	s.AddUser(erin, "Erin")
	kind := parts.DataFiles[0]
	if err := kind.MayImport(t.Context(), addon.DataFileQuery{AccountID: erin, Of: 7}); !errors.Is(err, addon.ErrNotFound) {
		t.Errorf("into a team by its address: %v", err)
	}
	if status, a := accountdatatest.UploadKind(s.Server, erin, "team", strings.Replace(file, `"name":"core"`, `"name":""`, 1), false); status != http.StatusUnprocessableEntity || len(a.Error.Reasons) != 1 {
		t.Errorf("a team without a name: %d %+v", status, a)
	}
	shapeless := addon.DataFileImport{DataFileQuery: addon.DataFileQuery{AccountID: erin}, Data: json.RawMessage(`[]`)}
	_, check := kind.Check(s.db, shapeless)
	_, write := kind.Write(s.db, shapeless)
	stored, store := kind.Store(t.Context(), shapeless)
	kind.Drop(t.Context(), shapeless.DataFileQuery, stored)
	for name, err := range map[string]error{"check": check, "write": write, "store": store} {
		if !errors.As(err, new(*addon.Refusal)) {
			t.Errorf("%s of what is no team: %v", name, err)
		}
	}
	s.FailDB(func(op string, tx *gorm.DB) error {
		if op == "create" && tx.Statement.Table == "addon_teams_teams" {
			return errors.New("row core")
		}
		return nil
	})
	done := accountdatatest.ImportKind(s.Server, erin, "team", file)
	s.FailDB(nil)
	if done.Import.Status != "failed" {
		t.Fatalf("with no team written: %+v", done)
	}
	lines := slices.DeleteFunc(s.Log(), func(l map[string]any) bool { return l["action"] != "team.import" })
	if len(lines) != 1 || lines[0]["outcome"] != "failure" || lines[0]["reason"] == "" || lines[0]["account_id"] != b62(erin) || strings.Contains(quoted(lines), "core") {
		t.Errorf("logged %s", quoted(lines))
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
	if err != nil || len(notes) != 2 || notes[1].Text != teamentity.ImportOrder || !strings.Contains(notes[0].Text, `"core"`) || notes[0].Link != "/teams/"+team+"/settings?tab=data" {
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
