// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq/backend/addon"
)

// hasUsers is whether the server's own accounts table is there.
func (s *site) hasUsers() bool { return s.DB().Migrator().HasTable(addon.AccountsTable) }

// makeUsers makes that table again, as an older release does at its start.
func (s *site) makeUsers() {
	s.t.Helper()
	must(s.t, MakeTables(s.DB(), &model.ServerAccount{}))
}

// MakeTables makes the tables of rows that were dropped, on one connection,
// which looks first: another may still know a dropped one, and SQLite then
// refuses the new one's indexes.
func MakeTables(db *gorm.DB, rows ...any) error {
	return db.Transaction(func(tx *gorm.DB) error { return tx.AutoMigrate(rows...) })
}

// Releases before v0.28.4 kept no deletions: their users table lacks the two
// columns of one, and a server that skips every release since still has it so.
func TestTheAccountsMoveFromBeforeDeletions(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("before", false, func(t *testing.T, s *site) {
			s.addRoot(1)
			accountidtest.AddUser(t, s.Server, 7, "Ada")
			for _, change := range []string{"DROP INDEX idx_users_deleted_at", "ALTER TABLE users DROP COLUMN deleted_at", "ALTER TABLE users DROP COLUMN cleared_at"} {
				must(t, s.DB().Exec(change).Error)
			}
		})
		st.start("on", true, func(t *testing.T, s *site) {
			if s.hasUsers() || !slices.Equal(s.accounts(), []string{ada.email}) {
				t.Fatalf("the accounts are %v, the users table there: %v", s.accounts(), s.hasUsers())
			}
			s.who = ada
			b := s.browser()
			b.signIn("google", "")
			if id := b.me().ID; id != b62(7) {
				t.Errorf("Ada is %s now", id)
			}
		})
	})
}

// The first start with the add-on on moves the accounts: a person signs in to
// the one they had, and a new one gets a new one. With it off again, nobody
// can but root, and nobody gets a second; on again, everyone is back.
func TestTheAccountsMove(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		signsInAs := func(t *testing.T, s *site, who person) string {
			t.Helper()
			s.who = who
			b := s.browser()
			b.signIn("google", "")
			return b.me().ID
		}
		bob := person{email: "bob@example.com", name: "Bob"}
		st.start("before", false, func(t *testing.T, s *site) {
			s.addRoot(1)
			accountidtest.AddUser(t, s.Server, 7, "Ada") // ada@example.com
		})
		var bobs string
		st.start("on", true, func(t *testing.T, s *site) {
			if s.hasUsers() || !slices.Equal(s.accounts(), []string{ada.email}) {
				t.Fatalf("the accounts are %v, the users table there: %v", s.accounts(), s.hasUsers())
			}
			if id := signsInAs(t, s, ada); id != b62(7) {
				t.Errorf("Ada is %s now", id)
			}
			if bobs = signsInAs(t, s, bob); bobs == "" || bobs == b62(7) {
				t.Errorf("Bob is %q", bobs)
			}
			if !slices.ContainsFunc(s.Log(), func(l map[string]any) bool {
				text, _ := l["message"].(string)
				return l["accounts"] == 1.0 && strings.Contains(text, "moved the accounts") && strings.Contains(text, restoreEnv)
			}) {
				t.Error("the log does not say the accounts were moved")
			}
		})
		off := func(when string, before func(s *site)) {
			// Its last start leaves the table for this one.
			st.start("off, "+when, false, func(t *testing.T, s *site) {
				for _, who := range []person{ada, bob, {email: "new@example.com"}} {
					if id := signsInAs(t, s, who); id != "" {
						t.Errorf("%s is signed in as %s", who.email, id)
					}
				}
				// Nor does a session from before hold: only root's does.
				if status, body := s.Call(7, http.MethodGet, "/auth/user", ""); status != http.StatusUnauthorized {
					t.Errorf("Ada's open session is answered %d %s", status, body)
				}
				if got := s.accounts(); !slices.Equal(got, []string{ada.email, bob.email}) {
					t.Errorf("the accounts are %v", got)
				}
				before(s)
			})
		}
		off("the table gone", func(s *site) {
			if s.hasUsers() {
				s.t.Error("the users table is there again")
			}
			s.makeUsers()
		})
		// An older release made it again: a sign-up there is refused too.
		off("the table made again", func(s *site) {
			var n int64
			if must(s.t, s.DB().Table("users").Where("id <> 1").Count(&n).Error); n != 0 {
				s.t.Errorf("%d people have a second account", n)
			}
		})
		st.start("on again", true, func(t *testing.T, s *site) {
			if signsInAs(t, s, ada) != b62(7) || signsInAs(t, s, bob) != bobs || s.hasUsers() {
				t.Error("someone is not who they were")
			}
			if !slices.ContainsFunc(s.Log(), func(l map[string]any) bool {
				text, _ := l["message"].(string)
				return l["level"] == "warn" && strings.Contains(text, "an older release ran")
			}) {
				t.Error("the log does not say an older release ran")
			}
		})
	})
}

// Without a license, or with one that has ended, though it runs a few days on,
// the accounts stay where they are, and the add-on does not run.
func TestTheAccountsMoveOnlyWithAValidLicense(t *testing.T) {
	s := serve(t, nil, nil)
	s.AddUser(7, "Ada")
	s.putBack()
	ended := map[string]license.License{"": {ExpiresAt: time.Now().Add(-time.Hour)}}
	key := func(h addon.Host) addon.Host { h.LicenseKey = "a-key"; return h }
	for want, good := range map[string]map[string]license.License{
		license.ErrNotThisServer.Error(): {}, controller.ErrEnded.Error(): {"a-key": ended[""]},
	} {
		fakeCover(t, good)
		_, err := AddOn.Build(key(s.Host("authn")))
		if !errors.Is(err, addon.ErrNotLicensed) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), restoreEnv) {
			t.Errorf("%v, want %s", err, want)
		}
		if !s.hasUsers() || len(s.accounts()) != 0 {
			t.Errorf("%s: the accounts are %v", want, s.accounts())
		}
	}
	// Once it is renewed they move; and then an ended one changes nothing,
	// also when an older release left its empty table.
	fakeCover(t, nil)
	if _, err := AddOn.Build(key(s.Host("authn"))); err != nil || s.hasUsers() || len(s.accounts()) != 1 {
		t.Fatalf("%v; the accounts are %v", err, s.accounts())
	}
	fakeCover(t, map[string]license.License{"a-key": ended[""]})
	for range 2 {
		if parts, err := AddOn.Build(key(s.Host("authn"))); err != nil || parts.Accounts == nil || s.hasUsers() || len(s.accounts()) != 1 {
			t.Errorf("%v; the accounts are %v", err, s.accounts())
		}
		s.makeUsers()
	}
	must(t, s.DB().Exec("DROP TABLE users").Error)
	// A database that does not answer is an error too.
	fakeCover(t, map[string]license.License{})
	h := s.Host("authn")
	h.DB = func(context.Context) *gorm.DB {
		db := s.DB().Session(&gorm.Session{})
		_ = db.AddError(gorm.ErrInvalidDB)
		return db
	}
	if _, err := AddOn.Build(h); !errors.Is(err, gorm.ErrInvalidDB) || !errors.Is(err, addon.ErrNotLicensed) {
		t.Errorf("with no database: %v", err)
	}
}

// adminPage is what the admin's config page is told.
func (s *site) adminPage() string {
	s.t.Helper()
	b := s.browser()
	res, err := b.Post(origin+"/auth/admin/login", "application/json", strings.NewReader(`{"rootToken":"root-token"}`))
	must(s.t, err)
	status, body, _ := b.open(origin + "/admin/v1/configurations")
	if res.StatusCode != http.StatusOK || status != http.StatusOK {
		s.t.Fatalf("the admin's sign-in is answered %d, and the page %d %s", res.StatusCode, status, body)
	}
	return body
}

// When its license has ended after the move, the log and the admin's page say
// how to go on without one, and those steps bring everyone back.
func TestTheWayBackWithoutALicense(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.config["auth"] = providersYAML + "rootAccessToken: root-token\n"
		st.start("licensed", true, func(t *testing.T, s *site) { s.AddUser(7, "Ada") })
		st.t.Run("ended", func(t *testing.T) {
			on := maps.Clone(st.config)
			on["authn"] = "enabled: true"
			s := serve(t, on, func(*addon.Host) { fakeCover(t, map[string]license.License{}) })
			inLog := slices.ContainsFunc(s.Log(), func(l map[string]any) bool {
				text, _ := l["error"].(string)
				return l["level"] == "warn" && strings.Contains(text, restoreEnv+"=true") && strings.Contains(text, "then start a release built on agentrq v0.30.0 or earlier with this add-on off ("+enabledEnv+" unset")
			})
			if page := s.adminPage(); !inLog || !strings.Contains(page, restoreEnv+"=true") {
				t.Errorf("in the log: %v; the admin's page says %s", inLog, page)
			}
			// Also where only root had an account, which is in no table.
			must(t, s.DB().Exec("CREATE TABLE kept AS SELECT * FROM addon_authn_users").Error, s.DB().Exec("DELETE FROM addon_authn_users").Error)
			if _, err := AddOn.Build(s.Host("authn")); err == nil || !strings.Contains(err.Error(), restoreEnv+"=true") {
				t.Errorf("with nobody but root: %v", err)
			}
			must(t, s.DB().Exec("INSERT INTO addon_authn_users SELECT * FROM kept").Error)
			s.putBack() // what the first of the steps does
			s.forgetBlock()
		})
		st.start("off", false, func(t *testing.T, s *site) {
			// Put back for an older release: this one, off, signs in only root.
			if status, body := s.Call(7, http.MethodGet, "/auth/user", ""); status != http.StatusUnauthorized || !s.hasUsers() {
				t.Errorf("Ada is answered %d %s", status, body)
			}
			if strings.Contains(s.adminPage(), restoreEnv) {
				t.Error("the admin's page still names the way back")
			}
		})
	})
}

// A table can be put back while the server's own work has the connection that
// dropped it, and the next one still knows the dropped one's index.
func TestATableIsPutBackOnAnyConnection(t *testing.T) {
	s := serve(t, nil, nil)
	s.AddUser(7, "Ada")
	pool, err := s.DB().DB()
	must(t, err)
	pool.SetMaxIdleConns(20)
	var mu sync.Mutex // the server's own work takes some too
	var held []*sql.Conn
	take := func() error {
		c, err := pool.Conn(context.Background())
		if err == nil {
			mu.Lock()
			defer mu.Unlock()
			held = append(held, c)
		}
		return err
	}
	free := func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			must(t, c.Close())
		}
		held = nil
	}
	defer func() { s.FailDB(nil); free() }()
	for range 20 {
		must(t, take())
	}
	for _, c := range held {
		var n int
		must(t, c.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM addon_authn_users").Scan(&n))
	}
	free()
	// Each statement outside a transaction comes on another connection than the
	// one before.
	s.FailDB(func(_ string, tx *gorm.DB) error {
		if _, in := tx.Statement.ConnPool.(gorm.TxCommitter); in {
			return nil
		}
		return take()
	})
	s.putBack()
	s.FailDB(nil)
	if n := len(s.accounts()); n != 0 || !s.hasUsers() {
		t.Errorf("%d accounts are in the add-on's table, the server's there: %v", n, s.hasUsers())
	}
}

// People an older release signed up after the move stop the start.
func TestAStartStopsOnPeopleInBothTables(t *testing.T) {
	s := serve(t, nil, nil)
	s.AddUser(7, "Ada")
	s.makeUsers()
	must(t, s.DB().Exec("INSERT INTO users (id, email) VALUES (8, 'ada@example.com')").Error)
	if _, err := AddOn.Build(s.Host("authn")); !errors.Is(err, controller.ErrBothTables) || !strings.HasSuffix(err.Error(), "[8]") {
		t.Errorf("%v", err)
	}
}

// again opens the server's database a second time.
func (st *starts) again(t *testing.T) *gorm.DB {
	t.Helper()
	var d gorm.Dialector
	if dsn, ok := st.config["sqlite"]; ok {
		var file string
		_, err := fmt.Sscanf(dsn, "dsn: %q", &file)
		must(t, err)
		d = sqlite.Open(file)
	} else {
		var dsn string
		_, err := fmt.Sscanf(st.config["postgres"], "enabled: true\ndsn: %q", &dsn)
		must(t, err)
		d = postgres.Open(dsn)
	}
	db, err := columnstest.Open(d, &gorm.Config{Logger: logger.Discard})
	must(t, err)
	return db
}

// The restore command puts the accounts back, root's as the server has it,
// ends the process, and needs no license; again, it changes nothing.
func TestTheRestoreCommand(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		st.start("on", true, func(t *testing.T, s *site) {
			s.AddUser(7, "Ada")
			must(t, s.DB().Exec("INSERT INTO root_accounts (id, created_at) VALUES (1, CURRENT_TIMESTAMP) ON CONFLICT DO NOTHING").Error)
			root, err := s.Host("authn").Users(context.Background(), []int64{1})
			must(t, err)
			fakeCover(t, map[string]license.License{})
			t.Setenv(restoreEnv, "true")
			ended := exit
			t.Cleanup(func() { exit = ended })
			for _, want := range []string{"put the accounts back", "nothing was changed"} {
				code, before := -1, len(s.Log())
				exit = func(c int) { code = c }
				h, db := s.Host("authn"), st.again(t)
				h.DB = func(context.Context) *gorm.DB { return db }
				_, err := AddOn.Build(h)
				if log := fmt.Sprint(s.Log()[before:]); !errors.Is(err, ErrRestored) || code != 0 || !strings.Contains(log, want) {
					t.Errorf("%v, ended with %d; logged %s", err, code, log)
				}
				if conns, err := db.DB(); err != nil || conns.Ping() == nil {
					t.Error("the database was left open")
				}
				must(t, MakeTables(s.DB(), AddOn.Models...))
			}
			var rows []string
			must(t, s.DB().Raw("SELECT CONCAT(id, ' ', email, ' ', name) FROM users ORDER BY id").Scan(&rows).Error)
			if want := []string{"1 " + root[1].Email + " " + root[1].Name, "7 ada@example.com Ada"}; !slices.Equal(rows, want) {
				t.Errorf("the accounts are %q, want %q", rows, want)
			}
			// And one that can't says why, and ends nothing.
			must(t, s.DB().Exec("INSERT INTO addon_authn_users (id, email) VALUES (9, 'x')").Error)
			exit = func(int) { t.Error("the process ended") }
			if _, err := AddOn.Build(s.Host("authn")); !errors.Is(err, controller.ErrBothTables) {
				t.Errorf("with people in both: %v", err)
			}
		})
	})
}

// The variable that restores turns the add-on on by itself, so that it never
// starts a server that serves.
func TestTheRestoreVariable(t *testing.T) {
	for value, want := range map[string]string{"": enabledEnv, "false": enabledEnv, "0": enabledEnv, "true": restoreEnv, "1": restoreEnv} {
		if got := turnedOnBy(value); got != want {
			t.Errorf("%q: the add-on is turned on by %s, want %s", value, got, want)
		}
		t.Setenv(restoreEnv, value)
		if err := AddOn.Check(yamlConfig{}); err != nil {
			t.Errorf("%q: %v", value, err)
		}
	}
	broken := yamlConfig{block: "google: ["}
	for value, stops := range map[string]bool{"false": true, "true": false} {
		t.Setenv(restoreEnv, value)
		if err := AddOn.Check(broken); (err != nil) != stops {
			t.Errorf("%s, with broken settings: %v", value, err)
		}
	}
	t.Setenv(restoreEnv, "yes")
	if err := AddOn.Check(yamlConfig{}); !errors.Is(err, ErrRestoreEnv) || err.Error() != restoreEnv+" is neither true nor false" {
		t.Errorf("a misspelled one: %v", err)
	}
}

// Every person's requests go on through the move and back, by the id they had.
func TestASessionOutlivesTheMove(t *testing.T) {
	onEachDatabase(t, func(st *starts) {
		answered := func(t *testing.T, s *site, want int) {
			t.Helper()
			if status, body := s.Call(7, http.MethodGet, "/auth/user", ""); status != want || (want == http.StatusOK && !strings.Contains(body, b62(7))) {
				t.Errorf("Ada is answered %d %s", status, body)
			}
		}
		st.start("before", false, func(t *testing.T, s *site) {
			accountidtest.AddUser(t, s.Server, 7, "Ada")
			answered(t, s, http.StatusUnauthorized)
		})
		st.start("moved", true, func(t *testing.T, s *site) { answered(t, s, http.StatusOK); s.putBack() })
		st.start("put back", false, func(t *testing.T, s *site) { answered(t, s, http.StatusUnauthorized) })
		st.start("moved again", true, func(t *testing.T, s *site) { answered(t, s, http.StatusOK) })
	})
}
