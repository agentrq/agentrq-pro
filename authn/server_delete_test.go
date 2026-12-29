// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// The tests wait for an emptying to be noted as the last one, and make a new
// organization at once.
func init() { settle, heard = 0, 0 }

// Pat has an organization of their own and works in Fay's too. Both are in one
// team, each with a workspace shared into it, and each has tasks with files.
const fay, pat = 7, 8

// withTeams is start with the Teams add-on's tables and hooks beside, off as a
// server has them until an admin turns it on.
func (st *starts) withTeams(name string, then func(t *testing.T, s *site)) {
	st.t.Run(name, func(t *testing.T) {
		blocks := maps.Clone(st.config)
		blocks["authn"] = "{enabled: true}"
		s := serve(t, blocks, nil, teams.AddOn)
		then(t, s)
		s.forgetBlock()
	})
}

// twoOrganizations answers Fay's files, those there are before Pat has any.
func (s *site) twoOrganizations(dir string) []string {
	s.t.Helper()
	s.AddUser(fay, "Fay")
	s.AddUser(pat, "Pat")
	s.organization(fay)
	s.organization(pat)
	s.join(900, pat, fay, 2)
	work := func(account, workspace int64) {
		s.t.Helper()
		s.AddWorkspace(workspace, account, fmt.Sprint("w", workspace))
		text, refused := s.Agent(account, workspace).Tool("task", "create", map[string]any{"title": "t", "body": "work",
			"attachments": []map[string]any{{"filename": "a.txt", "mimeType": "text/plain", "textContent": fmt.Sprint(workspace)}}})
		if refused {
			s.t.Fatal(text)
		}
	}
	work(fay, 700)
	stored := files(s.t, dir)
	if len(stored) == 0 {
		s.t.Fatal("no file is stored")
	}
	work(pat, 800)
	work(pat, 801)
	for _, row := range []any{
		&teammodel.Team{ID: 11, Name: "core", Version: 1},
		&teammodel.TeamMember{ID: 1, TeamID: 11, UserID: fay}, &teammodel.TeamMember{ID: 2, TeamID: 11, UserID: pat},
		&teammodel.TeamWorkspace{ID: 50, TeamID: 11, Name: "backend", NameKey: "backend", Version: 1},
		&teammodel.WorkspaceShare{ID: 1, TeamID: 11, WorkspaceID: 700, UserID: fay, TeamWorkspaceID: 50},
		&teammodel.WorkspaceShare{ID: 2, TeamID: 11, WorkspaceID: 800, UserID: pat, TeamWorkspaceID: 50},
	} {
		must(s.t, s.DB().Create(row).Error)
	}
	return stored
}

// dir is the folder the server stores files in.
func (st *starts) dir() string {
	dir, err := strconv.Unquote(strings.TrimPrefix(st.config["storage"], "dir: "))
	must(st.t, err)
	return dir
}

// wantFiles waits for the stored files to be want.
func wantFiles(t *testing.T, dir string, want []string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		got := files(t, dir)
		if slices.Equal(got, want) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("the stored files are %v, want %v", got, want)
		}
	}
}

// rows are all rows of all tables, each as "table col=value …", of which
// mentioning picks those with one of ids in a column.
func (s *site) rows(mentioning ...int64) []string {
	s.t.Helper()
	db := s.DB()
	tables, err := db.Migrator().GetTables()
	must(s.t, err)
	want := map[string]bool{}
	for _, id := range mentioning {
		want[fmt.Sprint(id)] = true
	}
	var out []string
	for _, table := range tables {
		// Counts are written some time after what they count.
		if strings.HasPrefix(table, "sqlite_") || table == "telemetries" {
			continue
		}
		var found []map[string]any
		must(s.t, db.Table(table).Find(&found).Error)
		for _, row := range found {
			var cols []string
			mentioned := len(want) == 0
			for name, v := range row {
				cols = append(cols, fmt.Sprintf("%s=%v", name, v))
				mentioned = mentioned || want[fmt.Sprint(v)]
			}
			if mentioned {
				slices.Sort(cols)
				out = append(out, table+" "+strings.Join(cols, " "))
			}
		}
	}
	slices.Sort(out)
	return out
}

// ids are those of the account, its workspaces, its tasks and its
// organization.
func (s *site) ids(account int64) []int64 {
	s.t.Helper()
	out := []int64{account}
	for _, q := range []string{"SELECT id FROM workspaces WHERE user_id = ?", "SELECT id FROM tasks WHERE user_id = ?", "SELECT organization_id FROM addon_authn_members WHERE id = ?"} {
		var ids []int64
		must(s.t, s.DB().Raw(q, account).Scan(&ids).Error)
		out = append(out, ids...)
	}
	return out
}

// count is how many rows of table are account's.
func (s *site) count(table string, account int64) (n int64) {
	s.t.Helper()
	must(s.t, s.DB().Table(table).Where("user_id = ?", account).Count(&n).Error)
	return n
}

// emptied waits for the account to have no workspace and no task left.
func (s *site) emptied(account int64) {
	s.t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var done int64
		must(s.t, s.DB().Raw("SELECT COUNT(*) FROM addon_authn_organizations AS o JOIN addon_authn_members AS m ON m.organization_id = o.id WHERE m.id = ? AND o.emptied_at IS NOT NULL", account).Scan(&done).Error)
		if done > 0 {
			break
		}
		if time.Now().After(end) {
			s.t.Fatalf("the account %d is not emptied", account)
		}
	}
	for _, table := range []string{"workspaces", "tasks"} {
		if n := s.count(table, account); n != 0 {
			s.t.Errorf("%d rows of %s stay", n, table)
		}
	}
}

// files are the stored files, with their size. The server may be deleting some
// meanwhile: what is gone by the time it is looked at is not stored.
func files(t *testing.T, dir string) []string {
	var out []string
	must(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		// The server's queues write files of their own.
		if err == nil && d.IsDir() && d.Name() == "queues" {
			return fs.SkipDir
		}
		if path != dir && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() || strings.Contains(d.Name(), "agentrq.db") {
			return err
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		out = append(out, fmt.Sprintf("%s %d", path, info.Size()))
		return nil
	}))
	return out
}

const organizationPath = "/organization"

// deletable is whether person is told, on account, that they may delete the
// organization they see.
func deletable(t *testing.T, s *site, person, account int64, want bool) {
	t.Helper()
	body := s.want(person, account, http.MethodGet, organizationPath, "", http.StatusOK, "")
	if got := strings.Contains(body, `"deletable":true`); got != want {
		t.Errorf("%d on %d: deletable %v, want %v", person, account, got, want)
	}
}

func named(name string) string { return `{"name":"` + name + `"}` }

// Somebody in two organizations deletes their own one: it is closed at once,
// its account is emptied, and nothing of the other one changes.
func TestSomebodyDeletesTheirOwnOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		var theirs, organizations, stored []string
		var others []int64
		st.withTeams("on", func(t *testing.T, s *site) {
			stored = s.twoOrganizations(st.dir())
			others = s.ids(fay)
			theirs = s.rows(others...)

			// Who may not.
			s.want(fay, fay, http.MethodDelete, organizationPath, named("Personal"), http.StatusConflict, "onlyOrganization")
			s.want(pat, 900, http.MethodDelete, organizationPath, named("Personal"), http.StatusForbidden, "notFounder")
			s.want(pat, pat, http.MethodDelete, organizationPath, named("personal?"), http.StatusUnprocessableEntity, "nameNotTyped")
			s.want(pat, pat, http.MethodDelete, organizationPath, `[`, http.StatusUnprocessableEntity, "invalid")
			s.join(901, fay, pat, 2)
			s.want(pat, pat, http.MethodDelete, organizationPath, named("Personal"), http.StatusConflict, "notAlone")
			deletable(t, s, pat, pat, false)
			must(t, s.DB().Exec("DELETE FROM addon_authn_members WHERE id = 901").Error)
			s.want(pat, pat, http.MethodGet, organizationPath, "", http.StatusOK, `"deletable":true`)
			deletable(t, s, fay, fay, false)
			deletable(t, s, pat, 900, false)
			if n := s.count("tasks", pat); n != 2 {
				t.Fatalf("Pat has %d tasks", n)
			}

			s.want(pat, pat, http.MethodDelete, organizationPath, named(" Personal "), http.StatusNoContent, "")

			// Closed at once: they are in no organization of their own, and may
			// answer invitations, make one, take their data or leave.
			s.want(pat, pat, http.MethodGet, "/workspaces", "", http.StatusForbidden, "no_account")
			list := `{"accounts":[{"accountId":"` + b62(900) + `","name":"Fay","role":"member"}],"canCreate":true}`
			if status, body := s.Call(pat, http.MethodGet, "/organizations", ""); status != http.StatusOK || body != list {
				t.Errorf("Pat's list: %d %s, want %s", status, body, list)
			}
			s.want(pat, pat, http.MethodGet, organizationPath, "", http.StatusForbidden, "no_account")
			s.want(pat, pat, http.MethodDelete, organizationPath, named("Personal"), http.StatusForbidden, "no_account")
			// Signed in still, and told so: the app moves them to where they belong.
			s.want(pat, pat, http.MethodGet, "/auth/user", "", http.StatusOK, `"noAccount"`)
			s.want(pat, 900, http.MethodGet, "/workspaces", "", http.StatusOK, "")

			s.emptied(pat)
			if got := s.rows(others...); !slices.Equal(got, theirs) {
				t.Errorf("Fay's rows are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(theirs, "\n"))
			}
			wantFiles(t, st.dir(), stored)
			organizations = s.rows()
		})
		st.withTeams("again", func(t *testing.T, s *site) {
			s.want(pat, pat, http.MethodGet, "/workspaces", "", http.StatusForbidden, "no_account")
			s.want(pat, pat, http.MethodGet, organizationPath, "", http.StatusForbidden, "no_account")
			if got := s.rows(others...); !slices.Equal(got, theirs) {
				t.Errorf("after a start Fay's rows are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(theirs, "\n"))
			}
			// Nothing is made again.
			kept := func(rows []string) []string {
				return slices.DeleteFunc(slices.Clone(rows), func(r string) bool { return !strings.HasPrefix(r, "addon_authn_organizations ") })
			}
			if got := kept(s.rows()); !slices.Equal(got, kept(organizations)) {
				t.Errorf("after a start the organizations are %v, want %v", got, kept(organizations))
			}
		})
	})
}

// A deletion that was stopped in the middle is finished by the next start, and
// the organization stays closed meanwhile.
func TestAnInterruptedDeletionIsFinished(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.withTeams("stopped", func(t *testing.T, s *site) {
			s.twoOrganizations(st.dir())
			var mu sync.Mutex
			tried := 0
			s.FailDB(func(op string, tx *gorm.DB) error {
				if tx.Statement.Table == "tasks" && op == "delete" {
					mu.Lock()
					defer mu.Unlock()
					tried++
					return errors.New("the server went away")
				}
				return nil
			})
			s.want(pat, pat, http.MethodDelete, organizationPath, named("Personal"), http.StatusNoContent, "")
			for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				mu.Lock()
				n := tried
				mu.Unlock()
				if n > 0 {
					break
				}
				if time.Now().After(end) {
					t.Fatal("the account was never emptied")
				}
			}
			s.want(pat, pat, http.MethodGet, "/workspaces", "", http.StatusForbidden, "no_account")
			if n := s.count("workspaces", pat); n != 2 {
				t.Errorf("half done: %d workspaces", n)
			}
		})
		st.withTeams("after", func(t *testing.T, s *site) {
			s.emptied(pat)
			s.want(fay, fay, http.MethodGet, "/workspaces", "", http.StatusOK, "w700")
		})
	})
}

// What is written after the account was emptied, as by a server that had not
// heard of the closing yet, goes too.
func TestWhatIsMadeAfterADeletedOrganizationWasEmptiedGoesToo(t *testing.T) {
	// Deleted just now all test long, until it is dated back below.
	setTimes(t, 500*time.Millisecond, time.Hour)
	onEachDatabase(t, func(st *starts) {
		st.withTeams("late", func(t *testing.T, s *site) {
			s.twoOrganizations(st.dir())
			gone := func(what string) {
				t.Helper()
				for end := time.Now().Add(20 * time.Second); s.count("workspaces", pat) != 0; time.Sleep(20 * time.Millisecond) {
					if time.Now().After(end) {
						t.Fatal(what)
					}
				}
			}
			s.want(pat, pat, http.MethodDelete, organizationPath, named("Personal"), http.StatusNoContent, "")
			gone("the account was never emptied")
			s.AddWorkspace(802, pat, "late")
			gone("what was made after the first emptying stays")
			// SQLite may say it is busy, while an emptying writes.
			for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				err := s.DB().Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE deleted_at IS NOT NULL", time.Now().UTC().Add(-2*time.Hour)).Error
				if err == nil {
					break
				}
				if time.Now().After(end) {
					t.Fatal(err)
				}
			}
			s.emptied(pat)
			s.want(fay, fay, http.MethodGet, "/workspaces", "", http.StatusOK, "w700")
		})
	})
}

// setTimes has the servers this test starts look and settle so.
func setTimes(t *testing.T, look, done time.Duration) {
	t.Helper()
	before, settled := every, settle
	every, settle = look, done
	t.Cleanup(func() { every, settle = before, settled })
}

// Somebody accepting an invitation as the organization is deleted either has
// the deletion refused or finds the invitation gone.
func TestJoiningAsAnOrganizationIsDeleted(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.inviting(func(t *testing.T, s *site) {
			const rounds = 12
			for i := range int64(rounds) {
				founder, invited := 100+i, 200+i
				s.AddUser(founder, fmt.Sprint("f", i))
				s.AddUser(invited, fmt.Sprint("i", i))
				s.organization(founder)
				s.organization(invited)
				s.join(1000+i, founder, invited, 2)
				s.name(founder)
				invitation, _ := s.invite(founder, founder, "i"+fmt.Sprint(i)+"@example.com", "member")
				var wg sync.WaitGroup
				var deleted, joined int
				wg.Go(func() {
					deleted, _ = s.callOn(founder, founder, http.MethodDelete, organizationPath, named("Engine Works"))
				})
				wg.Go(func() {
					joined, _ = s.callOn(invited, invited, http.MethodPost, invitedPath+"/"+invitation+"/accept", "")
				})
				wg.Wait()
				var members, gone int64
				organization := monoflake.IDFromBase62(s.ownOrganization(founder)).Int64()
				must(t, s.DB().Table("addon_authn_members").Where("organization_id = ?", organization).Count(&members).Error)
				must(t, s.DB().Table("addon_authn_organizations").Where("id = ? AND deleted_at IS NOT NULL", organization).Count(&gone).Error)
				switch {
				case deleted == http.StatusNoContent && joined == http.StatusNotFound && gone == 1 && members == 1:
				case deleted == http.StatusConflict && joined == http.StatusOK && gone == 0 && members == 2:
				default:
					t.Errorf("round %d: deleting answers %d and accepting %d, deleted %d, with %d members", i, deleted, joined, gone, members)
				}
			}
		})
	})
}

// Somebody who deleted their organization and was then removed from their last
// other one is on a closed account, and says yes to whoever invites them next.
func TestSomebodyInNoOrganizationAcceptsAnInvitation(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.inviting(func(t *testing.T, s *site) {
			const sam = 9
			for id, name := range map[int64]string{fay: "Fay", pat: "Pat", sam: "Sam"} {
				s.AddUser(id, name)
				s.organization(id)
			}
			s.join(900, pat, fay, 2)
			s.want(pat, pat, http.MethodDelete, organizationPath, named("Personal"), http.StatusNoContent, "")
			s.want(fay, fay, http.MethodDelete, membersPath(pat), "", http.StatusNoContent, "")
			s.want(pat, pat, http.MethodGet, "/workspaces", "", http.StatusForbidden, "no_account")

			s.name(sam)
			invitation, _ := s.invite(sam, sam, "pat@example.com", "member")
			s.want(pat, pat, http.MethodGet, invitedPath, "", http.StatusOK, invitation)
			s.want(pat, pat, http.MethodPost, invitedPath+"/"+invitation+"/accept", "", http.StatusOK, `"accountId":"`)
			s.want(pat, s.accountIn(pat, sam), http.MethodGet, "/workspaces", "", http.StatusOK, "")
		})
	})
}

// ownOrganization is the id of the account's own organization, deleted or not.
func (s *site) ownOrganization(account int64) string {
	s.t.Helper()
	var id int64
	must(s.t, s.DB().Raw("SELECT organization_id FROM addon_authn_members WHERE id = ?", account).Scan(&id).Error)
	return b62(id)
}

// Two servers on one database: one deletes, both refuse the account, and of
// both emptying it at once one does.
func TestOfTwoServersOneEmptiesADeletedOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.withTeams("two", func(t *testing.T, first *site) {
			first.twoOrganizations(st.dir())
			blocks := maps.Clone(st.config)
			blocks["authn"] = "{enabled: true}"
			one := closing.deletions
			second := serve(t, blocks, nil)
			two := closing.deletions

			// Marked as a deletion marks it, with neither server told: what
			// each then does, at the same moment.
			must(t, first.DB().Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE id = (SELECT organization_id FROM addon_authn_members WHERE id = ?)", time.Now().UTC().Add(-time.Hour), pat).Error)
			var wg sync.WaitGroup
			for _, d := range []controller.Deletions{one, two} {
				wg.Go(func() {
					if err := d.Empty(t.Context()); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			first.emptied(pat)
			lines := 0
			for _, l := range slices.Concat(first.Log(), second.Log()) {
				if l["message"] == "account emptied" {
					lines++
				}
			}
			if lines != 1 {
				t.Errorf("the account was emptied %d times", lines)
			}

			// What one deletes the other refuses too, and lists as closed.
			const sam = 9
			first.AddUser(sam, "Sam")
			first.organization(sam)
			first.join(901, sam, fay, 2)
			second.want(sam, sam, http.MethodGet, "/workspaces", "", http.StatusOK, "")
			first.want(sam, sam, http.MethodDelete, organizationPath, named("Personal"), http.StatusNoContent, "")
			second.want(sam, sam, http.MethodGet, "/workspaces", "", http.StatusForbidden, "no_account")
			if closed, err := two.ClosedAccounts(t.Context()); err != nil || !slices.Contains(closed, sam) {
				t.Errorf("the other server closes %v, %v", closed, err)
			}
			second.want(fay, fay, http.MethodGet, "/workspaces", "", http.StatusOK, "w700")
		})
	})
}

// Somebody who deleted their own organization, and later leaves the other one,
// is in none: they sign in again and make a new one, with nothing of the old.
func TestSomebodyWhoDeletedTheirOrganizationMakesANewOne(t *testing.T) {
	// Emptied once by the job, and no more: the making does the rest.
	setTimes(t, time.Hour, time.Hour)
	onEachDatabase(t, func(st *starts) {
		st.withTeams("anew", func(t *testing.T, s *site) {
			stored := s.twoOrganizations(st.dir())
			old := s.ownOrganization(pat)
			s.want(pat, pat, http.MethodDelete, organizationPath, named("Personal"), http.StatusNoContent, "")
			for end := time.Now().Add(20 * time.Second); s.count("workspaces", pat) != 0; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("the account was never emptied")
				}
			}
			// Written late, and there still as the new one is made.
			s.AddWorkspace(802, pat, "late")
			s.want(fay, fay, http.MethodDelete, "/organization/members/"+b62(pat), "", http.StatusNoContent, "")

			// Signed in again, on their own account.
			s.want(pat, pat, http.MethodGet, "/auth/user", "", http.StatusOK, `"noAccount"`)
			s.want(pat, pat, http.MethodGet, "/workspaces", "", http.StatusForbidden, "no_account")
			s.want(pat, pat, http.MethodPost, organizationPath, "", http.StatusOK, `"Personal"`)

			if status, body := s.Call(pat, http.MethodGet, "/auth/user", ""); status != http.StatusOK || strings.Contains(body, `"noAccount"`) || strings.Contains(body, `"closed"`) {
				t.Errorf("Pat with a new organization: %d %s", status, body)
			}
			if status, body := s.Call(pat, http.MethodGet, "/workspaces", ""); status != http.StatusOK || strings.Contains(body, "w80") || strings.Contains(body, "late") {
				t.Errorf("Pat's new workspaces: %d %s", status, body)
			}
			wantFiles(t, st.dir(), stored)
			if now := s.ownOrganization(pat); now == old {
				t.Errorf("the organization is the deleted one, %s", now)
			}
			var left int64
			must(t, s.DB().Raw("SELECT COUNT(*) FROM addon_authn_organizations WHERE deleted_at IS NOT NULL").Scan(&left).Error)
			if left != 0 {
				t.Errorf("%d deleted organizations are left", left)
			}
			s.AddWorkspace(803, pat, "new")
			s.want(pat, pat, http.MethodGet, "/workspaces", "", http.StatusOK, "new")
			// And deleted again, as the first was, once they are in another.
			s.join(902, pat, fay, 2)
			s.want(pat, pat, http.MethodDelete, organizationPath, named("Personal"), http.StatusNoContent, "")
		})
	})
}

// Somebody with no organization of their own, while in another's, creates one
// there: many requests at once, as of two presses or two servers, make one.
func TestManyAtOnceMakeOneOrganization(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.withTeams("p", func(t *testing.T, s *site) {
			s.twoOrganizations(st.dir())
			s.want(pat, pat, http.MethodDelete, organizationPath, named("Personal"), http.StatusNoContent, "")
			var made atomic.Int32
			var all sync.WaitGroup
			for range 8 {
				all.Add(1)
				go func() {
					defer all.Done()
					if status, _ := s.callOn(pat, 900, http.MethodPost, organizationPath, ""); status == http.StatusOK {
						made.Add(1)
					}
				}()
			}
			all.Wait()
			if made.Load() == 0 {
				t.Fatal("none of them made it")
			}
			body := s.want(pat, 900, http.MethodGet, "/organizations", "", http.StatusOK, `"name":"Fay"`)
			if n := strings.Count(body, `"name":"Personal"`); n != 1 {
				t.Errorf("pat is in %d organizations of their own: %s", n, body)
			}
			var rows int64
			must(t, s.DB().Table("addon_authn_members").Where("id = ?", pat).Count(&rows).Error)
			if rows != 1 {
				t.Errorf("pat founded %d times", rows)
			}
		})
	})
}
