// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/authntest"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// These tests ask the released server (addon/servertest), with the sign-in
// add-on and this one on.

const ada, bob = int64(482467435371298817), int64(482467435371298818)

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// start starts the server on config, which stays the same database for the
// next, with the add-on on or not.
func start(t *testing.T, config map[string]string, on bool) *servertest.Server {
	t.Helper()
	limit.Keep(nil) // as a process that has just started
	config = maps.Clone(config)
	config["limits"] = fmt.Sprintf("enabled: %v", on)
	s := servertest.Start(t, servertest.Options{AddOns: accountidtest.SigningIn(authntest.AddOn(t, time.Time{}), AddOn), Config: config})
	// The server keeps the first config it is given; the next start has its own.
	must(t, s.DB().Exec("DELETE FROM _app_configurations WHERE config_key = 'limits'").Error)
	return s
}

// enrol connects a machine as agentrqd does, with a code of the person's.
func enrol(t *testing.T, s *servertest.Server, user int64, name string) (int, string) {
	t.Helper()
	var made struct{ Code string }
	if _, body := s.Call(user, "POST", "/machines/codes", ""); json.Unmarshal([]byte(body), &made) != nil || made.Code == "" {
		t.Fatalf("no code: %s", body)
	}
	return s.Call(0, "POST", "/machines/enroll", `{"code":"`+made.Code+`","name":"`+name+`"}`)
}

// An admin's limit counts from the next machine on, for each organization by
// itself, until it is removed or the add-on is off, which keeps it.
func TestALimitOnTheServer(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		admin := func(s *servertest.Server, method, path, body, want string) {
			t.Helper()
			if status, got := s.CallAdmin(method, "/addons/limits"+path, body); status != http.StatusOK || !strings.Contains(got, want) {
				t.Errorf("%s %s: %d %s, want %s", method, path, status, got, want)
			}
		}
		wantStatus := func(s *servertest.Server, user int64, name string, want int) {
			t.Helper()
			status, body := enrol(t, s, user, name)
			if status != want || want == http.StatusForbidden && !strings.Contains(body, "You have reached your limit of machines (1).") {
				t.Errorf("%s: %d %s, want %d", name, status, body, want)
			}
		}
		t.Run("on", func(t *testing.T) {
			s := start(t, config, true)
			s.AddUser(ada, "Ada")
			s.AddUser(bob, "Bob")
			admin(s, "GET", "/defaults", "", `{"defaults":[],"kinds":[{"key":"agents","label":"Active agent connections","help":"`)
			wantStatus(s, ada, "first", http.StatusCreated)
			admin(s, "PUT", "/defaults/machines", `{"value":"1"}`, `"defaults":[{"kind":"machines","value":"1"}]`)
			wantStatus(s, ada, "second", http.StatusForbidden)
			wantStatus(s, bob, "Bob's first", http.StatusCreated)
			admin(s, "DELETE", "/defaults/machines", "", `"defaults":[]`)
			wantStatus(s, ada, "second, with no limit", http.StatusCreated)
			admin(s, "PUT", "/defaults/machines", `{"value":"1"}`, `"value":"1"`)
			// Ada's two would be there beside Bob's own.
			if why, err := accountmove.Refuses(context.Background(), ada, bob); err != nil || !slices.Equal(why, []string{"You would have 2 machines too many there. Remove 2 machines first."}) {
				t.Errorf("everything of Ada's to Bob's organization: %q, %v", why, err)
			}
			saved := 0
			for _, line := range s.Log() {
				if line["action"] == "admin.limit.save" && line["actor"] == "sys_superadmin" && line["limit"] == "machines" {
					saved++
				}
			}
			if saved != 2 {
				t.Errorf("%d audit lines name the admin and the limit, want 2", saved)
			}
			if status, _ := s.Call(ada, "GET", "/addons/limits/defaults", ""); status != http.StatusNotFound {
				t.Errorf("a person asks for the limits: %d", status)
			}
		})
		t.Run("off", func(t *testing.T) {
			s := start(t, config, false)
			wantStatus(s, bob, "Bob's second, off", http.StatusCreated)
			if status, _ := s.CallAdmin("GET", "/addons/limits/defaults", ""); status != http.StatusNotFound {
				t.Errorf("off, the admins' list answers %d", status)
			}
		})
		t.Run("on again", func(t *testing.T) {
			s := start(t, config, true)
			admin(s, "GET", "/defaults", "", `"value":"1"`)
			wantStatus(s, bob, "Bob's third, on again", http.StatusForbidden)
		})
	})
}

// Who has a plan has its limits, set by an admin, and everybody else the
// system's.
func TestPlansOnTheServer(t *testing.T) {
	t.Cleanup(func() { limit.HavePlans(nil) })
	limit.HavePlans(&limit.Plans{
		Of: func(_ *gorm.DB, account int64) (limit.Plan, error) {
			if account == ada {
				return limit.Plan{ID: 2, Agents: 10}, nil
			}
			return limit.Plan{}, nil
		},
		All: func(context.Context) ([]limit.NamedPlan, error) {
			return []limit.NamedPlan{{ID: 2, Name: "Pro", Agents: 10}}, nil
		},
	})
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s := start(t, config, true)
		s.AddUser(ada, "Ada")
		s.AddUser(bob, "Bob")
		admin := func(method, path, body, want string) {
			t.Helper()
			if status, got := s.CallAdmin(method, "/addons/limits"+path, body); status != http.StatusOK || !strings.Contains(got, want) {
				t.Errorf("%s %s: %d %s, want %s", method, path, status, got, want)
			}
		}
		admin("PUT", "/defaults/machines", `{"value":"1"}`, `"plans":[{"id":2,"name":"Pro","agentsIncluded":10,"limits":[]}]`)
		admin("PUT", "/plans/2", `{"changes":[{"kind":"machines","value":"2","was":"__DEFAULT__"},{"kind":"data","value":"90","was":"__DEFAULT__"}]}`, `{"limits":[{"kind":"machines","value":"2"},{"deletesFrom":`)
		for _, c := range []struct {
			user   int64
			name   string
			status int
			says   string
		}{{ada, "first", http.StatusCreated, ""}, {ada, "second", http.StatusCreated, ""}, {ada, "third", http.StatusForbidden, "limit of machines (2). Remove one first, or get more under Settings, Billing."},
			{bob, "Bob's first", http.StatusCreated, ""}, {bob, "Bob's second", http.StatusForbidden, "limit of machines (1). Remove one first, or ask the admin of this server for more."}} {
			if status, body := enrol(t, s, c.user, c.name); status != c.status || !strings.Contains(body, c.says) {
				t.Errorf("%s: %d %s", c.name, status, body)
			}
		}
		admin("GET", "/plans/2/impact?machines=1&agents=3", "", `{"organizations":1,"over":{"machines":1},"all":true}`)
		admin("GET", "/plans/2/data/preview?value=30", "", `{"shorter":true,"days":30,"tasks":0,"all":true}`)
		if got, err := limit.ValuesOf(t.Context(), 2); err != nil || got["machines"] != 2 || got["data"] != 90 || got["agents"] != -1 {
			t.Errorf("it allows %v, %v", got, err)
		}
		if status, _ := s.CallAdmin("GET", "/addons/limits/plans/9", ""); status != http.StatusNotFound {
			t.Errorf("no such plan answers %d", status)
		}
	})
}

// Without the sign-in add-on there are no organizations: the server starts
// without limits, and says why.
func TestWithoutTheSignInAddOn(t *testing.T) {
	built := authnBuilt
	t.Cleanup(func() { authnBuilt = built })
	authnBuilt = func() bool { return false }
	if _, err := AddOn.Build(addon.Host{}); !errors.Is(err, addon.ErrDependencyOff) || !strings.Contains(err.Error(), "AGENTRQ_AUTHN_ENABLED") {
		t.Errorf("built: %v", err)
	}
}

func TestALicenseIsAskedForAtItsOwnAddress(t *testing.T) {
	if AddOn.LicenseEmail != "license@agentrq.com" {
		t.Errorf("LicenseEmail = %q", AddOn.LicenseEmail)
	}
}
