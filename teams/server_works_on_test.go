// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/internal/worksontest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// Carol works in Alice's account.
const carol = int64(482467435371298820)

// as is what carol, working on alice's account, is answered.
func (s *served) as(method, path, body string) (int, any, string) {
	s.t.Helper()
	status, raw := worksontest.Call(s.t, s.Server, carol, alice, method, path, body)
	var v any
	_ = json.Unmarshal([]byte(raw), &v)
	return status, v, raw
}

// Somebody working in another account works with that account's teams, and
// the team's log names them. What is addressed to them stays theirs, and they
// can make nothing there that would go on after they stopped.
func TestServer_SomebodyWorkingInAnotherAccount(t *testing.T) {
	s := serve(t, serving{members: map[int64]int64{carol: alice}})
	s.AddUser(carol, "Carol")
	ok := func(method, path, body string) any {
		t.Helper()
		status, v, raw := s.as(method, path, body)
		if status/100 != 2 {
			t.Fatalf("%s %s answered %d %s", method, path, status, raw)
		}
		return v
	}
	refused := func(method, path, body, message string) {
		t.Helper()
		status, v, raw := s.as(method, path, body)
		if status != http.StatusForbidden || at(v, "error", "reason") != "ownAccountOnly" || at(v, "error", "message") != message {
			t.Errorf("%s %s answered %d %s", method, path, status, raw)
		}
	}
	team := "/teams/" + b62(core)
	version := func() string {
		t.Helper()
		return quoted(at(s.ok(alice, "GET", team, ""), "version"))
	}
	type row struct {
		Action      string
		ActorUserID int64
		ByUserID    int64
	}
	log := func() []row {
		t.Helper()
		var rows []row
		if err := s.db.Model(&teammodel.TeamManagementActivity{}).Select("action, actor_user_id, by_user_id").Order("created_at, id").Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		return rows
	}

	// The account's teams and members; the account's row is marked.
	if ids := each(ok("GET", "/teams", ""), "id", "teams"); !slices.Equal(ids, []string{b62(core)}) {
		t.Errorf("teams = %v", ids)
	}
	members := ok("GET", team+"/members", "")
	for i, id := range each(members, "userId", "members") {
		if you := at(members, "members", i, "you") == true; you != (id == b62(alice)) {
			t.Errorf("member %s: you = %v", id, you)
		}
	}
	if at(members, "elsewhere") != true {
		t.Errorf("members = %v", members)
	}
	own := s.ok(alice, "GET", team+"/members", "")
	if at(own, "elsewhere") != nil {
		t.Errorf("alice's members = %v", own)
	}

	// What they change is the account's, and the log says who did it.
	ok("PATCH", team, `{"name":"kernel","version":`+version()+`}`)
	ok("DELETE", "/workspaces/"+b62(alpha)+"/shares/"+b62(core)+"?version="+version(), "")
	ok("PUT", "/workspaces/"+b62(alpha)+"/shares/"+b62(core), `{"version":`+version()+`}`)
	rows := log()
	if len(rows) < 3 {
		t.Fatalf("log = %+v", rows)
	}
	for _, r := range rows {
		if r.ActorUserID != alice || r.ByUserID != carol {
			t.Errorf("logged %+v, want alice's, by carol", r)
		}
	}
	activities := ok("GET", team+"/activities", "")
	for _, name := range each(activities, "actor", "activities") {
		if name == "" {
			t.Errorf("activities = %v", activities)
		}
	}
	if got := at(activities, "activities", 0, "actor", "userId"); got != b62(carol) {
		t.Errorf("actor = %v, want carol", got)
	}
	if got := at(activities, "activities", 0, "actor", "name"); got != "Carol" {
		t.Errorf("actor's name = %v", got)
	}
	s.ok(alice, "PATCH", team, `{"name":"core","version":`+version()+`}`)
	rows = log()
	if last := rows[len(rows)-1]; last.ActorUserID != alice || last.ByUserID != 0 {
		t.Errorf("alice's own change logged %+v", last)
	}

	// An invitation admits an account for good, and a sync sends skills where
	// they choose: neither is made here.
	before := len(log())
	refused("POST", team+"/invitations", `{"email":"carol.other@example.com","version":`+version()+`}`, "only somebody working in their own account can invite people")
	refused("PUT", syncPath(backend), `{"provider":"github","repo":"carol/copy","version":`+version()+`}`, "only somebody working in their own account can set up Git sync")
	var invitations, syncs int64
	if err := s.db.Model(&teammodel.TeamInvitation{}).Count(&invitations).Error; err != nil || invitations != 0 {
		t.Errorf("%d invitations, %v", invitations, err)
	}
	if err := s.db.Model(&teammodel.TeamWorkspaceGitSync{}).Count(&syncs).Error; err != nil || syncs != 0 {
		t.Errorf("%d syncs, %v", syncs, err)
	}
	if got := len(log()); got != before {
		t.Errorf("a refusal was logged: %d, then %d", before, got)
	}

	// An invitation to their own address is theirs, wherever they work: they
	// see it and may decline it here, and accept it from their own account.
	invite := func() string {
		t.Helper()
		v := at(s.ok(dave, "GET", "/teams/"+b62(ops), ""), "version")
		invited := s.ok(dave, "POST", "/teams/"+b62(ops)+"/invitations", `{"email":"carol@example.com","version":`+quoted(v)+`}`)
		id, _ := at(invited, "invitation", "id").(string)
		return id
	}
	id := invite()
	mine := ok("GET", "/invitations", "")
	if got := each(mine, "id", "invitations"); !slices.Equal(got, []string{id}) {
		t.Errorf("invitations = %v, want %s", mine, id)
	}
	refused("POST", "/invitations/"+id+"/accept", "", "switch to your own account to accept this invitation")
	ok("POST", "/invitations/"+id+"/decline", "")
	rows = log()
	if last := rows[len(rows)-1]; last.ActorUserID != carol || last.ByUserID != 0 {
		t.Errorf("carol's decline logged %+v", last)
	}
	s.ok(carol, "POST", "/invitations/"+invite()+"/accept", "")
	if got := each(s.ok(carol, "GET", "/teams", ""), "name", "teams"); !slices.Equal(got, []string{"ops"}) {
		t.Errorf("carol's own teams = %v", got)
	}

	// Sharing with a team they are not in is the account's to do. In a team
	// they are in themself, they would read it still after they stopped.
	doc, _ := at(s.ok(alice, "POST", "/pano", `{"title":"plan","markdown":"x"}`), "doc", "id").(string)
	share := "/workspaces/" + b62(gamma) + "/shares/" + b62(core)
	ok("PUT", share, `{"version":`+version()+`}`)
	ok("DELETE", share+"?version="+version(), "")
	s.rows(&teammodel.TeamMember{ID: 90, TeamID: core, UserID: carol})
	const mineToo = "you are in this team yourself, so only somebody working in their own account can share with it"
	s.keep(alpha, "skill://lint", md("lint", "Lint it."))
	give, theTeams := "/workspaces/"+b62(alpha)+"/skills/lint/give", `{"teamWorkspaceId":"`+b62(backend)+`"}`
	// Shared again above, alpha is in a team workspace of its own name.
	if err := s.db.Model(&teammodel.WorkspaceShare{}).Where("workspace_id = ?", alpha).UpdateColumn("team_workspace_id", backend).Error; err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{
		{"PUT", share, `{"version":` + version() + `}`},
		{"PUT", "/pano/" + doc + "/shares/" + b62(core), `{"version":` + version() + `}`},
		{"POST", give, theTeams},
	} {
		if status, v, raw := s.as(c[0], c[1], c[2]); status != http.StatusUnprocessableEntity || at(v, "error", "message") != mineToo {
			t.Errorf("%s %s answered %d %s", c[0], c[1], status, raw)
		}
	}
	// The skill is still the account's, which gives it itself.
	s.ok(alice, "POST", give, theTeams)
	var shares, docs int64
	if err := s.db.Model(&teammodel.WorkspaceShare{}).Where("workspace_id = ?", gamma).Count(&shares).Error; err != nil || shares != 0 {
		t.Errorf("%d shares of gamma, %v", shares, err)
	}
	if err := s.db.Model(&teammodel.PanoDocShare{}).Count(&docs).Error; err != nil || docs != 0 {
		t.Errorf("%d shared docs, %v", docs, err)
	}

	// Leaving for the account ends the account's membership, which the log
	// says, and who did it.
	ok("POST", team+"/leave", `{"version":`+version()+`}`)
	latest := at(s.ok(bob, "GET", team+"/activities", ""), "activities", 0)
	if at(latest, "action") != "member.removed" || at(latest, "actor", "userId") != b62(carol) || at(latest, "targetUser", "userId") != b62(alice) {
		t.Errorf("the log reads %v", latest)
	}
}
