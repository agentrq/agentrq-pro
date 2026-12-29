// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
)

// person is somebody signed in, with the cookies of their browser.
type person struct {
	email  string
	id     int64
	cookie string
	// page is the account the person's page is loaded for, when not their own,
	// and id is then that account's.
	page string
}

// signIn signs somebody in at the pretend provider, as a browser does.
func (s *site) signIn(email string) *person {
	s.t.Helper()
	s.idp.who = email
	browser := s.Browser()
	res, err := browser.Get("http://localhost:3000/api/v1/auth/oauth2/idp/login")
	must(s.t, err)
	must(s.t, res.Body.Close())
	at, err := url.Parse("http://localhost:3000/api/v1/auth/refresh")
	must(s.t, err)
	p := &person{email: email}
	var cookies []string
	for _, c := range browser.Jar.Cookies(at) {
		cookies = append(cookies, c.Name+"="+c.Value)
	}
	p.cookie = strings.Join(cookies, "; ")
	var ids []int64
	must(s.t, s.DB().Table("addon_authn_users").Where("email = ?", email).Pluck("id", &ids).Error)
	if len(ids) != 1 {
		s.t.Fatalf("%s did not sign in", email)
	}
	p.id = ids[0]
	// The first request gives them their organization.
	if got := s.send(p, request{method: http.MethodGet, path: "/api/v1/organization"}); got.status != http.StatusOK {
		s.t.Fatalf("%s: %d %s", email, got.status, got.body)
	}
	return p
}

// things are the ids of one person's objects, by kind, and the name under
// which each route's parameter or body asks for one.
type things map[string]string

func b62(id int64) string { return monoflake.ID(id).String() }

func num(id string) int64 { return monoflake.IDFromBase62(id).Int64() }

// maker makes a person's things, through the API where there is one.
type maker struct {
	s    *site
	p    *person
	tag  string
	of   things
	next int64
}

// call asks, and answers the decoded body of a success. A failure is the
// test's, and the walk goes on to say all that is wrong at once.
func (m *maker) call(method, path, body string) map[string]any {
	m.s.t.Helper()
	got := m.s.send(m.p, request{method: method, path: "/api/v1" + path, body: body})
	if got.status/100 != 2 {
		m.s.t.Errorf("making %s's things: %s %s %s: %d %s", m.tag, method, path, body, got.status, got.body)
		return nil
	}
	var out map[string]any
	_ = json.Unmarshal([]byte(got.body), &out)
	return out
}

// pick is the text at path, such as "task.messages.-1.id", "" when there is
// none.
func (m *maker) pick(v any, path string) string {
	m.s.t.Helper()
	at := v
	for _, step := range strings.Split(path, ".") {
		switch x := at.(type) {
		case map[string]any:
			at = x[step]
		case []any:
			i, err := strconv.Atoi(step)
			if i < 0 {
				i += len(x)
			}
			if err != nil || i < 0 || i >= len(x) {
				at = nil
			} else {
				at = x[i]
			}
		default:
			at = nil
		}
	}
	switch x := at.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatInt(int64(x), 10)
	}
	if v != nil {
		b, _ := json.Marshal(v)
		m.s.t.Errorf("making %s's things: no %s in %s", m.tag, path, b)
	}
	return ""
}

// row puts a row in a table, for what no route makes without a machine or
// another service.
func (m *maker) row(table string, row map[string]any) {
	m.s.t.Helper()
	if err := m.s.DB().Table(table).Create(row).Error; err != nil {
		m.s.t.Errorf("making %s's things: %s: %v", m.tag, table, err)
	}
}

// id is one that nothing else has.
func (m *maker) id() int64 {
	m.next++
	return m.next
}

var made int64

// make makes a set of things of p's, each with tag in its name or text, so
// that an answer to somebody else that holds one is seen.
func (s *site) make(p *person, tag string) things {
	s.t.Helper()
	made++
	m := &maker{s: s, p: p, tag: tag, of: things{}, next: time.Now().UnixNano()/1000 + made*1_000_000}
	n := fmt.Sprintf("%s%d", tag, made)
	of := m.of
	q := func(v string) string { b, _ := json.Marshal(v); return string(b) }
	data := base64.StdEncoding.EncodeToString([]byte(n + " file"))
	now := time.Now()
	of["account"] = b62(p.id)

	ws := m.call("POST", "/workspaces", `{"workspace":{"name":`+q(n+"-ws")+`,"description":`+q(n+" mission")+`}}`)
	of["workspace"] = m.pick(ws, "workspace.id")
	w := "/workspaces/" + of["workspace"]
	second := m.call("POST", "/workspaces", `{"workspace":{"name":`+q(n+"-ws-two")+`,"description":`+q(n+" second")+`}}`)
	of["workspace2"] = m.pick(second, "workspace.id")
	task := m.call("POST", w+"/tasks", `{"task":{"createdBy":"human","title":`+q(n+" task")+`,"body":`+q(n+" body")+`,"assignee":"human","attachments":[{"filename":"`+n+`.txt","mimeType":"text/plain","data":"`+data+`"}]}}`)
	of["task"] = m.pick(task, "task.id")
	of["attachment"] = m.pick(task, "task.attachments.0.id")
	tk := w + "/tasks/" + of["task"]
	reply := m.call("POST", tk+"/reply", `{"reply":{"text":`+q(n+" reply")+`}}`)
	of["message"] = m.pick(reply, "task.messages.-1.id")

	// One that waits since whoever made it left.
	waits := m.call("POST", w+"/tasks", `{"task":{"createdBy":"human","title":`+q(n+" waits")+`,"body":"b","assignee":"agent"}}`)
	of["pausedTask"] = m.pick(waits, "task.id")
	must(s.t, s.DB().Exec("UPDATE tasks SET status = 'paused' WHERE id = ?", num(of["pausedTask"])).Error)

	m.call("POST", w+"/presets", `{"name":`+q(n+"-wp")+`,"body":`+q(n+" preset")+`}`)
	of["preset"] = n + "-wp"
	// An account keeps only so many: the last set's goes.
	// An account keeps only so many: all but the latest go, so that two sets
	// made one after the other both have theirs.
	must(s.t, s.DB().Exec("DELETE FROM presets WHERE user_id = ? AND workspace_id = 0 AND id NOT IN (SELECT id FROM presets WHERE user_id = ? AND workspace_id = 0 ORDER BY id DESC LIMIT 1)", p.id, p.id).Error)
	m.call("POST", "/account/presets", `{"name":`+q(n+"-ap")+`,"body":`+q(n+" own preset")+`}`)
	of["accountPreset"] = n + "-ap"

	of["memory"] = n + "-mem.md"
	m.row("memories", map[string]any{"id": m.id(), "user_id": p.id, "workspace_id": num(of["workspace"]), "name": of["memory"], "content": n + " memory", "version": 1, "created_at": now, "updated_at": now})

	doc := m.call("POST", "/pano", `{"title":`+q(n+" doc")+`,"markdown":`+q(n+" text [f]("+n+".md)")+`,"files":[{"filename":"`+n+`.md","mimeType":"text/markdown","data":"`+data+`"}]}`)
	of["pano"] = m.pick(doc, "doc.id")
	of["panoFile"] = m.pick(doc, "doc.files.0.id")

	ev := m.call("POST", "/events", `{"name":`+q(n+"_event")+`}`)
	of["event"] = m.pick(ev, "event.id")
	ev2 := m.call("POST", "/events", `{"name":`+q(n+"_next")+`}`)
	of["event2"] = m.pick(ev2, "event.id")
	trigger := m.call("POST", "/events/"+of["event"]+"/triggers", `{"workspaceId":"`+of["workspace"]+`","title":`+q(n+" trigger")+`,"body":"b","assignee":"agent"}`)
	of["trigger"] = m.pick(trigger, "eventTrigger.id")
	flow := m.call("POST", "/workflows", `{"name":`+q(n+"_flow")+`,"startEventId":"`+of["event"]+`"}`)
	of["workflow"] = m.pick(flow, "workflow.id")
	step := m.call("POST", "/workflows/"+of["workflow"]+"/steps", `{"eventId":"`+of["event"]+`","workspaceId":"`+of["workspace"]+`","title":`+q(n+" step")+`,"body":"b","assignee":"agent"}`)
	of["step"] = m.pick(step, "workflowStep.id")
	// A trigger that waits since whoever made it left.
	stopped := m.call("POST", "/events/"+of["event2"]+"/triggers", `{"workspaceId":"`+of["workspace"]+`","title":`+q(n+" stopped")+`,"body":"b","assignee":"agent"}`)
	of["pausedTrigger"] = m.pick(stopped, "eventTrigger.id")
	must(s.t, s.DB().Exec("UPDATE event_triggers SET status = 'paused' WHERE id = ?", num(of["pausedTrigger"])).Error)

	machine, session := m.id(), m.id()
	of["machine"], of["session"], of["agent"] = b62(machine), b62(session), n+"-agent"
	m.row("machines", map[string]any{"id": machine, "user_id": p.id, "name": n + "-machine", "token_hash": n + "-hash", "created_at": now, "updated_at": now})
	// One the account's person can confirm: connected, from an address they
	// name.
	held := m.id()
	of["heldMachine"] = b62(held)
	m.row("machines", map[string]any{"id": held, "user_id": p.id, "name": n + "-held", "token_hash": n + "-held", "connected_from": "192.0.2.1", "instance_id": "walk", "created_at": now, "updated_at": now})
	m.row("sessions", map[string]any{"id": session, "user_id": p.id, "machine_id": machine, "workspace_id": num(of["workspace"]), "kind": "claude-code", "status": "exited", "created_at": now, "updated_at": now})

	hook, registration, delivery := m.id(), m.id(), m.id()
	of["hook"], of["registration"], of["delivery"] = b62(hook), b62(registration), b62(delivery)
	sum := sha256.Sum256([]byte(n))
	m.row("hooks", map[string]any{"id": hook, "user_id": p.id, "name": n + "-hook", "version": "1", "sha256": hex.EncodeToString(sum[:]), "blob_key": n, "manifest": "{}", "size_bytes": 1, "abi_version": 1, "enabled": true, "created_at": now, "updated_at": now})
	m.row("hook_registrations", map[string]any{"id": registration, "user_id": p.id, "hook_id": hook, "name": n + "-reg", "token_hash": n, "inputs": sealed(s.t, "{}"), "routes": "{}", "enabled": true, "created_at": now, "updated_at": now})
	m.row("hook_deliveries", map[string]any{"id": delivery, "user_id": p.id, "registration_id": registration, "received_at": now, "status": 4, "attempts": 1, "next_attempt_at": now, "body_sha256": hex.EncodeToString(sum[:]), "event_names": n, "error": "", "duration_ms": 0})

	of["skill"] = n + "-skill"
	s.GitHub.Commit("acme/"+n, "main", map[string]string{
		"skills/" + n + "-skill/SKILL.md": "---\nname: " + n + "-skill\ndescription: " + n + " does\n---\n" + n + " steps, see [notes](notes.md)\n",
		"skills/" + n + "-skill/notes.md": n + " notes",
	})
	m.call("POST", "/skills/import", `{"url":"https://github.com/acme/`+n+`","workspaceIds":["`+of["workspace"]+`"]}`)
	m.row("workspace_git_syncs", map[string]any{"id": m.id(), "user_id": p.id, "workspace_id": num(of["workspace"]), "provider": "github", "repo": "acme/" + n, "branch": "main", "digest": "", "last_commit": "", "last_url": "", "last_error": "", "created_at": now, "updated_at": now})

	// Teams.
	team := m.call("POST", "/teams", `{"name":`+q(n+" team")+`}`)
	of["team"] = m.pick(team, "id")
	tm := "/teams/" + of["team"]
	version := func() string {
		return m.pick(m.call("GET", tm, ""), "version")
	}
	m.call("PUT", w+"/shares/"+of["team"], `{"version":`+version()+`,"tasks":true,"memory":true,"autoOptInSkills":true}`)
	tws := m.call("GET", tm+"/workspaces", "")
	of["teamWorkspace"] = m.pick(tws, "workspaces.0.teamWorkspaceId")
	of["teamWorkspaceName"] = m.pick(tws, "workspaces.0.name")
	m.call("PUT", "/pano/"+of["pano"]+"/shares/"+of["team"], `{"version":`+version()+`}`)
	ts := m.call("POST", tm+"/team-workspaces/"+of["teamWorkspace"]+"/skills", `{"content":`+q("---\nname: "+n+"-teamskill\ndescription: "+n+" skill\n---\n"+n+" steps\n")+`}`)
	of["teamSkill"] = m.pick(ts, "skill.id")
	of["teamSkillName"] = n + "-teamskill"
	m.call("PUT", tm+"/team-workspaces/"+of["teamWorkspace"]+"/skills/"+of["teamSkill"]+"/files/notes.md", `{"content":`+q(n+" team notes")+`,"version":0}`)
	m.row("addon_teams_workspace_git_syncs", map[string]any{"id": m.id(), "team_id": num(of["team"]), "team_workspace_id": num(of["teamWorkspace"]), "user_id": p.id, "provider": "github", "repo": "acme/" + n, "branch": "main", "digest": "", "last_commit": "", "last_url": "", "last_error": "", "created_at": now, "updated_at": now})
	s.join(m, tm, version, n+"-ws")
	invited := m.call("POST", tm+"/invitations", `{"email":`+q(n+"-guest@example.com")+`,"version":`+version()+`}`)
	of["invitation"] = m.pick(invited, "invitation.id")

	key := strings.ToUpper(tag[2:3]) + string(rune('A'+made%26)) + string(rune('A'+made/26%26))
	m.call("PUT", tm+"/issue-key", `{"issueKey":`+q(key)+`}`)
	pr := m.call("POST", tm+"/projects", `{"name":`+q(n+" project")+`}`)
	of["project"] = m.pick(pr, "project.id")
	pj := tm + "/projects/" + of["project"]
	ms := m.call("POST", pj+"/milestones", `{"name":`+q(n+" milestone")+`}`)
	of["milestone"] = m.pick(ms, "id")
	link := m.call("POST", pj+"/links", `{"url":"https://example.com/`+n+`","title":`+q(n+" link")+`}`)
	of["projectLink"] = m.pick(link, "id")
	m.call("POST", pj+"/workspaces", `{"workspaceId":"`+of["workspace"]+`"}`)
	issue := m.call("POST", tm+"/issues", `{"title":`+q(n+" issue")+`,"projectId":"`+of["project"]+`"}`)
	of["issue"] = m.pick(issue, "issue.id")
	of["identifier"] = m.pick(issue, "issue.identifier")
	other := m.call("POST", tm+"/issues", `{"title":`+q(n+" other issue")+`,"projectId":"`+of["project"]+`"}`)
	of["issue2"] = m.pick(other, "issue.id")
	is := tm + "/issues/" + of["issue"]
	il := m.call("POST", is+"/links", `{"url":"https://example.com/`+n+`/issue","title":`+q(n+" issue link")+`}`)
	of["issueLink"] = m.pick(il, "id")
	m.call("POST", is+"/blockers", `{"blockerId":"`+of["issue2"]+`"}`)
	work := m.call("POST", is+"/work", `{"workspaceId":"`+of["workspace"]+`","assignee":"human"}`)
	of["issueTask"] = m.pick(work, "issue.tasks.0.taskId")
	// A task finished there a minute ago, action 16: a count of a day with
	// nothing done would be the same for a workspace that is not there.
	m.row("telemetries", map[string]any{"user_id": p.id, "workspace_id": num(of["workspace"]), "occurred_at": time.Now().Unix() - 60, "action": 16, "actor": 1, "client_id": 0, "sub_action_id": 0})

	sub := m.call("POST", tm+"/issues", `{"title":`+q(n+" sub issue")+`,"projectId":"`+of["project"]+`","parentId":"`+of["issue"]+`"}`)
	of["subIssue"] = m.pick(sub, "issue.id")

	// What a change names the version of.
	of["$team"] = version()
	// Two requests on one account do not make the same name.
	of["$flow"] = strconv.FormatInt(made, 10)
	of["$issue2"] = m.pick(m.call("GET", tm+"/issues/"+of["issue2"], ""), "issue.version")
	of["$project"] = m.pick(m.call("GET", pj, ""), "project.version")
	of["$milestone"] = m.pick(ms, "version")
	of["$issue"] = m.pick(m.call("GET", is, ""), "issue.version")

	// The organization, of whoever is on their own page: somebody in it and
	// somebody asked into it. An account somebody has in another's is no
	// founder's, unless it is in one they made.
	name, at, _ := strings.Cut(p.email, "@")
	// Only so many invitations are open at once, and sent in a day: all but
	// the latest go, and the count of the day starts again.
	must(s.t, s.DB().Exec("UPDATE addon_authn_organizations SET sends = 0").Error)
	must(s.t, s.DB().Exec(`DELETE FROM addon_authn_invitations WHERE id NOT IN (SELECT id FROM addon_authn_invitations ORDER BY id DESC LIMIT 4)`).Error)
	if p.page == "" || s.founded[p.id] {
		colleague := s.signIn(n + "_colleague@" + at)
		s.enter(p, colleague)
		of["member"] = b62(colleague.id)
		of["orgInvitation"] = m.invite(p, n+"-org@"+at)
	}
	// And somebody else's that asks p in.
	host := s.signIn(n + "_" + name + "_host@" + at)
	of["myInvitation"] = m.invite(host, p.email)
	of["myTeamInvitation"] = s.teamInvitation(host, p.email, n+" host team")

	webhook, hooked := m.id(), m.id()
	of["webhook"], of["webhookDelivery"] = b62(webhook), b62(hooked)
	m.row("addon_webhook_webhooks", map[string]any{"id": webhook, "user_id": p.id, "workspace_id": num(of["workspace"]), "url": "https://" + n + ".hooks.example/in/" + n, "description": n + " webhook", "events": "[]", "secret": sealed(s.t, "whsec_"+n), "prev_secret": "", "disabled_reason": "", "last_status": 0, "enabled": false, "created_at": now, "updated_at": now})
	m.row("addon_webhook_webhook_deliveries", map[string]any{"id": hooked, "webhook_id": webhook, "event_type": 1, "status": 200, "created_at": now})
	return of
}

// teammate is somebody else in p's teams, one for each person.
func (s *site) teammate(p *person) *person {
	s.t.Helper()
	if s.mates[p.id] == nil {
		name, at, _ := strings.Cut(p.email, "@")
		// A person has another teammate in the account they have in an
		// organization than in their own.
		if p.page != "" {
			name += "_there"
		}
		s.mates[p.id] = s.signIn(name + "_mate@" + at)
	}
	return s.mates[p.id]
}

// join has p's teammate into the team, with a workspace of the name p's has in
// it, so that the two are one team workspace and each reads the other's memory.
func (s *site) join(m *maker, team string, version func() string, name string) {
	s.t.Helper()
	other := &maker{s: s, p: s.teammate(m.p), tag: m.tag, of: things{}, next: m.next + 500_000}
	invited := m.call("POST", team+"/invitations", `{"email":"`+other.p.email+`","version":`+version()+`}`)
	other.call("POST", "/invitations/"+m.pick(invited, "invitation.id")+"/accept", "")
	ws := other.call("POST", "/workspaces", `{"workspace":{"name":"`+name+`","description":"`+name+` mate"}}`)
	id := other.pick(ws, "workspace.id")
	other.call("PUT", "/workspaces/"+id+"/shares/"+m.of["team"], `{"version":`+version()+`,"tasks":true,"memory":true}`)
	memory := name + "-matemem.md"
	other.row("memories", map[string]any{"id": other.id(), "user_id": other.p.id, "workspace_id": num(id), "name": memory, "content": memory, "version": 1, "created_at": time.Now(), "updated_at": time.Now()})
	task := other.call("POST", "/workspaces/"+id+"/tasks", `{"task":{"createdBy":"human","title":"`+name+` mate task","body":"b","assignee":"human"}}`)
	m.of["teammate"], m.of["teammateWorkspace"], m.of["teammateMemory"] = b62(other.p.id), id, memory
	m.of["teammateTask"] = other.pick(task, "task.id")
}

// missing are ids of the same shapes as of's that nothing has.
func missing(of things) things {
	out := things{}
	for kind, id := range of {
		if strings.HasPrefix(kind, "$") {
			out[kind] = id
			continue
		}
		switch {
		case strings.ContainsAny(id, "-_"):
			// A name, or an issue's identifier.
			i := strings.LastIndexAny(id, "-_")
			out[kind] = "zqnone9" + id[i:]
			if kind == "identifier" {
				out[kind] = "ZQNONE-" + id[i+1:]
			}
		default:
			out[kind] = b62(num(id) + 7_000_000_007)
		}
	}
	return out
}

// invite has by ask the address into their organization.
func (m *maker) invite(by *person, email string) string {
	m.s.t.Helper()
	// Nobody is invited into an organization without a name.
	name, _, _ := strings.Cut(by.email, "@")
	if got := m.s.send(by, request{method: http.MethodPut, path: "/api/v1/organization", body: `{"name":"` + name + ` organization"}`}); got.status >= 300 {
		m.s.t.Errorf("%s does not name their organization: %d %s", by.email, got.status, got.body)
	}
	got := m.s.send(by, request{method: http.MethodPost, path: "/api/v1/organization/invitations", body: `{"email":"` + email + `","role":"member"}`})
	var sent struct{ Invitation struct{ ID string } }
	if err := json.Unmarshal([]byte(got.body), &sent); err != nil || sent.Invitation.ID == "" {
		m.s.t.Errorf("%s is not invited by %s: %d %s", email, by.email, got.status, got.body)
	}
	return sent.Invitation.ID
}

// enter has who be a member of by's organization.
func (s *site) enter(by, who *person) {
	s.t.Helper()
	id := (&maker{s: s}).invite(by, who.email)
	if got := s.send(who, request{method: http.MethodPost, path: "/api/v1/organization-invitations/" + id + "/accept"}); got.status != http.StatusOK {
		s.t.Errorf("%s does not join: %d %s", who.email, got.status, got.body)
	}
}

// member is who as a member of founder's organization: their browser turned
// to their account there, and the same person's on their own account.
func (s *site) member(founder *person) (working, own *person) {
	s.t.Helper()
	own = s.signIn(memberTag + "@example.net")
	s.enter(founder, own)
	return s.inOrganizationOf(own, founder), own
}

// inOrganizationOf is who, in the browser turned to their account in the
// organization founder made.
func (s *site) inOrganizationOf(who, founder *person) *person {
	s.t.Helper()
	var id int64
	must(s.t, s.DB().Table("addon_authn_members AS m").
		Joins("JOIN addon_authn_members AS f ON f.organization_id = m.organization_id AND f.id = ?", founder.id).
		Where("m.user_id = ?", who.id).Pluck("m.id", &id).Error)
	if id == 0 || id == who.id {
		s.t.Fatalf("%s has no account in the organization of %s", who.email, founder.email)
	}
	p := s.workingOn(who, id)
	p.id = id
	return p
}

// workingOn is p's browser, turned to account's things.
func (s *site) workingOn(p *person, account int64) *person {
	s.t.Helper()
	got := s.send(p, request{method: http.MethodPost, path: "/api/v1/auth/refresh/account", body: `{"accountId":"` + b62(account) + `"}`})
	if got.status != http.StatusOK {
		s.t.Fatalf("%s does not work on %s: %d %s", p.email, b62(account), got.status, got.body)
	}
	cookies := map[string]string{}
	for _, c := range strings.Split(p.cookie, "; ") {
		name, value, _ := strings.Cut(c, "=")
		cookies[name] = value
	}
	for _, c := range (&http.Response{Header: got.header}).Cookies() {
		cookies[c.Name] = c.Value
	}
	var all []string
	for name, value := range cookies {
		all = append(all, name+"="+value)
	}
	return &person{email: p.email, id: p.id, cookie: strings.Join(all, "; "), page: b62(account)}
}

// sealed is text as the server keeps what is secret, under the key of a test's
// server: the nonce and the sealed bytes of AES-256-GCM, in hex.
func sealed(t *testing.T, text string) string {
	t.Helper()
	block, err := aes.NewCipher([]byte("servertest-secrets-key-32-bytes!"))
	must(t, err)
	gcm, err := cipher.NewGCM(block)
	must(t, err)
	nonce := make([]byte, gcm.NonceSize())
	return hex.EncodeToString(nonce) + ":" + hex.EncodeToString(gcm.Seal(nil, nonce, []byte(text), nil))
}

// teamInvitation is by's invitation of email into a team of theirs.
func (s *site) teamInvitation(by *person, email, name string) string {
	s.t.Helper()
	m := &maker{s: s, p: by}
	team := m.pick(m.call("POST", "/teams", `{"name":"`+name+`"}`), "id")
	version := m.pick(m.call("GET", "/teams/"+team, ""), "version")
	invited := m.call("POST", "/teams/"+team+"/invitations", `{"email":"`+email+`","version":`+version+`}`)
	return m.pick(invited, "invitation.id")
}
