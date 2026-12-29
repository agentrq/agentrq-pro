// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authz

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/authntest"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// These tests ask the released server (addon/servertest), with the sign-in
// add-on and this one on.

const (
	ada, bob = int64(482467435371298817), int64(482467435371298818)
	// refused is how the server answers a request the add-on says no to: as one
	// for an object that is not there, so nobody learns which ids exist.
	refused = http.StatusNotFound
)

// tables are the server's, by the type of the objects in them.
var tables = map[addon.ObjectType]string{
	addon.ObjectWorkspace: "workspaces", addon.ObjectMachine: "machines", addon.ObjectPano: "pano_docs", addon.ObjectSkill: "skills",
	addon.ObjectEvent: "events", addon.ObjectWorkflow: "workflows", addon.ObjectHook: "hooks", addon.ObjectHookRegistration: "hook_registrations",
}

// prefixes are the paths whose next segment names an object, the longest
// first. A session is asked about as its workspace.
var prefixes = []struct {
	path string
	of   addon.ObjectType
}{
	{"/hooks/registrations/", addon.ObjectHookRegistration}, {"/workspaces/", addon.ObjectWorkspace}, {"/machines/", addon.ObjectMachine},
	{"/sessions/", "session"}, {"/pano/", addon.ObjectPano}, {"/skills/", addon.ObjectSkill}, {"/events/", addon.ObjectEvent},
	{"/workflows/", addon.ObjectWorkflow}, {"/hooks/", addon.ObjectHook},
}

func b62(id int64) string { return monoflake.ID(id).String() }

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// host is a small add-on that lists the server's routes and keeps its Host.
type host struct {
	addon.Host
	routes []fiber.Route
}

func (h *host) addOn() addon.AddOn {
	return addon.AddOn{Name: "lister", Block: "lister", Build: func(given addon.Host) (addon.Parts, error) {
		h.Host = given
		return addon.Parts{Routes: func(r fiber.Router) {
			r.Get("/lister", func(c fiber.Ctx) error {
				h.routes = c.App().GetRoutes(true)
				return nil
			}).Name("lister:read")
		}}, nil
	}}
}

// site is a server, and what its lister saw.
type site struct {
	*servertest.Server
	t *testing.T
	h *host
}

// start starts the server on config, which stays the same database for the
// next, with the add-on on or not.
func start(t *testing.T, config map[string]string, on bool, addOns ...addon.AddOn) *site {
	t.Helper()
	if addOns == nil {
		addOns = []addon.AddOn{authntest.AddOn(t, time.Time{}), AddOn}
	}
	config = maps.Clone(config)
	config["authz"] = fmt.Sprintf("enabled: %v", on)
	h := &host{}
	s := &site{t: t, h: h, Server: servertest.Start(t, servertest.Options{AddOns: accountidtest.SigningIn(append(addOns, h.addOn())...), Config: config})}
	// The server keeps the first config it is given; the next start has its own.
	must(t, s.DB().Exec("DELETE FROM _app_configurations WHERE config_key = 'authz'").Error)
	return s
}

// insert makes a row as a release without this add-on does.
func (s *site) insert(of addon.ObjectType, id, owner int64) {
	s.t.Helper()
	row := map[string]any{"id": id, "user_id": owner, "created_at": time.Now(), "updated_at": time.Now()}
	switch of {
	case addon.ObjectHook:
		row["name"], row["version"], row["sha256"], row["blob_key"], row["manifest"] = "h"+b62(id), "1", "x", "x", "{}"
		row["size_bytes"], row["abi_version"], row["enabled"] = 1, 1, true
	case addon.ObjectHookRegistration:
		row["name"], row["token_hash"], row["inputs"], row["routes"], row["hook_id"], row["enabled"] = "r", b62(id), "{}", "[]", 1, true
	case addon.ObjectPano:
		row["expires_at"] = time.Now().Add(time.Hour)
	case addon.ObjectMachine:
		row["name"], row["token_hash"] = "m", b62(id)
	case addon.ObjectSkill:
		row["name"], row["workspace_id"], row["team_workspace_id"] = "n"+strings.ToLower(b62(id)), 0, 0
	case addon.ObjectWorkspace, addon.ObjectEvent, addon.ObjectWorkflow:
		row["name"] = "n" + strings.ToLower(b62(id))
	}
	must(s.t, s.DB().Table(tables[of]).Create(row).Error)
}

// organization is the person's own, made by their first request.
func (s *site) organization(user int64) int64 {
	s.t.Helper()
	if code, body := s.Call(user, "GET", "/organization", ""); code != 200 {
		s.t.Fatalf("the organization of %d: %d %s", user, code, body)
	}
	var id int64
	must(s.t, s.DB().Table("addon_authn_members").Where("id = ?", user).Pluck("organization_id", &id).Error)
	return id
}

// relation is the organization the object is in, 0 for none.
func (s *site) relation(of addon.ObjectType, id int64) int64 {
	s.t.Helper()
	kind := slices.Index([]addon.ObjectType{"", "workspace", "machine", "pano", "skill", "event", "workflow", "hook", "hookRegistration"}, of)
	var org []int64
	must(s.t, s.DB().Table("addon_authz_relations").Where("object_type = ? AND object_id = ?", kind, id).Pluck("organization_id", &org).Error)
	if len(org) == 0 {
		return 0
	}
	return org[0]
}

func (s *site) logged(text string) (n int) {
	for _, l := range s.Log() {
		if m, _ := l["message"].(string); strings.Contains(m, text) {
			n++
		}
	}
	return n
}

// call is a route's request about an object of each type, and its type; ""
// when the route names none.
type call struct {
	method, path string
	of           addon.ObjectType
}

const session = int64(990)

// objects are the ids of the objects of an owner, by type.
func objects(from int64) map[addon.ObjectType]int64 {
	out := map[addon.ObjectType]int64{}
	for i, of := range addon.ObjectTypes() {
		out[of] = from + int64(i)
	}
	return out
}

// calls are every signed-in route that names an object, about ids and the
// session.
func (s *site) calls(ids map[addon.ObjectType]int64, session int64) []call {
	s.t.Helper()
	if code, _ := s.Call(ada, "GET", "/lister", ""); code != 200 {
		s.t.Fatal("the routes were not listed")
	}
	var out []call
	for _, r := range s.h.routes {
		path, api := strings.CutPrefix(r.Path, "/api/v1")
		if !api || r.Name == "" || r.Method == http.MethodHead {
			continue
		}
		for _, p := range prefixes {
			rest, ok := strings.CutPrefix(path, p.path)
			if !ok || !strings.HasPrefix(rest, ":") {
				continue
			}
			segment := b62(ids[p.of])
			switch p.of {
			case "session":
				segment = b62(session)
			case addon.ObjectSkill:
				segment = "n" + strings.ToLower(segment)
			}
			_, tail, more := strings.Cut(rest, "/")
			if more {
				parts := strings.Split(tail, "/")
				for i, part := range parts {
					if strings.ContainsAny(part, ":*") {
						parts[i] = "1"
					}
				}
				segment += "/" + strings.Join(parts, "/")
			}
			out = append(out, call{r.Method, p.path + segment, p.of})
			break
		}
	}
	return out
}

// people makes Ada and Bob, and an object of each type of Ada's.
func (s *site) people() map[addon.ObjectType]int64 {
	s.t.Helper()
	s.AddUser(ada, "Ada")
	s.AddUser(bob, "Bob")
	ids := objects(100)
	for of, id := range ids {
		s.insert(of, id, ada)
	}
	must(s.t, s.DB().Table("sessions").Create(map[string]any{"id": session, "user_id": ada, "machine_id": ids[addon.ObjectMachine],
		"workspace_id": ids[addon.ObjectWorkspace], "kind": "claude-code", "status": "exited", "created_at": time.Now(), "updated_at": time.Now()}).Error,
		// What the walk's paths name inside an object is "1".
		s.DB().Table("event_triggers").Create(map[string]any{"id": 1, "user_id": ada, "event_id": ids[addon.ObjectEvent],
			"workspace_id": ids[addon.ObjectWorkspace], "title": "t", "created_at": time.Now(), "updated_at": time.Now()}).Error,
		s.DB().Table("workflow_steps").Create(map[string]any{"id": 1, "user_id": ada, "workflow_id": ids[addon.ObjectWorkflow], "event_id": ids[addon.ObjectEvent],
			"workspace_id": ids[addon.ObjectWorkspace], "title": "t", "created_at": time.Now(), "updated_at": time.Now()}).Error)
	return ids
}

// Every route about an object of another organization is refused, and nothing
// happens to it.
func TestEveryRouteIsRefusedInAnotherOrganization(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		// The refusals are counted at the add-on: a 404 alone could be the
		// server's, and its audit log leaves out a client's many.
		refusals, asBob := 0, false
		counted := AddOn
		counted.Build = func(h addon.Host) (addon.Parts, error) {
			parts, err := AddOn.Build(h)
			if err != nil {
				return parts, err
			}
			check := parts.Authz.Check
			parts.Authz = &addon.Authz{Check: func(ctx context.Context, r addon.AuthzRequest) (bool, error) {
				if asBob {
					r.UserID = bob
				}
				ok, err := check(ctx, r)
				if !ok && err == nil {
					refusals++
				}
				return ok, err
			}}
			return parts, nil
		}
		s := start(t, config, true, authntest.AddOn(t, time.Time{}), counted)
		ids := s.people()
		adas := s.organization(ada)
		s.organization(bob)
		// The first request about one gives all of them their organization.
		if code, _ := s.Call(ada, "GET", "/workspaces/"+b62(ids[addon.ObjectWorkspace]), ""); code != 200 {
			t.Fatalf("Ada's own workspace answers %d", code)
		}
		for of, id := range ids {
			if s.relation(of, id) != adas {
				t.Fatalf("the %s is in %d, not Ada's organization", of, s.relation(of, id))
			}
		}
		calls, missing := s.calls(ids, session), s.calls(objects(800), 991)
		seen := map[addon.ObjectType]int{}
		for i, c := range calls {
			seen[c.of]++
			// Someone else's is answered as one that is not there.
			code, body := s.Call(bob, c.method, c.path, "")
			none, noBody := s.Call(bob, c.method, missing[i].path, "")
			if code != refused || none != code || noBody != body {
				t.Errorf("Bob: %s %s: %d %s; one that is not there: %d %s", c.method, c.path, code, body, none, noBody)
			}
		}
		if len(seen) != len(tables)+1 || len(calls) < 90 {
			t.Errorf("%d routes were asked: %v", len(calls), seen)
		}
		// The server finds the objects for Ada, so each refusal is the add-on's:
		// it is asked what it would answer Bob.
		asBob = true
		for _, c := range calls {
			before := refusals
			if code, body := s.Call(ada, c.method, c.path, ""); code != refused || refusals != before+1 {
				t.Errorf("Ada: %s %s: %d %s, or not by the add-on", c.method, c.path, code, body)
			}
		}
		for of, id := range ids {
			var n int64
			if must(t, s.DB().Table(tables[of]).Where("id = ? AND user_id = ?", id, ada).Count(&n).Error); n != 1 {
				t.Errorf("the %s is gone", of)
			}
		}
	})
}

// A session outlives its workspace: its owner still sees it, and can stop it.
func TestASessionOfADeletedWorkspace(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, true)
		ids := s.people()
		if code, body := s.Call(ada, "DELETE", "/workspaces/"+b62(ids[addon.ObjectWorkspace]), ""); code >= 300 {
			t.Fatalf("the workspace is not deleted: %d %s", code, body)
		}
		for who, want := range map[int64]int{ada: 200, bob: 404} {
			if code, body := s.Call(who, "GET", "/sessions/"+b62(session), ""); code != want {
				t.Errorf("%d is answered %d %s", who, code, body)
			}
		}
	})
}

// For the owner, every route answers with the add-on as without it.
func TestNothingChangesForTheOwner(t *testing.T) {
	without := map[string][]string{}
	for _, on := range []bool{false, true} {
		t.Run(fmt.Sprintf("on=%v", on), func(t *testing.T) {
			accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
				s := start(t, config, on)
				calls := s.calls(s.people(), session)
				// What is in an object goes first, then its id, then the object.
				rank := func(c call) int {
					switch {
					case strings.HasSuffix(c.path, "/reset-id"), strings.HasSuffix(c.path, "/merge"), strings.HasSuffix(c.path, "/archive"):
						return 2
					case c.method != http.MethodDelete:
						return 0
					case strings.Count(strings.TrimPrefix(c.path, "/hooks/registrations"), "/") <= 2:
						return 3
					}
					return 1
				}
				slices.SortStableFunc(calls, func(a, b call) int { return rank(a) - rank(b) })
				var answers []string
				for _, c := range calls {
					if c.of == addon.ObjectWorkspace && strings.HasSuffix(c.path, "/events") {
						continue // a stream, which does not end
					}
					code, _ := s.Call(ada, c.method, c.path, "")
					answers = append(answers, fmt.Sprint(c.method, " ", c.path, " ", code))
				}
				// Refused only about what the run itself had removed by then;
				// that each status is as without the add-on is compared below.
				for _, l := range s.Log() {
					if l["message"] != "request refused" {
						continue
					}
					id := monoflake.IDFromBase62(fmt.Sprint(l["object_id"])).Int64()
					var there int64
					must(t, s.DB().Table(tables[addon.ObjectType(fmt.Sprint(l["object_type"]))]).Where("id = ?", id).Count(&there).Error)
					if there != 0 {
						t.Errorf("the add-on refused the owner: %v", l)
					}
				}
				if len(answers) < 90 {
					t.Errorf("only %d routes were asked", len(answers))
				}
				db := t.Name()[strings.LastIndex(t.Name(), "/")+1:]
				if !on {
					without[db] = answers
					return
				}
				for i, a := range answers {
					if a != without[db][i] {
						t.Errorf("without: %s; with: %s", without[db][i], a)
					}
				}
			})
		})
	}
}

// Turned on over a server with data, off, and on again: the table is filled
// at the first start, kept by the hooks while the add-on is off, and what was
// made meanwhile without them is found, once, by a request or a start.
func TestOnOffAndOnAgain(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		var ids map[addon.ObjectType]int64
		t.Run("before", func(t *testing.T) { ids = start(t, config, false).people() })
		t.Run("on", func(t *testing.T) {
			s := start(t, config, true)
			org := s.organization(ada)
			for of, id := range ids {
				if s.relation(of, id) != org {
					t.Errorf("the %s is in %d", of, s.relation(of, id))
				}
			}
			if s.logged("every object has its organization") != 1 {
				t.Error("the start does not say what it did")
			}
			// An older release's, met by a request.
			s.insert(addon.ObjectPano, 500, ada)
			for range 2 {
				if code, _ := s.Call(ada, "GET", "/pano/"+b62(500), ""); code == refused {
					t.Error("Ada is refused her new document")
				}
			}
			if s.relation(addon.ObjectPano, 500) != org || s.logged("an object had no organization") != 1 {
				t.Error("the document was not given Ada's organization, once")
			}
			// Not there: the server's own answer.
			if code, _ := s.Call(ada, "GET", "/pano/"+b62(501), ""); code != http.StatusNotFound {
				t.Errorf("a document that is not there answers %d", code)
			}
		})
		t.Run("off", func(t *testing.T) {
			s := start(t, config, false)
			must(t, s.DB().Exec("UPDATE addon_authz_relations SET organization_id = 1").Error)
			if code, _ := s.Call(ada, "GET", "/workspaces/"+b62(ids[addon.ObjectWorkspace]), ""); code != 200 {
				t.Errorf("off, a workspace answers %d", code)
			}
			code, body := s.Call(ada, "POST", "/workspaces", `{"workspace":{"name":"made while off"}}`)
			if code/100 != 2 {
				t.Fatalf("%d %s", code, body)
			}
			var made int64
			must(t, s.DB().Table("workspaces").Where("name = ?", "made while off").Pluck("id", &made).Error)
			if s.relation(addon.ObjectWorkspace, made) != s.organization(ada) {
				t.Error("the workspace made while off has no organization")
			}
			s.insert(addon.ObjectMachine, 501, ada)
		})
		t.Run("on again", func(t *testing.T) {
			s := start(t, config, true)
			for of, id := range ids {
				if s.relation(of, id) != s.organization(ada) {
					t.Errorf("the %s is in %d", of, s.relation(of, id))
				}
			}
			if s.relation(addon.ObjectMachine, 501) == 0 {
				t.Error("the machine an older release made has no organization")
			}
		})
	})
}

// A first start over what people made on their accounts in an organization
// they joined gives each object that organization.
func TestTheFirstStartWithSomebodyJoined(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		const bobAtAdas, its = int64(31), int64(500)
		var adas int64
		t.Run("before", func(t *testing.T) {
			s := start(t, config, false)
			s.people()
			adas = s.organization(ada)
			must(t, s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (?, ?, ?, ?, 2)",
				bobAtAdas, time.Now(), adas, bob).Error)
			s.insert(addon.ObjectWorkspace, its, bobAtAdas)
			// And somebody removed since, whose account is kept.
			must(t, s.DB().Exec("INSERT INTO addon_authn_frozen (id, created_at, organization_id, user_id) VALUES (?, ?, ?, ?)",
				int64(32), time.Now(), adas, int64(12345)).Error)
			s.insert(addon.ObjectWorkspace, its+1, 32)
		})
		t.Run("on", func(t *testing.T) {
			s := start(t, config, true)
			if got := s.relation(addon.ObjectWorkspace, its); got != adas {
				t.Errorf("the workspace is in %d, not %d", got, adas)
			}
		})
	})
}

// swallow has the database drop each new relation without a word, as an
// operator's trigger might.
func (s *site) swallow() {
	s.t.Helper()
	if s.DB().Name() == "postgres" {
		must(s.t, s.DB().Exec("CREATE FUNCTION swallow() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NULL; END'").Error,
			s.DB().Exec("CREATE TRIGGER swallow BEFORE INSERT ON addon_authz_relations FOR EACH ROW EXECUTE FUNCTION swallow()").Error)
		return
	}
	must(s.t, s.DB().Exec("CREATE TRIGGER swallow BEFORE INSERT ON addon_authz_relations BEGIN SELECT RAISE(IGNORE); END").Error)
}

// Rows that cannot be settled stop the first start alone. A later one goes on,
// says so once, and each such object stays its owner's and refused to others.
func TestALaterStartGoesOn(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		var ids map[addon.ObjectType]int64
		var first error
		kept := AddOn
		kept.Build = func(h addon.Host) (addon.Parts, error) {
			parts, err := AddOn.Build(h)
			if err == nil {
				begin := parts.Start
				parts.Start = func(ctx context.Context) error { first = begin(ctx); return nil }
			}
			return parts, err
		}
		signIn := authntest.AddOn(t, time.Time{})
		t.Run("off", func(t *testing.T) {
			s := start(t, config, false)
			ids = s.people()
			s.swallow()
		})
		t.Run("the first", func(t *testing.T) {
			if start(t, config, true, signIn, kept); first == nil || !strings.Contains(first.Error(), "changed nothing") {
				t.Errorf("the start's error is %v", first)
			}
		})
		t.Run("the first, repaired", func(t *testing.T) {
			s := start(t, config, false)
			on := map[string]string{"postgres": " ON addon_authz_relations"}[s.DB().Name()]
			must(t, s.DB().Exec("DROP TRIGGER swallow"+on).Error)
			if s.DB().Name() == "postgres" {
				must(t, s.DB().Exec("DROP FUNCTION swallow").Error)
			}
		})
		t.Run("the first again", func(t *testing.T) {
			if start(t, config, true, signIn, kept); first != nil {
				t.Fatal(first)
			}
		})
		t.Run("a later one", func(t *testing.T) {
			s := start(t, config, false)
			must(t, s.DB().Exec("UPDATE addon_authz_relations SET organization_id = ? WHERE object_type = 1", s.organization(bob)).Error,
				s.DB().Exec("DELETE FROM addon_authz_relations WHERE object_type = 2").Error)
			s.swallow()
		})
		t.Run("a later one, on", func(t *testing.T) {
			s := start(t, config, true)
			if s.logged("not every object could be given its organization") != 1 {
				t.Error("the start does not say, once, what it left")
			}
			for _, path := range []string{"/workspaces/" + b62(ids[addon.ObjectWorkspace]), "/machines/" + b62(ids[addon.ObjectMachine])} {
				if code, body := s.Call(ada, "GET", path, ""); code != 200 {
					t.Errorf("Ada: %s: %d %s", path, code, body)
				}
				if code, _ := s.Call(bob, "GET", path, ""); code != refused {
					t.Errorf("Bob: %s: %d", path, code)
				}
			}
			for of, want := range map[addon.ObjectType]bool{addon.ObjectWorkspace: false, addon.ObjectMachine: false, addon.ObjectPano: false} {
				if ok, err := s.h.Authorize(t.Context(), addon.AuthzRequest{UserID: bob, Scope: "lister:read", ObjectType: of, ObjectID: ids[of]}); ok != want || err != nil {
					t.Errorf("another add-on, about Bob and the %s: %v, %v", of, ok, err)
				}
			}
		})
	})
}

// A workspace keeps its organization through the server's own changes to it.
func TestAWorkspaceKeepsItsOrganization(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, true)
		s.AddUser(ada, "Ada")
		org := s.organization(ada)
		call := func(method, path, body string) {
			t.Helper()
			if code, got := s.Call(ada, method, path, body); code/100 != 2 {
				t.Fatalf("%s %s: %d %s", method, path, code, got)
			}
		}
		id := func(name string) int64 {
			t.Helper()
			var id int64
			must(t, s.DB().Table("workspaces").Where("name = ?", name).Pluck("id", &id).Error)
			return id
		}
		call("POST", "/workspaces", `{"workspace":{"name":"alpha"}}`)
		first := id("alpha")
		call("POST", "/workspaces/"+b62(first)+"/reset-id", "{}")
		second := id("alpha")
		if second == first || s.relation(addon.ObjectWorkspace, second) != org || s.relation(addon.ObjectWorkspace, first) != 0 {
			t.Errorf("after the reset, %d is in %d and %d in %d", first, s.relation(addon.ObjectWorkspace, first), second, s.relation(addon.ObjectWorkspace, second))
		}
		call("POST", "/workspaces/"+b62(second)+"/forks", `{"name":"beta"}`)
		fork := id("beta")
		if s.relation(addon.ObjectWorkspace, fork) != org {
			t.Error("the fork has no organization")
		}
		call("POST", "/workspaces/"+b62(fork)+"/merge", "{}")
		var forks int64
		if must(t, s.DB().Table("workspaces").Where("id = ?", fork).Count(&forks).Error); (s.relation(addon.ObjectWorkspace, fork) != 0) != (forks != 0) {
			t.Errorf("after the merge there are %d of the fork, in %d", forks, s.relation(addon.ObjectWorkspace, fork))
		}
		call("POST", "/workspaces", `{"workspace":{"name":"gamma"}}`)
		third := id("gamma")
		if call("DELETE", "/workspaces/"+b62(third), ""); s.relation(addon.ObjectWorkspace, third) != 0 {
			t.Error("the deleted workspace still has one")
		}
		call("GET", "/workspaces/"+b62(second), "")
		call("DELETE", "/account", `{"confirmation":"DELETE ALL MY DATA"}`)
		// Its rows are deleted after the answer, from a queue.
		for wait := time.Now(); s.relation(addon.ObjectWorkspace, second) != 0; time.Sleep(20 * time.Millisecond) {
			if time.Since(wait) > 20*time.Second {
				t.Fatal("the deleted account's workspace still has one")
			}
		}
	})
}

// Another add-on asks the same check through the server.
func TestAnotherAddOnAsks(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, true)
		ids := s.people()
		s.organization(ada)
		s.organization(bob)
		for of, id := range ids {
			for user, want := range map[int64]bool{ada: true, bob: false} {
				r := addon.AuthzRequest{UserID: user, Scope: "lister:read", ObjectType: of, ObjectID: id}
				if ok, err := s.h.Authorize(t.Context(), r); ok != want || err != nil {
					t.Errorf("%s, account %d: %v, %v", of, user, ok, err)
				}
			}
		}
	})
}

// Without the sign-in add-on running, this one does not run and says why, and
// refuses nobody. Once its license has ended the sign-in add-on lets only root
// in, which is its own rule and not asked here.
func TestWithoutTheSignInAddOn(t *testing.T) {
	ended := authntest.AddOn(t, time.Now().Add(-30*24*time.Hour))
	// With no sign-in add-on running, another keeps Ada's account.
	accounts := addontest.AccountsAddOn()
	for name, addOns := range map[string][]addon.AddOn{"not there": {accounts, AddOn}, "license ended": {accounts, ended, AddOn}} {
		t.Run(name, func(t *testing.T) {
			if name == "not there" { // nothing of an earlier test's
				was := authnBuilt
				authnBuilt = func() bool { return false }
				t.Cleanup(func() { authnBuilt = was })
			}
			accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
				s := start(t, config, true, addOns...)
				s.AddUser(ada, "Ada")
				s.insert(addon.ObjectWorkspace, 100, ada)
				if code, body := s.Call(ada, "GET", "/workspaces/"+b62(100), ""); name == "not there" && code != 200 {
					t.Errorf("the owner's workspace answers %d %s", code, body)
				}
				if !slices.ContainsFunc(s.Log(), func(l map[string]any) bool {
					return l["addon"] == "authz" && strings.Contains(fmt.Sprint(l["error"]), "the Sign-in add-on does not run")
				}) {
					t.Error("the log does not say why the add-on does not run")
				}
				if s.relation(addon.ObjectWorkspace, 100) != 0 {
					t.Error("the add-on filled its table without an organization to give")
				}
			})
		})
	}
}

func TestALicenseIsAskedForAtItsOwnAddress(t *testing.T) {
	if AddOn.LicenseEmail != "license@agentrq.com" {
		t.Errorf("LicenseEmail = %q", AddOn.LicenseEmail)
	}
}

// What another add-on asks to know whether its route is in the table.
func TestAdminOnly(t *testing.T) {
	if !AdminOnly("billing:read") || AdminOnly("organization_membership:delete") {
		t.Error("billing is an admin's, and leaving is every member's")
	}
}
