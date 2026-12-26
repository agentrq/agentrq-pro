// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
	"gopkg.in/yaml.v3"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestItRegisters(t *testing.T) {
	i := slices.IndexFunc(addon.Registered(), func(a addon.AddOn) bool { return a.Name == "authn" })
	if i < 0 {
		t.Fatal("the authn add-on is not registered")
	}
	a := addon.Registered()[i]
	if a.Block != "authn" || !a.SignsIn || a.EnabledEnv != "AGENTRQ_AUTHN_ENABLED" || a.License != "PolyForm Noncommercial License 1.0.0" || a.LicenseURL == "" || a.LicenseEmail != "hi@agentrq.com" || a.LicenseSubject == "" {
		t.Errorf("registered as %+v", a)
	}
	var def map[string]any
	if err := yaml.Unmarshal(a.Defaults, &def); err != nil {
		t.Fatal(err)
	}
	// The names servers set their providers with today.
	client := func(name string) map[string]any {
		return map[string]any{"clientId": "${AGENTRQ_ACCOUNTS_OAUTH2_CLI_" + name + "_CLIENT_ID}", "clientSecret": "${AGENTRQ_ACCOUNTS_OAUTH2_CLI_" + name + "_CLIENT_SECRET}"}
	}
	want := map[string]any{"enabled": false, "google": client("GOOGLE"), "github": client("GITHUB"), "oauth2Providers": []any{}}
	if !reflect.DeepEqual(def, want) {
		t.Errorf("defaults = %v, want %v", def, want)
	}
	for _, d := range a.Adopts {
		if _, ok := def[d.To]; !ok || d.Block != "auth" || d.Path != d.To {
			t.Errorf("adopts %+v", d)
		}
	}
	if len(a.Adopts) != 3 {
		t.Errorf("adopts %+v, want each of the three settings", a.Adopts)
	}
}

func TestCheck(t *testing.T) {
	for block, want := range map[string]string{
		"": "", providersYAML: "",
		"google: {clientId: only-an-id}": "",
		"oauth2Providers: [{id: idp}]":   `authn.oauth2Providers[0].name: `,
		"google: [1]":                    "authn: yaml: ",
	} {
		err := AddOn.Check(yamlConfig{"authn": block})
		if (err == nil) != (want == "") || err != nil && !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", block, err, want)
		}
	}
}

func TestBuildRefusesABadBlock(t *testing.T) {
	if _, err := AddOn.Build(addon.Host{Config: yamlConfig{"authn": "google: [1]"}}); err == nil || errors.Is(err, addon.ErrNotLicensed) {
		t.Errorf("err = %v", err)
	}
}

// fakeCover has the keys of good cover a server, all of them for nil, and
// answers those tried.
func fakeCover(t *testing.T, good map[string]license.License) *[]string {
	t.Helper()
	real := cover
	t.Cleanup(func() { cover = real })
	var tried []string
	cover = func(edition, key string, names []string, _ time.Time) (license.License, error) {
		tried = append(tried, edition+" "+key+" "+strings.Join(names, ","))
		l, ok := good[key]
		if good != nil && !ok {
			return license.License{}, license.ErrNotThisServer
		}
		return l, nil
	}
	return &tried
}

func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	before := zlog.Logger
	zlog.Logger = zerolog.New(&b)
	t.Cleanup(func() { zlog.Logger = before })
	return &b
}

func licenseHost(serverKey string, blocks yamlConfig) addon.Host {
	return addon.Host{Config: blocks, LicenseEdition: "commercial", LicenseKey: serverKey, LicenseNames: []string{"agentrq.example"}}
}

// A server licensed through any one of the add-ons signs people in with the
// key it has.
func TestLicensedByAnyKeyTheServerHas(t *testing.T) {
	good := map[string]license.License{"good": {Type: "commercial", ServerName: "agentrq.example"}}
	for name, h := range map[string]addon.Host{
		"the server's": licenseHost(" good ", nil),
		"Teams'":       licenseHost("", yamlConfig{"teams": "licenseKey: good"}),
		"Projects'":    licenseHost("", yamlConfig{"projects": "licenseKey: good"}),
		"Webhooks'":    licenseHost("other", yamlConfig{"teams": "licenseKey: other", "webhooks": "licenseKey: good"}),
	} {
		log := logged(t)
		tried := fakeCover(t, good)
		if ended, err := licensed(h); err != nil || ended {
			t.Errorf("%s: ended %v, %v", name, ended, err)
		}
		if last := (*tried)[len(*tried)-1]; last != "commercial good agentrq.example" {
			t.Errorf("%s: tried %q", name, *tried)
		}
		if name == "Webhooks'" && len(*tried) != 2 {
			t.Errorf("%s: a key was tried twice: %q", name, *tried)
		}
		if !strings.Contains(log.String(), "[authn] licensed") {
			t.Errorf("%s: logged %s", name, log)
		}
	}
}

func TestLicensedSaysWhenTheKeyEnds(t *testing.T) {
	for want, ends := range map[string]time.Time{
		`"until":`: time.Now().Add(time.Hour), "only root can sign in from the first start after its grace": time.Now().Add(-time.Hour),
	} {
		log := logged(t)
		fakeCover(t, map[string]license.License{"good": {ExpiresAt: ends}})
		ended, err := licensed(licenseHost("good", nil))
		if err != nil || ended != ends.Before(time.Now()) || !strings.Contains(log.String(), want) {
			t.Errorf("ended %v, %v; logged %s, want %s", ended, err, log, want)
		}
	}
}

// A key that is valid today goes before one that has ended, whichever is the
// server's, and of two that have ended the last to end is named.
func TestLicensedPrefersAKeyThatIsValid(t *testing.T) {
	day := 24 * time.Hour
	fakeCover(t, map[string]license.License{
		"good": {ServerName: "good"}, "old": {ServerName: "old", ExpiresAt: time.Now().Add(-2 * day)}, "older": {ServerName: "older", ExpiresAt: time.Now().Add(-3 * day)},
	})
	for keys, want := range map[[2]string]string{{"old", "good"}: "good", {"older", "old"}: "old", {"old", "older"}: "old"} {
		log := logged(t)
		ended, err := licensed(licenseHost(keys[0], yamlConfig{"teams": "licenseKey: " + keys[1]}))
		if err != nil || ended != (want == "old") || strings.Count(log.String(), "\n") != 1 || !strings.Contains(log.String(), `"server":"`+want+`"`) {
			t.Errorf("%v: ended %v, %v; logged %s", keys, ended, err, log)
		}
	}
}

// Without a license Build answers why, and the server starts without the
// add-on.
func TestNotLicensed(t *testing.T) {
	log := logged(t)
	fakeCover(t, map[string]license.License{})
	_, err := licensed(licenseHost("another-servers-key", yamlConfig{"authn": providersYAML}))
	if !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrNotThisServer) || !strings.Contains(err.Error(), "email hi@agentrq.com") {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(log.String(), `"accepted":["agentrq.example"]`) || strings.Contains(log.String()+err.Error(), "another-servers-key") {
		t.Errorf("logged %s; err = %v", log, err)
	}
	if _, err := licensed(licenseHost(" ", nil)); !errors.Is(err, addon.ErrNotLicensed) || !errors.Is(err, license.ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
}

// fakeOrganizations answers id and err for everyone.
type fakeOrganizations struct {
	controller.Organizations
	id  int64
	err error
}

func (f fakeOrganizations) IDOf(context.Context, int64) (int64, error) { return f.id, f.err }

// A session the server refuses is refused as it does, and so is a person whose
// organization is not known: they are signed out only when their account is
// gone.
func TestAuthenticate(t *testing.T) {
	down := errors.New("down")
	for name, c := range map[string]struct {
		own  error
		orgs fakeOrganizations
		want error
	}{
		"in": {nil, fakeOrganizations{id: 70}, nil}, "refused by the server": {down, fakeOrganizations{id: 70}, down},
		"no account": {nil, fakeOrganizations{err: controller.ErrNoAccount}, addon.ErrNotSignedIn}, "not read": {nil, fakeOrganizations{err: down}, down},
	} {
		own := func(_ context.Context, token string) (addon.Identity, error) {
			return addon.Identity{UserID: 7, Email: token}, c.own
		}
		want := addon.Identity{UserID: 7, Email: "a-token", OrganizationID: 70}
		if c.want != nil {
			want = addon.Identity{}
		}
		if got, err := authenticate(own, c.orgs)(context.Background(), "a-token"); got != want || !errors.Is(err, c.want) || errors.Is(err, addon.ErrNotSignedIn) != (name == "no account") {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestPeople(t *testing.T) {
	down := errors.New("down")
	for _, err := range []error{nil, down} {
		a := accounts{users: func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
			return map[int64]addon.User{ids[0]: {ID: ids[0], Email: "ada@example.com", Name: "Ada", Picture: "/p"}}, err
		}}
		want := map[int64]entity.Account{7: {ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}}
		if err != nil {
			want = nil
		}
		if got, gotErr := a.People(context.Background(), []int64{7, 8}); gotErr != err || !reflect.DeepEqual(got, want) {
			t.Errorf("found %+v, %v", got, gotErr)
		}
	}
}

// yamlConfig is a config by block, in YAML.
type yamlConfig map[string]string

func (c yamlConfig) Populate(block string, v any) error { return yaml.Unmarshal([]byte(c[block]), v) }
