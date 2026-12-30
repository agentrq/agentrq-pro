// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountid_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// An account emptied while its person stays: what the add-ons that hold a
// person's work keep of it. Each of their tables has rows of two accounts,
// each alone in one team and both in a third.

// emptying are the add-ons whose tables the test fills, true, and those that
// hold none of an account's work, false. A new add-on says here which it is.
var emptying = map[string]bool{
	"teams": true, "projects": true, "webhook": true,
	"authn": false, "authz": false, "limits": false, "stripe": false,
}

const (
	alice                    = int64(482467435371298819)
	alices, bobs, everyone   = int64(1), int64(2), int64(3)
	aliceSpace, bobSpace     = int64(100), int64(200)
	aliceBlocks, bobsBlocks  = int64(1000), int64(2000)
	aliceShares, bobsShares  = int64(3000), int64(4000)
	teamsRows, accountsAlice = int64(5000), int64(6000)
	accountsBob              = int64(7000)
)

// whose is what an account has beside the add-ons' rows, on the server.
type whose struct {
	account, other        int64
	workspace, doc        int64
	aloneTask, sharedTask int64
}

// fate is what becomes of a row when its account is emptied.
type fate int

const (
	stays fate = iota
	goes
	// follows stays, and is worked out again without what went.
	follows
)

// placed is a row for a table, with the columns that matter to it.
type placed struct {
	table string
	id    string // its key's column
	set   map[string]any
	fate  fate
}

// What a member's rows in a team name of one another, after their first id.
const (
	backend = 1 + iota
	skill
	file
	project
	issue
	worked
	member // No log line has it: the one of a team that ends takes it.
)

// inTeam are the rows a member has in a team, their ids from first, and what
// becomes of each while the team has others in it.
func inTeam(w whose, team, task, first int64) []placed {
	at := func(n int64) int64 { return first + n }
	row := func(table string, f fate, n int64, more map[string]any) placed {
		set := map[string]any{"id": at(n), "team_id": team}
		maps.Copy(set, more)
		return placed{table: table, id: "id", set: set, fate: f}
	}
	noTeam := func(p placed) placed { delete(p.set, "team_id"); return p }
	return []placed{
		row("addon_teams_members", stays, member, map[string]any{"user_id": w.account}),
		row("addon_teams_invitations", stays, 0, nil),
		row("addon_teams_workspaces", stays, backend, nil),
		noTeam(row("addon_teams_skills", stays, skill, map[string]any{"team_workspace_id": at(backend)})),
		noTeam(row("addon_teams_skill_files", stays, file, map[string]any{"skill_id": at(skill), "storage_id": fmt.Sprintf("t-%d", first)})),
		row("addon_teams_workspace_shares", goes, 0, map[string]any{"workspace_id": w.workspace, "team_workspace_id": at(backend)}),
		{table: "addon_teams_organization_teams", id: "file_team_id", set: map[string]any{"organization_id": w.account, "file_team_id": at(0), "team_id": team}},
		{table: "addon_teams_imported_workspaces", id: "file_workspace_id", set: map[string]any{"user_id": w.account, "file_workspace_id": at(0), "workspace_id": w.workspace}, fate: goes},
		// What they did in a file they joined from: a later file asks anew.
		row("addon_teams_imported_members", goes, 0, map[string]any{"file_id": at(0), "user_id": w.account}),
		row("addon_teams_pano_doc_shares", goes, 0, map[string]any{"doc_id": w.doc}),
		noTeam(row("addon_teams_skill_choices", goes, 0, map[string]any{"skill_id": at(skill), "workspace_id": w.workspace})),
		row("addon_teams_workspace_git_syncs", goes, 0, map[string]any{"team_workspace_id": at(backend)}),
		// The log names their own things in one line, and not in the other.
		row("addon_teams_management_activities", goes, 0, map[string]any{"action": teammodel.TeamActivityWorkspaceShared, "target_workspace_id": w.workspace}),
		row("addon_teams_management_activities", stays, 1, map[string]any{"action": teammodel.TeamActivitySkillCreated}),

		// They stay a member, so what they lead and are to do stays theirs.
		row("addon_projects_projects", stays, project, nil),
		row("addon_projects_project_milestones", stays, 0, map[string]any{"project_id": at(project)}),
		row("addon_projects_project_links", stays, 0, map[string]any{"project_id": at(project), "kind": 6}),
		row("addon_projects_project_links", goes, 1, map[string]any{"project_id": at(project), "kind": 5, "target_id": w.doc}),
		row("addon_projects_project_workspaces", goes, 0, map[string]any{"project_id": at(project), "workspace_id": w.workspace}),
		row("addon_projects_issues", stays, issue, map[string]any{"project_id": at(project), "task_id": 0}),
		row("addon_projects_issues", follows, worked, map[string]any{"project_id": at(project), "task_id": task}),
		row("addon_projects_issue_activities", stays, 0, map[string]any{"issue_id": at(issue)}),
		row("addon_projects_issue_links", stays, 0, map[string]any{"issue_id": at(issue), "kind": 6}),
		row("addon_projects_issue_links", goes, 1, map[string]any{"issue_id": at(issue), "kind": 1, "target_id": task}),
		{table: "addon_projects_issue_blockers", id: "issue_id", set: map[string]any{"team_id": team, "issue_id": at(issue), "blocker_id": at(worked)}},
		{table: "addon_projects_issue_tasks", id: "task_id", set: map[string]any{"task_id": task, "issue_id": at(worked)}, fate: goes},
	}
}

// ofTeam are a team's own rows, whoever is in it.
func ofTeam(team int64) []placed {
	return []placed{
		{table: "addon_teams_teams", id: "id", set: map[string]any{"id": team}},
		{table: "addon_projects_team_keys", id: "team_id", set: map[string]any{"team_id": team}},
		{table: "addon_teams_imported_rows", id: "file_id", set: map[string]any{"team_id": team, "file_id": team}},
		{table: "addon_projects_imported_rows", id: "file_id", set: map[string]any{"team_id": team, "file_id": team}},
		{table: "addon_projects_imported_choices", id: "row_id", set: map[string]any{"team_id": team, "row_id": team}},
		{table: "addon_projects_imported_people", id: "id", set: map[string]any{"team_id": team, "id": team}},
	}
}

// ofAccount are an account's rows that name no team.
func ofAccount(w whose, first int64) []placed {
	return []placed{
		{table: "addon_webhook_webhooks", id: "id", set: map[string]any{"id": first, "workspace_id": w.workspace}, fate: goes},
		{table: "addon_webhook_webhook_deliveries", id: "id", set: map[string]any{"id": first, "webhook_id": first}, fate: goes},
		{table: "addon_teams_memory_exclusions", id: "workspace_id", set: map[string]any{"workspace_id": w.workspace, "excluded_user_id": w.other}, fate: goes},
		// Of an address, which the account keeps.
		{table: "addon_teams_invitation_emails", id: "email_hash", set: map[string]any{"email_hash": fmt.Sprintf("hash-%d", first)}},
		// The server's: a start of it, and a file that is still to be deleted.
		{table: "addon_teams_starts", id: "id", set: map[string]any{"id": first}},
		{table: "addon_teams_deleted_files", id: "storage_id", set: map[string]any{"storage_id": fmt.Sprintf("old-%d", first)}},
	}
}

// emptied is the test's server.
type emptied struct {
	*servertest.Server
	models []any
	// expected are the rows of before that are left once Alice is emptied.
	before, expected map[string][]map[string]any
}

// emptier is an add-on that may empty an account.
func emptier() addon.AddOn {
	return addon.AddOn{Name: "emptier", Block: "emptier", Defaults: []byte("enabled: false\n"),
		Build: func(addon.Host) (addon.Parts, error) { return addon.Parts{}, nil }}
}

// has makes what an account has on the server: a workspace with two tasks,
// and a doc.
func (e *emptied) has(t *testing.T, account, other, workspace int64, name string) whose {
	t.Helper()
	e.AddUser(account, name)
	e.AddWorkspace(workspace, account, name)
	agent := e.Agent(account, workspace)
	for _, title := range []string{"one", "two"} {
		if text, refused := agent.Tool("task", "create", map[string]any{"title": title, "body": "work"}); refused {
			t.Fatal(text)
		}
	}
	if text, refused := agent.Tool("pano", "save", map[string]any{"title": "doc", "markdown": "words"}); refused {
		t.Fatal(text)
	}
	ids := func(table string, n int) []int64 {
		var ids []int64
		if err := e.DB().Table(table).Where("user_id = ?", account).Order("id").Pluck("id", &ids).Error; err != nil || len(ids) != n {
			t.Fatalf("%s of %s: %v, %v", table, name, ids, err)
		}
		return ids
	}
	tasks := ids("tasks", 2)
	return whose{account: account, other: other, workspace: workspace, doc: ids("pano_docs", 1)[0], aloneTask: tasks[0], sharedTask: tasks[1]}
}

// fill gives every table its rows, and works out what is left of them.
func (e *emptied) fill(t *testing.T) {
	t.Helper()
	db := e.DB()
	a, b := e.has(t, alice, bob, aliceSpace, "Alice"), e.has(t, bob, alice, bobSpace, "Bob")
	byTable := map[string]any{}
	for _, m := range e.models {
		s, err := accountid.Schema(db, m)
		if err != nil {
			t.Fatal(err)
		}
		byTable[s.Table] = m
	}
	var next int64
	filled := map[string]map[int64]bool{}
	gone := map[string]bool{}
	put := func(account int64, rows []placed, ends bool) {
		for _, p := range rows {
			m, ok := byTable[p.table]
			if !ok {
				t.Fatalf("no add-on has the table %s", p.table)
			}
			if err := seedRow(db, m, account, &next, p.set); err != nil {
				t.Fatal(err)
			}
			if filled[p.table] == nil {
				filled[p.table] = map[int64]bool{}
			}
			filled[p.table][account] = true
			if account == alice && (ends || p.fate == goes) {
				gone[keyOf(p.table, p.set[p.id])] = true
			}
		}
	}
	put(alice, append(ofTeam(alices), inTeam(a, alices, a.aloneTask, aliceBlocks)...), true)
	put(bob, append(ofTeam(bobs), inTeam(b, bobs, b.aloneTask, bobsBlocks)...), false)
	put(bob, ofTeam(everyone), false)
	put(alice, inTeam(a, everyone, a.sharedTask, aliceShares), false)
	put(bob, inTeam(b, everyone, b.sharedTask, bobsShares), false)
	put(alice, ofAccount(a, accountsAlice), false)
	put(bob, ofAccount(b, accountsBob), false)

	for table := range byTable {
		if !filled[table][alice] || !filled[table][bob] {
			t.Errorf("%s has no row here for each account: say in inTeam, ofTeam or ofAccount what becomes of it when an account is emptied", table)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	e.before = rowsOf(t, db, e.models)
	e.expected = map[string][]map[string]any{}
	for table, rows := range e.before {
		for _, r := range rows {
			if !gone[keyOf(table, r[keyColumn(table)])] {
				e.expected[table] = append(e.expected[table], r)
			}
		}
	}
}

func keyOf(table string, id any) string { return fmt.Sprint(table, " ", id) }

func keyColumn(table string) string {
	for _, p := range slices.Concat(ofTeam(0), inTeam(whose{}, 0, 0, 0), ofAccount(whose{}, 0)) {
		if p.table == table {
			return p.id
		}
	}
	return ""
}

// empty empties Alice's account, on this server.
func empty(s *servertest.Server) error {
	return s.Host("emptier").EmptyAccount(context.Background(), alice, func(*gorm.DB) error { return nil })
}

// wantLeft wants every row left that is to be, as it was, and no other but
// what the emptying writes: that the task is off the issue it worked on, and
// the file of the team that ended, which is still to be deleted.
func (e *emptied) wantLeft(t *testing.T) {
	t.Helper()
	const issues, history, files = "addon_projects_issues", "addon_projects_issue_activities", "addon_teams_deleted_files"
	after, want := rowsOf(t, e.DB(), e.models), maps.Clone(e.expected)
	took := func(rows map[string][]map[string]any, table string, those func(r map[string]any) bool) (out []map[string]any) {
		rows[table] = slices.DeleteFunc(slices.Clone(rows[table]), func(r map[string]any) bool {
			if those(r) {
				out = append(out, r)
				return true
			}
			return false
		})
		return out
	}
	followed := func(r map[string]any) bool { return r["id"] == aliceShares+worked }
	was, now := took(want, issues, followed), took(after, issues, followed)
	if len(was) != 1 || len(now) != 1 || now[0]["task_id"] != int64(0) || now[0]["assignee_user_id"] != alice || now[0]["team_id"] != everyone {
		t.Errorf("the issue Alice's task worked on is %v, was %v", now, was)
	}
	if lines := took(after, history, func(r map[string]any) bool { return r["issue_id"] == aliceShares+worked }); len(lines) == 0 {
		t.Error("its history does not say that the task is off it")
	}
	if noted := took(after, files, func(r map[string]any) bool { return r["storage_id"] == fmt.Sprintf("t-%d", aliceBlocks) }); len(noted) != 1 {
		t.Errorf("the file of the team that ended is noted %d times", len(noted))
	}
	if d := accountidtest.Diff(want, after); len(d) != 0 {
		t.Errorf("these rows are not as they should be\n%s", strings.Join(d, "\n"))
	}
}

// An emptied account takes its own rows from every table, and nobody else's:
// the teams it was alone in, and what it shared into the others, where it
// stays a member. One that fails changes nothing, a second server finishes it,
// both may do it at once, and again it finds nothing.
func TestAnEmptiedAccountTakesItsOwnRowsFromEveryTable(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		all, off := linked(t)
		maps.Copy(off, config)
		off["emptier"] = "enabled: true"
		for _, a := range all {
			if _, said := emptying[a.Name]; !said {
				t.Errorf("say in emptying whether %s holds an account's work", a.Name)
			}
		}
		held := slices.DeleteFunc(all, func(a addon.AddOn) bool { return !emptying[a.Name] })
		start := func() *servertest.Server {
			return servertest.Start(t, servertest.Options{Config: off,
				AddOns: append(slices.Clone(held), addontest.SignInAddOn(), addontest.AccountsAddOn(), emptier())})
		}
		e := &emptied{Server: start(), models: modelsOf(held)}
		second := start()
		e.fill(t)

		boom := errors.New("disk full")
		for _, a := range held {
			e.FailDB(func(op string, tx *gorm.DB) error {
				if op == "delete" && strings.HasPrefix(tx.Statement.Table, addon.TablePrefix(a.Name)) {
					return boom
				}
				return nil
			})
			err := empty(e.Server)
			e.FailDB(nil)
			if !errors.Is(err, boom) {
				t.Errorf("%s failing: the emptying gave %v", a.Name, err)
			}
			if d := accountidtest.Diff(e.before, rowsOf(t, e.DB(), e.models)); len(d) != 0 {
				t.Errorf("%s failing changed\n%s", a.Name, strings.Join(d, "\n"))
			}
		}

		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, s := range []*servertest.Server{second, e.Server} {
			wg.Go(func() { errs[i] = empty(s) })
		}
		wg.Wait()
		if err := errors.Join(errs...); err != nil {
			t.Fatal(err)
		}
		e.wantLeft(t)
		left := rowsOf(t, e.DB(), e.models)
		if err := empty(second); err != nil {
			t.Fatal(err)
		}
		if d := accountidtest.Diff(left, rowsOf(t, e.DB(), e.models)); len(d) != 0 {
			t.Errorf("emptied again, it changed\n%s", strings.Join(d, "\n"))
		}
	})
}
