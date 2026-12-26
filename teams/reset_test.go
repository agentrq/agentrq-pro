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
// and skills in a folder of their id. A teammate's, which has root's memory
// from Teams, moves root's to its new folder at the next sync, in one push,
// and has nothing to push after it.
func TestServer_RootsNewIDMovesItsFolderInATeammatesPush(t *testing.T) {
	g := serveGit(t, serving{})
	memory := func(user, ws int64) string { return "memories/" + b62(user) + "/" + b62(ws) + "/memory.md" }
	for i, m := range [][2]int64{{alice, alpha}, {bob, theirs}} {
		g.exec("INSERT INTO memories (id, user_id, workspace_id, name, content, version, created_at, updated_at) VALUES (?, ?, ?, 'memory.md', ?, 1, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)", 901+i, m[0], m[1], "of "+b62(m[0]))
	}
	g.ConnectGitHub(bob, "acme")
	g.synced(bob, func() {
		g.ok(bob, "PUT", "/workspaces/"+b62(theirs)+"/git-sync", `{"provider":"github","repo":"`+repo+`"}`)
	})
	g.wantPushed("before", 2, memory(alice, alpha), memory(bob, theirs))

	if err := accountidtest.ResetAccount(g.db, alice, root, AddOn.Hooks); err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"at the next sync", "at the one after"} {
		g.settle(bob)
		g.wantPushed(when, 3, memory(root, alpha), memory(bob, theirs))
	}
	if got := g.GitHub.Files(repo, branch)[".agentrq/"+memory(root, alpha)]; got != "of "+b62(alice) {
		t.Errorf("root's memory was pushed as %q", got)
	}
}
