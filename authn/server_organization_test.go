// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	colleagues "github.com/agentrq/agentrq-pro/internal/organization"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// rootEmail is the address the server knows its root account by.
const rootEmail = repository.RootEmail

// starts are the starts of one server, one after the other, on one database.
type starts struct {
	t      *testing.T
	config map[string]string
}

// onEachDatabase runs run on SQLite, and on Postgres when
// AGENTRQ_TEST_POSTGRES_DSN names one.
func onEachDatabase(t *testing.T, run func(s *starts)) {
	t.Run("sqlite", func(t *testing.T) {
		dir := t.TempDir()
		run(&starts{t, map[string]string{
			"storage": fmt.Sprintf("dir: %q", dir),
			"sqlite":  fmt.Sprintf("dsn: %q", "file:"+filepath.Join(dir, "agentrq.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"),
		}})
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("AGENTRQ_TEST_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("AGENTRQ_TEST_POSTGRES_DSN is not set")
		}
		admin, err := columnstest.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
		must(t, err)
		name := fmt.Sprintf("authn_server_%d", time.Now().UnixNano())
		must(t, admin.Exec("CREATE DATABASE "+name).Error)
		t.Cleanup(func() { admin.Exec("DROP DATABASE " + name + " WITH (FORCE)") })
		run(&starts{t, map[string]string{
			"storage":  fmt.Sprintf("dir: %q", t.TempDir()),
			"postgres": fmt.Sprintf("enabled: true\ndsn: %q", dsn+" dbname="+name),
		}})
	})
}

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// start starts the server with the add-on on or off, has then do its part,
// and stops it.
func (st *starts) start(name string, on bool, then func(t *testing.T, s *site)) {
	st.t.Run(name, func(t *testing.T) {
		blocks := maps.Clone(st.config)
		blocks["authn"] = fmt.Sprintf("enabled: %v", on)
		s := serve(t, blocks, nil)
		then(t, s)
		s.forgetBlock()
	})
}

// forgetBlock has the next start take the add-on's block from its config: the
// server keeps the first it had.
func (s *site) forgetBlock() {
	s.t.Helper()
	must(s.t, s.DB().Exec("DELETE FROM _app_configurations WHERE config_key = 'authn'").Error)
}

// putBack moves the accounts back into the server's own table, as the restore
// command does, and makes the add-on's again, as the next start does.
func (s *site) putBack() {
	s.t.Helper()
	_, err := mover(s.Host("authn")).GiveBack()
	must(s.t, err)
	must(s.t, MakeTables(s.DB(), &model.Account{}))
}

// addRoot makes root's account, under id, as an earlier release kept it.
func (s *site) addRoot(id int64) {
	s.t.Helper()
	accountidtest.AddUser(s.t, s.Server, id, "Root")
	must(s.t, s.DB().Exec("UPDATE users SET email = ? WHERE id = ?", rootEmail, id).Error)
}

// organizations are who has which organization, "membership:account:role:
// organization" by membership, and how many organizations there are. In one
// query, as an account may be deleted meanwhile.
func (s *site) organizations() []string {
	s.t.Helper()
	var rows []string
	must(s.t, s.DB().Raw(`SELECT line FROM (
	SELECT 0 AS last, id, CONCAT(id, ':', user_id, ':', role, ':', organization_id) AS line FROM addon_authn_members
	UNION ALL SELECT 1, 0, CONCAT(COUNT(*), '') FROM addon_authn_organizations WHERE name = 'Personal' AND plan = 1
) AS both_tables ORDER BY last, id`).Scan(&rows).Error)
	return rows
}

// owners are the accounts with an organization of their own, each its admin,
// and it fails the test when a row is anything else.
func (s *site) owners() []int64 {
	s.t.Helper()
	rows := s.organizations()
	var out []int64
	for _, r := range rows[:len(rows)-1] {
		var id, user, role, org int64
		if n, _ := fmt.Sscanf(strings.ReplaceAll(r, ":", " "), "%d %d %d %d", &id, &user, &role, &org); n != 4 || id != user || role != 1 || org == user {
			s.t.Errorf("a membership is %s", r)
		}
		out = append(out, user)
	}
	if rows[len(rows)-1] != fmt.Sprint(len(out)) {
		s.t.Errorf("%s organizations for %d people", rows[len(rows)-1], len(out))
	}
	return out
}

func (s *site) wantOwners(when string, want ...int64) {
	s.t.Helper()
	if got := s.owners(); !slices.Equal(got, want) {
		s.t.Errorf("%s: the accounts with an organization are %v, want %v", when, got, want)
	}
}

// organization is what the API answers of a person's.
type organization struct {
	ID, Name, Plan string
	Members        []struct{ UserID, Name, Email, Role string }
}

func (s *site) organization(user int64) organization {
	s.t.Helper()
	status, body := s.Call(user, http.MethodGet, "/organization", "")
	var got struct{ Organization organization }
	if err := json.Unmarshal([]byte(body), &got); status != http.StatusOK || err != nil {
		s.t.Fatalf("the organization of %d answers %d %s", user, status, body)
	}
	return got.Organization
}

func b62(id int64) string { return monoflake.ID(id).String() }

// An upgrade gives everyone an organization, root too and a deleted account
// not; another start changes nothing; and an account made by an older release,
// after the accounts were put back for it, has its own once the add-on is on.
func TestEveryAccountGetsAnOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		var before []string
		st.start("before", false, func(t *testing.T, s *site) {
			s.addRoot(1)
			for id := int64(101); id <= 140; id++ {
				accountidtest.AddUser(t, s.Server, id, fmt.Sprint("p", id))
			}
			accountidtest.AddUser(t, s.Server, 50, "Gone")
			must(t, s.DB().Exec("UPDATE users SET deleted_at = ? WHERE id = 50", time.Now()).Error)
			s.wantOwners("before")
			if status, _ := s.Call(1, http.MethodGet, "/organization", ""); status != http.StatusNotFound {
				t.Errorf("off, the route answers %d", status)
			}
		})
		want := []int64{1}
		for id := int64(101); id <= 140; id++ {
			want = append(want, id)
		}
		counted := func(t *testing.T, s *site, accounts, created float64) {
			if !slices.ContainsFunc(s.Log(), func(l map[string]any) bool {
				return l["accounts"] == accounts && l["organizations"] == accounts && l["admins"] == accounts && l["created"] == created
			}) {
				t.Errorf("the log has no count of %v accounts, %v created", accounts, created)
			}
		}
		st.start("upgraded", true, func(t *testing.T, s *site) {
			s.wantOwners("upgraded", want...)
			counted(t, s, 41, 41)
			before = s.organizations()
		})
		st.start("again", true, func(t *testing.T, s *site) {
			counted(t, s, 41, 0)
			if got := s.organizations(); !slices.Equal(got, before) {
				t.Errorf("a second start left %v, want %v", got, before)
			}
		})
		st.start("put back", true, func(_ *testing.T, s *site) { s.putBack() })
		st.start("off", false, func(t *testing.T, s *site) {
			accountidtest.AddUser(t, s.Server, 200, "Late")
			s.wantOwners("off", want...)
		})
		st.start("on again", true, func(t *testing.T, s *site) {
			s.wantOwners("on again", append(want, 200)...)
			counted(t, s, 42, 1)
			if got := s.organizations(); !slices.Equal(got[:41], before[:41]) {
				t.Errorf("the ones from before are %v, want %v", got[:41], before[:41])
			}
		})
	})
}

// A start that would leave someone without an organization stops.
func TestAStartStopsOnAMismatch(t *testing.T) {
	s := serve(t, nil, nil)
	s.AddUser(7, "Ada")
	s.AddUser(8, "Bob")
	s.organization(7)
	must(t, s.DB().Exec("DELETE FROM addon_authn_organizations").Error)
	before := s.organizations()
	parts, err := AddOn.Build(s.Host("authn"))
	must(t, err)
	if err := parts.Start(t.Context()); !errors.Is(err, controller.ErrPersonal) || !strings.Contains(err.Error(), "3 accounts, 3 admins of their own, 1 organizations") {
		t.Errorf("the start says %v", err)
	}
	if got := s.organizations(); !slices.Equal(got, before) {
		t.Errorf("it left %v, want %v", got, before)
	}
}

// A new person has an organization as soon as they are signed in, and keeps
// it when they come back.
func TestAFirstSignInMakesAnOrganization(t *testing.T) {
	s := serve(t, nil, nil)
	callback := s.browser()
	at := callback.leave("google")
	callback.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	callback.open(at) // no request after it
	owners := s.owners()
	if len(owners) != 2 || owners[0] != 1 {
		t.Fatalf("signed in, the accounts with an organization are %v", owners)
	}
	owners = owners[1:] // root's was there
	first := s.organizations()
	got := s.organization(owners[0])
	if got.Name != "Personal" || got.Plan != "licensed" || len(got.Members) != 1 || got.Members[0] != (struct{ UserID, Name, Email, Role string }{b62(owners[0]), ada.name, ada.email, "admin"}) {
		t.Errorf("their organization is %+v", got)
	}
	s.browser().signIn("github", "")
	if again := s.organizations(); !slices.Equal(again, first) {
		t.Errorf("signed in again, they have %v, want %v", again, first)
	}
}

// The Organization tab says what everybody works on: the license the add-on
// runs on, with its type alone. What is stored stays, for an add-on with plans
// that is turned on later.
func TestThePlanIsTheLicense(t *testing.T) {
	good := map[string]license.License{
		"commercial-key":    {Type: license.Commercial, ServerName: "agentrq.example"},
		"noncommercial-key": {Type: license.NonCommercial, ServerName: "agentrq.example"},
		"older-key":         {ServerName: "agentrq.example"},
	}
	for name, c := range map[string]struct{ server, teams, want string }{
		"a commercial key":                 {"commercial-key", "", `"licensed","licenseType":"commercial"`},
		"a noncommercial key":              {"noncommercial-key", "", `"licensed","licenseType":"noncommercial"`},
		"a key whose type cannot be read":  {"older-key", "", `"licensed"`},
		"Teams' own, none of the server's": {"", "noncommercial-key", `"licensed","licenseType":"noncommercial"`},
		"the server's goes before Teams'":  {"commercial-key", "noncommercial-key", `"licensed","licenseType":"commercial"`},
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, map[string]string{"teams": "licenseKey: " + c.teams}, func(h *addon.Host) {
				fakeCover(t, good)
				h.LicenseEdition, h.LicenseKey = license.NonCommercial, c.server
			})
			s.AddUser(101, "Ada")
			status, body := s.Call(101, http.MethodGet, "/organization", "")
			if status != http.StatusOK || !strings.Contains(body, `"name":"Personal","unnamed":true,"plan":`+c.want+`,"invitePeople":false,"people":1,"invited":0,"seats":0,"members":[`) || strings.Contains(body, "agentrq.example") || strings.Contains(body, "-key") {
				t.Errorf("%d %s", status, body)
			}
			var plans []int
			if must(t, s.DB().Table("addon_authn_organizations").Distinct().Pluck("plan", &plans).Error); !slices.Equal(plans, []int{int(model.PlanFree)}) {
				t.Errorf("stored as %v", plans)
			}
		})
	}
}

// The same person signing in many times at once has one organization.
func TestFirstSignInsAtOnceMakeOneOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("on", true, func(t *testing.T, s *site) {
			var wg sync.WaitGroup
			var browsers []*browser
			for i := range 8 {
				b := s.browser()
				callback := b.leave([]string{"google", "github"}[i%2])
				browsers = append(browsers, b)
				wg.Go(func() {
					if res, err := b.Get(callback); err != nil {
						t.Error(err)
					} else {
						res.Body.Close()
					}
				})
			}
			wg.Wait()
			// The server may refuse one of two that make an account at once;
			// everyone who is in is the same person.
			in := map[string]bool{}
			for _, b := range browsers {
				if id := b.me().ID; id != "" {
					in[id] = true
				}
			}
			if owners := s.owners(); len(owners) != 2 || len(in) != 1 || !in[b62(owners[1])] {
				t.Errorf("signed in as %v, with organizations of %v", in, owners)
			}
		})
	})
}

// failMembers fails each write of a membership, and every read of one too
// when reads.
func (s *site) failMembers(reads bool) {
	s.FailDB(func(op string, tx *gorm.DB) error {
		if tx.Statement.Table == "addon_authn_members" && (op == "create" || reads && op == "query") {
			return errors.New("database unavailable")
		}
		return nil
	})
}

// A person whose organization could not be made is signed in all the same,
// refused while it cannot be, and has it, once, at the next request.
func TestAnOrganizationNotMadeIsMadeLater(t *testing.T) {
	s := serve(t, nil, nil)
	b := s.browser()
	s.failMembers(false)
	if end := b.signIn("google", ""); end != "/login?error=signInFailed" {
		t.Fatalf("the sign-in ends at %q", end)
	}
	s.wantOwners("while it fails", 1)
	s.FailDB(nil)
	var user int64
	must(t, s.DB().Raw("SELECT id FROM addon_authn_users WHERE email = ?", ada.email).Scan(&user).Error)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if status, body := s.Call(user, http.MethodGet, "/workspaces", ""); status != http.StatusOK {
				t.Errorf("a request answers %d %s", status, body)
			}
		})
	}
	wg.Wait()
	s.wantOwners("the next requests", 1, user)
	b.signIn("google", "")
	if who := b.me(); who.ID != b62(user) {
		t.Errorf("signed in as %+v", who)
	}
}

// While the organizations cannot be read nobody but root is let in, nor
// signed out; an account that is gone is.
func TestARequestWithoutAnOrganizationIsRefused(t *testing.T) {
	s := serve(t, nil, nil)
	s.AddUser(7, "Ada")
	s.organization(7)
	s.failMembers(true)
	for _, path := range []string{"/auth/user", "/organization", "/workspaces"} {
		if status, body := s.Call(7, http.MethodGet, path, ""); status != http.StatusServiceUnavailable {
			t.Errorf("%s answers %d %s", path, status, body)
		}
	}
	s.FailDB(nil)
	if status, _ := s.Call(7, http.MethodGet, "/workspaces", ""); status != http.StatusOK {
		t.Errorf("once they can, it answers %d", status)
	}
	if status, _ := s.Call(9, http.MethodGet, "/organization", ""); status != http.StatusUnauthorized {
		t.Errorf("an account that is not there answers %d", status)
	}
	s.wantOwners("after", 1, 7)
}

// whoami is an add-on that answers which organization the server says a
// request is from.
var whoami = addon.AddOn{
	Name: "whoami", Block: "whoami",
	Build: func(h addon.Host) (addon.Parts, error) {
		return addon.Parts{Routes: func(r fiber.Router) {
			r.Get("/whoami", func(c fiber.Ctx) error {
				id := h.Identity(c)
				return c.SendString(b62(id.UserID) + " " + b62(id.OrganizationID))
			}).Name("whoami:read")
		}}, nil
	},
}

// Each person's requests are from their own organization, and it is the one
// the API answers, with nobody else in it: also for a member of another's.
func TestNobodyGetsAnothersOrganization(t *testing.T) {
	s := serve(t, nil, nil, whoami)
	people := map[int64]string{7: "Ada", 8: "Bob", 9: "Cy"}
	of := map[int64]string{}
	for id, name := range people {
		s.AddUser(id, name)
		of[id] = s.organization(id).ID
	}
	// Ada is in Bob's too, since before she had her own.
	must(t, s.DB().Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role) VALUES (3, ?, ?, 7, 2)",
		time.Now().Add(-time.Hour), monoflake.IDFromBase62(of[8]).Int64()).Error)
	if of[7] == of[8] || of[8] == of[9] || of[7] == of[9] {
		t.Errorf("people share an organization: %v", of)
	}
	for id, name := range people {
		if _, body := s.Call(id, http.MethodGet, "/whoami", ""); body != b62(id)+" "+of[id] {
			t.Errorf("%s's request is from %q, want %q", name, body, of[id])
		}
		got := s.organization(id)
		var who []string
		for _, m := range got.Members {
			who = append(who, m.Name+" "+m.Role)
		}
		want := []string{name + " admin"}
		if id == 8 {
			want = []string{"Ada member", "Bob admin"}
		}
		slices.Sort(who)
		if got.ID != of[id] || !slices.Equal(who, want) {
			t.Errorf("%s is answered %+v", name, got)
		}
	}
	if status, _ := s.Call(0, http.MethodGet, "/organization", ""); status != http.StatusUnauthorized {
		t.Errorf("nobody is answered %d", status)
	}
}

// A person who deletes their account takes their organization with them, and
// nobody else's: with the add-on on, and off, once the accounts were put back.
func TestDeletingAnAccountDeletesItsOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		remove := func(t *testing.T, s *site, user int64, left ...int64) {
			t.Helper()
			if status, body := s.Call(user, http.MethodDelete, "/account", `{"confirmation":"DELETE ALL MY DATA"}`); status != http.StatusNoContent {
				t.Fatalf("deleting the account answers %d %s", status, body)
			}
			for end := time.Now().Add(10 * time.Second); len(s.owners()) > len(left) && time.Now().Before(end); {
				time.Sleep(20 * time.Millisecond)
			}
			s.wantOwners("deleted", left...)
		}
		st.start("on", true, func(t *testing.T, s *site) {
			for id, name := range map[int64]string{7: "Ada", 8: "Bob", 9: "Cy"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			remove(t, s, 7, 1, 8, 9)
			s.putBack()
		})
		// Off, only root signs in: another sign-in add-on, with another keeping
		// the accounts, has Bob delete theirs.
		st.t.Run("off", func(t *testing.T) {
			blocks := maps.Clone(st.config)
			blocks["authn"] = "enabled: false"
			s := serve(t, blocks, nil, addontest.SignInAddOn(), addontest.AccountsAddOn())
			remove(t, s, 8, 1, 9)
			s.forgetBlock()
		})
		st.start("after", true, func(t *testing.T, s *site) { s.wantOwners("after", 1, 9) })
	})
}

// Root keeps its organization when the server moves it to id 1, whether the
// add-on is on or off then, or not in the server at all.
func TestRootKeepsItsOrganization(t *testing.T) {
	for name, during := range map[string]func(st *starts){
		"on":  func(st *starts) { st.start("the move", true, func(*testing.T, *site) {}) },
		"off": func(st *starts) { st.start("the move", false, func(*testing.T, *site) {}) },
		"not linked": func(st *starts) {
			st.t.Run("the move", func(t *testing.T) { servertest.Start(t, servertest.Options{Config: st.config}) })
		},
	} {
		t.Run(name, func(t *testing.T) {
			onEachDatabase(t, func(st *starts) {
				var org string
				st.start("before", true, func(t *testing.T, s *site) {
					s.AddUser(42, "Root")
					s.AddUser(7, "Ada")
					s.organization(7)
					org = s.organization(42).ID
					// As an older release left them, root never signed in under 1.
					s.putBack()
					must(t, s.DB().Exec("DELETE FROM users WHERE id = 1").Error, s.DB().Exec("UPDATE users SET email = ? WHERE id = 42", rootEmail).Error,
						s.DB().Exec("DELETE FROM addon_authn_organizations WHERE id = (SELECT organization_id FROM addon_authn_members WHERE id = 1)").Error,
						s.DB().Exec("DELETE FROM addon_authn_members WHERE id = 1").Error)
				})
				during(st)
				st.start("after", true, func(t *testing.T, s *site) {
					s.wantOwners("moved", 1, 7)
					if got := s.organization(1); got.ID != org || got.Members[0].UserID != b62(1) || got.Members[0].Email != rootEmail {
						t.Errorf("root's organization is %+v, want %s", got, org)
					}
				})
			})
		})
	}
}

// What another add-on joins: each account's own membership, under the
// account's id, and the organizations there are.
func TestMembershipsAndOrganizations(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("off", false, func(t *testing.T, s *site) { accountidtest.AddUser(t, s.Server, 7, "Ada") })
		st.start("on", true, func(t *testing.T, s *site) {
			if Inviting() {
				t.Error("nobody turned inviting on")
			}
			if !Built() {
				t.Error("the add-on runs, and Built says it does not")
			}
			var members []struct{ ID, OrganizationID, UserID int64 }
			var orgs []int64
			must(t, Memberships(s.DB()).Order("id").Find(&members).Error, Organizations(s.DB()).Pluck("id", &orgs).Error)
			if len(members) != 2 || members[1].ID != 7 || members[1].UserID != 7 || len(orgs) != 2 || !slices.Contains(orgs, members[1].OrganizationID) {
				t.Errorf("the memberships are %+v, and the organizations %v", members, orgs)
			}
			var names []string
			if must(t, OrganizationNames(s.DB()).Pluck("name", &names).Error); len(names) != 2 || names[0] == "" {
				t.Errorf("they are called %q", names)
			}
			var people []struct{ Name, Email string }
			if must(t, People(s.DB()).Scan(&people).Error); len(people) != 1 || people[0].Name != "Ada" || people[0].Email != "ada@example.com" {
				t.Errorf("the people are %+v", people)
			}
			var admins []int64
			if must(t, Admins(s.DB()).Pluck("user_id", &admins).Error); len(admins) != 2 || !slices.Contains(admins, 7) {
				t.Errorf("the admins are %v", admins)
			}
			for user, want := range map[int64]bool{7: true, 8: false} {
				if held, err := HoldOrganization(s.DB(), user); held != want || err != nil {
					t.Errorf("the organization of %d is held: %v, %v", user, held, err)
				}
				id := int64(1) // of none
				if want {
					id = monoflake.IDFromBase62(s.organization(user).ID).Int64()
				}
				if held, err := HoldPeople(s.DB(), id); held != want || err != nil {
					t.Errorf("the people of organization %d are held: %v, %v", id, held, err)
				}
			}
		})
	})
}

// What another add-on finds an organization's accounts by.
func TestAccountsOfAnOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("on", true, func(t *testing.T, s *site) {
			s.AddUser(7, "Ada")
			s.Call(7, "GET", "/organization", "")
			org := monoflake.IDFromBase62(s.organization(7).ID).Int64()
			var ids []int64
			must(t, OrganizationAccounts(s.DB(), org).Scan(&ids).Error)
			if !slices.Equal(ids, []int64{7}) {
				t.Errorf("the accounts are %v", ids)
			}
			if person, in, err := AccountOf(s.DB(), 7); err != nil || person != 7 || in != org {
				t.Errorf("account 7 is of %d in %d, %v", person, in, err)
			}
			if all, err := AccountsOf(s.DB(), []int64{7, 8}); err != nil || !slices.Equal(all, []AccountPlace{{ID: 7, UserID: 7, OrganizationID: org}}) {
				t.Errorf("of both: %+v, %v", all, err)
			}
			if _, _, err := AccountOf(s.DB(), 8); !errors.Is(err, ErrNoMembership) {
				t.Errorf("an account of none: %v", err)
			}
			// The add-ons that do not import this one ask through a package both do.
			if in, err := colleagues.Of(s.DB(), 7); err != nil || in != org {
				t.Errorf("account 7 is in %d, %v", in, err)
			}
			if in, err := colleagues.Of(s.DB(), 8); err != nil || in != 8 {
				t.Errorf("an account of none is in %d, %v", in, err)
			}
			if all, err := colleagues.Accounts(s.DB(), org); err != nil || !slices.Equal(all, []int64{7}) {
				t.Errorf("of the organization are %v, %v", all, err)
			}
		})
	})
}

// A start forgets who was to be told of new organizations, so an add-on that
// was turned off is told of none; who asks after it is told.
func TestOnNewOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		told := 0
		tell := func(*gorm.DB, int64) error { told++; return nil }
		OnNewOrganization(tell)
		t.Cleanup(func() { OnNewOrganization(nil) })
		st.start("on", true, func(t *testing.T, s *site) {
			for i, want := range []int{0, 1} {
				id := int64(7 + i)
				s.AddUser(id, "Ada"+strings.Repeat("a", i))
				if status, body := s.Call(id, "GET", "/organization", ""); status != http.StatusOK || told != want {
					t.Errorf("%d: %d %s, told of %d, want %d", id, status, body, told, want)
				}
				OnNewOrganization(tell)
			}
		})
	})
}
