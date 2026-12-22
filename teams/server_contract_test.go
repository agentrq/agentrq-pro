// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/agentrq/agentrq/backend/addon/apitest"
)

// What Teams' routes take and answer is what openapi.yaml says of them, on
// the server's own document: each operation is called on the released
// server, by a member of a team with a workspace shared into it. A field
// renamed, dropped or retyped on either side fails here rather than in a
// client generated from the document. TestOpenAPIDescribesTheRoutes keeps
// the routes themselves in step.
func TestServer_TheAnswersAreAsOpenAPISays(t *testing.T) {
	s := serve(t, serving{empty: true})
	s.AddUser(alice, "Alice")
	c := apitest.New(t, s, func(r *http.Request) { s.SignIn(r, alice) }, "../agentrq/backend/openapi.yaml", "openapi.yaml")

	// read is the text in an answer under each key or index in turn.
	read := func(raw []byte, path ...any) string {
		t.Helper()
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		out, ok := at(v, path...).(string)
		if !ok {
			t.Fatalf("no text at %v in %s", path, raw)
		}
		return out
	}
	version := func(raw []byte) int64 {
		t.Helper()
		var v struct{ Version int64 }
		if err := json.Unmarshal(raw, &v); err != nil || v.Version == 0 {
			t.Fatalf("no version in %s", raw)
		}
		return v.Version
	}
	query := func(v int64) string { return "?version=" + strconv.FormatInt(v, 10) }
	const none = "0n00000000Z"

	// What takes no id, with no team yet.
	c.Expect(http.StatusOK, http.MethodGet, "/teams", nil)
	c.Expect(http.StatusOK, http.MethodGet, "/invitations", nil)

	ws := read(c.Expect(http.StatusCreated, http.MethodPost, "/workspaces", map[string]any{
		"workspace": map[string]any{"name": "contract", "description": "openapi contract"}}), "workspace", "id")
	task := read(c.Expect(http.StatusCreated, http.MethodPost, "/workspaces/"+ws+"/tasks", map[string]any{
		"task": map[string]any{"title": "Contract task", "body": "As the document says.", "assignee": "agent", "createdBy": "human"}}), "task", "id")
	doc := read(c.Expect(http.StatusCreated, http.MethodPost, "/pano", map[string]any{"title": "Contract doc", "markdown": "- [ ] check"}), "doc", "id")

	// A team, renamed.
	created := c.Expect(http.StatusCreated, http.MethodPost, "/teams", map[string]any{"name": "Contract"})
	team := "/teams/" + read(created, "id")
	renamed := c.Expect(http.StatusOK, http.MethodPatch, team, map[string]any{"name": "Contract, renamed", "version": version(created)})
	c.Expect(http.StatusConflict, http.MethodPatch, team, map[string]any{"name": "Late", "version": version(created)})

	// The workspace and the doc shared into it, and what its members read.
	shared := c.Expect(http.StatusOK, http.MethodPut, "/workspaces/"+ws+"/shares/"+read(created, "id"), map[string]any{"version": version(renamed)})
	c.Expect(http.StatusOK, http.MethodPut, "/pano/"+doc+"/shares/"+read(created, "id"), map[string]any{"version": version(shared)})
	c.Expect(http.StatusOK, http.MethodGet, team, nil)
	for _, sub := range []string{"members", "invitations", "activities", "tasks", "tasks/" + task, "analytics", "pano", "pano/" + doc} {
		c.Expect(http.StatusOK, http.MethodGet, team+"/"+sub, nil)
	}
	for _, sub := range []string{"/workspaces/" + ws + "/shares", "/workspaces/" + ws + "/team-skills", "/workspaces/" + ws + "/teammate-memories", "/pano/" + doc + "/shares"} {
		c.Expect(http.StatusOK, http.MethodGet, sub, nil)
	}
	c.Expect(http.StatusCreated, http.MethodPost, team+"/tasks/"+task+"/clone", map[string]any{"workspaceId": ws})
	c.Expect(http.StatusNotFound, http.MethodGet, team+"/tasks/"+task+"/attachments/no-such-file", nil)
	c.Expect(http.StatusNotFound, http.MethodGet, team+"/pano/"+doc+"/files/"+none, nil)
	for _, memory := range []string{"/memories", "/memories/memory.md"} {
		c.Expect(http.StatusNotFound, http.MethodGet, "/workspaces/"+ws+"/teammate-memories/"+none+memory, nil)
	}
	c.Expect(http.StatusNotFound, http.MethodPut, "/workspaces/"+ws+"/teammate-memories/"+none, map[string]any{"included": true})

	// The team workspace: its texts, its Git Sync and its skills.
	tw := team + "/team-workspaces/" + read(c.Expect(http.StatusOK, http.MethodGet, team+"/workspaces", nil), "workspaces", 0, "teamWorkspaceId")
	c.Expect(http.StatusOK, http.MethodGet, tw, nil)
	now := func() int64 { t.Helper(); return version(c.Expect(http.StatusOK, http.MethodGet, team, nil)) }
	c.Expect(http.StatusOK, http.MethodPut, tw, map[string]any{"version": now(), "mission": "Ship it.", "selfLearningLoopNote": "Note it."})
	c.Expect(http.StatusOK, http.MethodGet, tw+"/git-sync", nil)
	c.Call(http.MethodPut, tw+"/git-sync", map[string]any{"provider": "github", "repo": "acme/contract", "version": now()})
	c.Call(http.MethodDelete, tw+"/git-sync"+query(now()), nil)
	skill := tw + "/skills/" + read(c.Expect(http.StatusOK, http.MethodPost, tw+"/skills", map[string]any{
		"name": "contract-skill", "content": "---\nname: contract-skill\ndescription: a skill\n---\nDo it."}), "skill", "id")
	c.Expect(http.StatusOK, http.MethodGet, tw+"/skills", nil)
	c.Expect(http.StatusOK, http.MethodGet, skill, nil)
	c.Expect(http.StatusOK, http.MethodGet, skill+"/files/SKILL.md", nil)
	c.Expect(http.StatusOK, http.MethodPut, skill+"/files/notes.md", map[string]any{"content": "notes"})
	c.Expect(http.StatusOK, http.MethodPut, "/workspaces/"+ws+"/team-skills/"+skill[strings.LastIndex(skill, "/")+1:], map[string]any{"on": true})
	c.Call(http.MethodDelete, skill+"/files/notes.md", nil)
	c.Call(http.MethodDelete, skill, nil)
	c.Call(http.MethodPost, "/workspaces/"+ws+"/skills/no-such-skill/give", map[string]any{"teamWorkspaceId": tw[strings.LastIndex(tw, "/")+1:]})
	c.Call(http.MethodPost, tw+"/skills/import", map[string]any{"url": "not a repository"})

	// Invitations: made, then what a token or an id of none answers.
	invited := c.Expect(http.StatusCreated, http.MethodPost, team+"/invitations", map[string]any{"email": "teammate@example.com", "version": now()})
	c.Expect(http.StatusOK, http.MethodDelete, team+"/invitations/"+read(invited, "invitation", "id")+query(now()), nil)
	c.Call(http.MethodPost, "/invitations/preview", map[string]any{"token": "not-a-token"})
	c.Call(http.MethodPost, "/invitations/accept", map[string]any{"token": "not-a-token"})
	c.Call(http.MethodPost, "/invitations/"+none+"/accept", nil)
	c.Call(http.MethodPost, "/invitations/"+none+"/decline", nil)

	// And undone. By then the team has a line of most kinds of change.
	c.Expect(http.StatusOK, http.MethodDelete, "/pano/"+doc+"/shares/"+read(created, "id")+query(now()), nil)
	c.Expect(http.StatusOK, http.MethodDelete, "/workspaces/"+ws+"/shares/"+read(created, "id")+query(now()), nil)
	c.Call(http.MethodDelete, team+"/members/"+none+query(now()), nil)
	c.Expect(http.StatusOK, http.MethodGet, team+"/activities", nil)
	c.Expect(http.StatusNoContent, http.MethodDelete, team+query(now()), nil)

	// The last member leaving takes a team with them.
	second := c.Expect(http.StatusCreated, http.MethodPost, "/teams", map[string]any{"name": "Left"})
	c.Expect(http.StatusNoContent, http.MethodPost, "/teams/"+read(second, "id")+"/leave", map[string]any{"version": version(second)})

	// Every operation of Teams' was called.
	raw, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var fragment struct{ Paths map[string]any }
	if err := yaml.Unmarshal(raw, &fragment); err != nil {
		t.Fatal(err)
	}
	left := slices.DeleteFunc(c.Uncalled(), func(op string) bool {
		_, path, _ := strings.Cut(op, " ")
		return fragment.Paths[path] == nil
	})
	if len(left) > 0 {
		t.Errorf("not called:\n%s", strings.Join(left, "\n"))
	}
}
