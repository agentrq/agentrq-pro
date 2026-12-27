// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limits

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/authntest"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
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
			if status != want || want == http.StatusForbidden && !strings.Contains(body, "Your organization has reached its limit of machines (1).") {
				t.Errorf("%s: %d %s, want %d", name, status, body, want)
			}
		}
		t.Run("on", func(t *testing.T) {
			s := start(t, config, true)
			s.AddUser(ada, "Ada")
			s.AddUser(bob, "Bob")
			admin(s, "GET", "/defaults", "", `{"defaults":[],"kinds":[{"key":"agents","label":"Active agents","help":"`)
			wantStatus(s, ada, "first", http.StatusCreated)
			admin(s, "PUT", "/defaults/machines", `{"value":"1"}`, `"defaults":[{"kind":"machines","value":"1"}]`)
			wantStatus(s, ada, "second", http.StatusForbidden)
			wantStatus(s, bob, "Bob's first", http.StatusCreated)
			admin(s, "DELETE", "/defaults/machines", "", `"defaults":[]`)
			wantStatus(s, ada, "second, with no limit", http.StatusCreated)
			admin(s, "PUT", "/defaults/machines", `{"value":"1"}`, `"value":"1"`)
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
