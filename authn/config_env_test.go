// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

const (
	newEnv = "AGENTRQ_AUTHN_OAUTH2_CLI_"
	oldEnv = "AGENTRQ_ACCOUNTS_OAUTH2_CLI_"
)

// clearClientEnv empties every variable a provider may be set with.
func clearClientEnv(t *testing.T) {
	t.Helper()
	for _, start := range []string{newEnv, oldEnv} {
		for _, name := range []string{"GOOGLE", "GITHUB"} {
			t.Setenv(start+name+"_CLIENT_ID", "")
			t.Setenv(start+name+"_CLIENT_SECRET", "")
		}
	}
}

// A provider's id and secret are always read under the same names, and the
// other provider's do not matter.
func TestTheNamesAProviderIsReadUnder(t *testing.T) {
	for name, tc := range map[string]struct {
		env            map[string]string
		google, github string
	}{
		"nothing set":              {nil, oldEnv, oldEnv},
		"the old names":            {map[string]string{oldEnv + "GOOGLE_CLIENT_ID": "a", oldEnv + "GOOGLE_CLIENT_SECRET": "b"}, oldEnv, oldEnv},
		"the new names":            {map[string]string{newEnv + "GOOGLE_CLIENT_ID": "a", newEnv + "GOOGLE_CLIENT_SECRET": "b"}, newEnv, oldEnv},
		"a new id, an old secret":  {map[string]string{newEnv + "GOOGLE_CLIENT_ID": "a", oldEnv + "GOOGLE_CLIENT_SECRET": "b"}, newEnv, oldEnv},
		"an old id, a new secret":  {map[string]string{oldEnv + "GITHUB_CLIENT_ID": "a", newEnv + "GITHUB_CLIENT_SECRET": "b"}, oldEnv, newEnv},
		"new, but empty in quotes": {map[string]string{newEnv + "GOOGLE_CLIENT_ID": `""`, newEnv + "GOOGLE_CLIENT_SECRET": "''", oldEnv + "GOOGLE_CLIENT_ID": "a"}, oldEnv, oldEnv},
		"new, in quotes":           {map[string]string{newEnv + "GITHUB_CLIENT_ID": `"a"`}, oldEnv, newEnv},
	} {
		t.Run(name, func(t *testing.T) {
			clearClientEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			var got config
			must(t, yaml.Unmarshal(defaults(), &got))
			for provider, want := range map[string]struct {
				start string
				got   clientConfig
			}{"GOOGLE": {tc.google, got.Google}, "GITHUB": {tc.github, got.GitHub}} {
				start := "${" + want.start + provider
				if want.got != (clientConfig{ClientID: start + "_CLIENT_ID}", ClientSecret: start + "_CLIENT_SECRET}"}) {
					t.Errorf("%s is read from %+v, want the names of %s", provider, want.got, want.start)
				}
			}
		})
	}
}

// envT sets variables between servertest's clearing of the environment and its
// reading of the config, where it asks for its folder.
type envT struct {
	*testing.T
	env map[string]string
}

func (t envT) TempDir() string {
	for k, v := range t.env {
		t.Setenv(k, v)
	}
	return t.T.TempDir()
}

// startWithEnv starts the server as a process with these variables does.
func (st *starts) startWithEnv(name string, env map[string]string, then func(t *testing.T, s *site)) {
	st.t.Run(name, func(t *testing.T) {
		clearClientEnv(t)
		fakeCover(t, nil)
		for k, v := range env {
			t.Setenv(k, v)
		}
		a := AddOn
		a.Defaults = defaults()
		blocks := maps.Clone(st.config)
		blocks["authn"], blocks["webhooks"] = "enabled: false", "{enabled: false, licenseKey: a-key}"
		blocks["network"] = "trustedProxies: 192.0.2.1"
		s := &site{t: t, world: newWorld(), at: origin}
		s.Server = servertest.Start(envT{t, env}, servertest.Options{AddOns: []addon.AddOn{a}, Config: blocks, Hosts: s.hosts()})
		then(t, s)
	})
}

// googleEnv sets Google up under the names that start with start.
func googleEnv(start, id, secret string, on bool) map[string]string {
	env := map[string]string{start + "GOOGLE_CLIENT_ID": id, start + "GOOGLE_CLIENT_SECRET": secret}
	if on {
		env[enabledEnv] = "true"
	}
	return env
}

// storedConfig is each row of the config as it is stored: a new nonce is a write.
func (s *site) storedConfig() map[string]string {
	s.t.Helper()
	var rows []struct{ ConfigKey, Nonce string }
	must(s.t, s.DB().Raw("SELECT config_key, nonce FROM _app_configurations").Scan(&rows).Error)
	out := map[string]string{}
	for _, r := range rows {
		out[r.ConfigKey] = r.Nonce
	}
	return out
}

// A server that changes the names between two starts writes nothing, shows the
// admin the same, and signs people in as before, off or on.
func TestChangingTheNamesBetweenStarts(t *testing.T) {
	for name, order := range map[string][2]string{"old to new": {oldEnv, newEnv}, "new to old": {newEnv, oldEnv}} {
		t.Run(name, func(t *testing.T) {
			onEachDatabase(t, func(st *starts) {
				var rows map[string]string
				var page string
				same := func(t *testing.T, s *site) {
					t.Helper()
					if got := s.storedConfig(); !maps.Equal(got, rows) {
						t.Errorf("the start wrote the config: %v, was %v", got, rows)
					}
					if _, got := s.CallAdmin(http.MethodGet, "/configurations", ""); got != page {
						t.Errorf("the admin's page has %s, had %s", got, page)
					}
				}
				keep := func(s *site) {
					rows = s.storedConfig()
					_, page = s.CallAdmin(http.MethodGet, "/configurations", "")
					if !strings.Contains(page, `"clientId":"google-id"`) || strings.Contains(page, "google-secret") {
						s.t.Errorf("the admin's page has %s", page)
					}
				}
				signsIn := func(t *testing.T, s *site) {
					t.Helper()
					b := s.browser()
					b.signIn("google", "")
					if b.me().Email != ada.email {
						t.Error("Google signs nobody in")
					}
					s.checkNoSecrets(b)
				}
				st.startWithEnv("off", googleEnv(order[0], "google-id", "google-secret", false), func(t *testing.T, s *site) { keep(s) })
				st.startWithEnv("off, the other names", googleEnv(order[1], "google-id", "google-secret", false), same)
				st.startWithEnv("on", googleEnv(order[0], "google-id", "google-secret", true), func(t *testing.T, s *site) {
					signsIn(t, s)
					keep(s)
				})
				st.startWithEnv("on, the other names", googleEnv(order[1], "google-id", "google-secret", true), func(t *testing.T, s *site) {
					same(t, s)
					signsIn(t, s)
				})
			})
		})
	}
}

// What an admin saved stays, and so does what the server's auth block had,
// whatever the new names are set to later.
func TestTheNewNamesReplaceNothingStored(t *testing.T) {
	other := googleEnv(newEnv, "another-id", "another-secret", true)
	id := func(t *testing.T, s *site, want string) {
		t.Helper()
		cfg, err := load(s.Host("authn").Config)
		must(t, err)
		if cfg.Google.ClientID != want+"-id" || cfg.Google.ClientSecret != want+"-secret" {
			t.Errorf("Google is not %s's app, but %s", want, cfg.Google.ClientID)
		}
	}
	onEachDatabase(t, func(st *starts) {
		st.startWithEnv("the first", googleEnv(oldEnv, "google-id", "google-secret", true), func(t *testing.T, s *site) {
			status, body := s.CallAdmin(http.MethodPut, "/configurations/authn",
				`{"value":{"enabled":false,"google":{"clientId":"admin-id","clientSecret":"admin-secret"},"github":{"clientId":"","clientSecret":""},"oauth2Providers":[]},"reason":"a test"}`)
			if status != http.StatusOK {
				t.Fatalf("the save is answered %d %s", status, body)
			}
		})
		st.startWithEnv("the new names", other, func(t *testing.T, s *site) { id(t, s, "admin") })
	})
	onEachDatabase(t, func(st *starts) {
		st.config["auth"] = providersYAML
		st.startWithEnv("with the auth block's", other, func(t *testing.T, s *site) { id(t, s, "google") })
	})
}
