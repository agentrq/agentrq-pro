// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"testing"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// A team workspace's sync names no account in what it pushes, so root's new
// id leaves its fingerprint as it was, and the next sync has nothing to
// push. It is still root's: its next change is pushed with root's own
// connection.
func TestServer_RootsNewIDPushesNoTeamWorkspaceAgain(t *testing.T) {
	g := serveGit(t, serving{})
	g.save(alpha, "skill://team-only", md("team-only", "About team-only."), 0)
	g.synced(alice, func() { g.syncTeam(alice, backend, 1) })
	only := skillDir(backend, "team-only") + "/SKILL.md"
	g.wantPushed("before", 2, only)
	sync := func() (s teammodel.TeamWorkspaceGitSync) {
		if err := g.db.First(&s).Error; err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := sync()

	if err := accountidtest.ResetAccount(g.db, alice, root, AddOn.Hooks); err != nil {
		t.Fatal(err)
	}
	g.settle(root)
	g.wantPushed("at the next sync", 2, only)
	if after := sync(); after.UserID != root || before.Digest == "" || after.Digest != before.Digest || !after.LastSyncedAt.Equal(*before.LastSyncedAt) || after.LastError != "" {
		t.Errorf("the sync was %+v, and is %+v", before, after)
	}
	g.synced(bob, func() { g.save(theirs, "skill://second", md("second", "About second."), 0) })
	g.wantPushed("after a change", 3, only, skillDir(backend, "second")+"/SKILL.md")
}

// A workspace's own sync, which is the server's, keeps each person's memory
// in a folder of their id, and a moved root's in the folder of its former
// one. A teammate's push, which has root's memory from Teams, has it there
// still once the server moved root at its start.
func TestServer_ATeammatesPushKeepsRootsFolder(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		memory := func(user, ws int64) string { return "memories/" + b62(user) + "/" + b62(ws) + "/memory.md" }
		t.Run("before", func(t *testing.T) {
			s := serve(t, serving{config: config, older: true})
			for i, m := range [][2]int64{{alice, alpha}, {bob, theirs}} {
				s.exec("INSERT INTO memories (id, user_id, workspace_id, name, content, version, created_at, updated_at) VALUES (?, ?, ?, 'memory.md', ?, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)", 901+i, m[0], m[1], "of "+b62(m[0]))
			}
			s.exec("UPDATE users SET email = 'root@agentrq.local' WHERE id = ?", alice)
		})
		t.Run("the next start", func(t *testing.T) {
			g := serveGit(t, serving{config: config, empty: true})
			var member teammodel.TeamMember
			if err := g.db.First(&member, 1).Error; err != nil || member.UserID != root {
				t.Fatalf("root's membership names %d, %v", member.UserID, err)
			}
			g.ConnectGitHub(bob, "acme")
			g.synced(bob, func() {
				g.ok(bob, "PUT", "/workspaces/"+b62(theirs)+"/git-sync", `{"provider":"github","repo":"`+repo+`"}`)
			})
			g.wantPushed("after the move", 2, memory(alice, alpha), memory(bob, theirs))
			if got := g.GitHub.Files(repo, branch)[".agentrq/"+memory(alice, alpha)]; got != "of "+b62(alice) {
				t.Errorf("root's memory was pushed as %q", got)
			}
		})
	})
}
