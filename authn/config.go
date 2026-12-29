// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"fmt"
	"os"
	"strconv"

	"github.com/agentrq/agentrq-pro/authn/internal/provider"
	"github.com/agentrq/agentrq/backend/addon"
)

// block is the config block the add-on reads.
const block = "authn"

// enabledEnv turns the add-on on at each start it is true at, whatever the
// block says.
const enabledEnv = "AGENTRQ_AUTHN_ENABLED"

// restoreEnv makes a start put the accounts back where a release without the
// add-on reads them, and end there, serving nothing.
const restoreEnv = "AGENTRQ_AUTHN_RESTORE_ACCOUNTS"

func restoring(value string) bool {
	on, _ := strconv.ParseBool(value)
	return on
}

// turnedOnBy is the variable that turns the add-on on, given restoreEnv's
// value: that one itself when it is true, so that it never starts a server
// that serves instead of putting the accounts back.
func turnedOnBy(restore string) string {
	if restoring(restore) {
		return restoreEnv
	}
	return enabledEnv
}

// defaults seed the block, its settings those the server's auth block had for
// signing in. Only the values they expand to are stored and compared, so a
// server may change the variables' names between two starts.
func defaults() []byte {
	client := func(provider string) string {
		names := clientEnv(provider)
		return "  clientId: ${" + names + "_CLIENT_ID}\n  clientSecret: ${" + names + "_CLIENT_SECRET}\n"
	}
	return []byte("enabled: false\ngoogle:\n" + client("GOOGLE") + "github:\n" + client("GITHUB") + "oauth2Providers: []\ninvitePeople: false\n")
}

// clientEnv is how the names of both variables of a provider's client start.
// Where neither of these is set, the older names are read, which a server set up
// before them still has: always both of one kind, as an id needs its own secret.
func clientEnv(provider string) string {
	names := "AGENTRQ_AUTHN_OAUTH2_CLI_" + provider
	for _, name := range []string{names + "_CLIENT_ID", names + "_CLIENT_SECRET"} {
		switch os.Getenv(name) {
		case "", `""`, "''": // docker's --env-file keeps the quotes, and the server drops them
		default:
			return names
		}
	}
	return "AGENTRQ_ACCOUNTS_OAUTH2_CLI_" + provider
}

// adopts takes the sign-in settings over from the server's auth block, as an
// admin saved them or the environment set them.
var adopts = []addon.Adoption{
	{Block: "auth", Path: "google", To: "google"},
	{Block: "auth", Path: "github", To: "github"},
	{Block: "auth", Path: "oauth2Providers", To: "oauth2Providers"},
}

type (
	// config is the add-on's block.
	config struct {
		Google          clientConfig   `yaml:"google"`
		GitHub          clientConfig   `yaml:"github"`
		OAuth2Providers []oauth2Config `yaml:"oauth2Providers"`
		// InvitePeople lets the admins of an organization invite others to it.
		InvitePeople bool `yaml:"invitePeople"`
	}

	// clientConfig is an OAuth app at Google or GitHub; with no client id, its
	// button is not shown.
	clientConfig struct {
		ClientID     string `yaml:"clientId"`
		ClientSecret string `yaml:"clientSecret"`
	}

	// oauth2Config is a provider an admin adds.
	oauth2Config struct {
		ID           string   `yaml:"id"`
		Name         string   `yaml:"name"`
		ClientID     string   `yaml:"clientId"`
		ClientSecret string   `yaml:"clientSecret"`
		AuthURL      string   `yaml:"authUrl"`
		TokenURL     string   `yaml:"tokenUrl"`
		UserInfoURL  string   `yaml:"userInfoUrl"`
		Scopes       []string `yaml:"scopes"`
		IconURL      string   `yaml:"iconUrl"`
	}
)

func (c clientConfig) client() provider.Client {
	return provider.Client{ID: c.ClientID, Secret: c.ClientSecret}
}

// oauth2 are the providers an admin added, as the provider service takes them.
func (c config) oauth2() []provider.OAuth2 {
	out := make([]provider.OAuth2, len(c.OAuth2Providers))
	for i, p := range c.OAuth2Providers {
		out[i] = provider.OAuth2{
			ID: p.ID, Name: p.Name, Client: provider.Client{ID: p.ClientID, Secret: p.ClientSecret},
			AuthURL: p.AuthURL, TokenURL: p.TokenURL, UserInfoURL: p.UserInfoURL, Scopes: p.Scopes, IconURL: p.IconURL,
		}
	}
	return out
}

// load reads the block, refusing a provider nobody could sign in with.
func load(c addon.Config) (config, error) {
	var cfg config
	if err := c.Populate(block, &cfg); err != nil {
		return config{}, fmt.Errorf("%s: %w", block, err)
	}
	if err := provider.CheckOAuth2(cfg.oauth2()); err != nil {
		return config{}, fmt.Errorf("%s.oauth2Providers%w", block, err)
	}
	return cfg, nil
}

// check refuses a block an admin may not save. The server runs it at every
// start too, on or off, on settings its own auth block was checked with: it
// must refuse nothing that block accepts, or an upgrade could not start.
func check(c addon.Config) error {
	// Misspelled, it would start the server instead.
	if v := os.Getenv(restoreEnv); v != "" {
		if _, err := strconv.ParseBool(v); err != nil {
			return ErrRestoreEnv
		}
	}
	// The way back needs no settings, so broken ones don't stop it.
	if restoring(os.Getenv(restoreEnv)) {
		return nil
	}
	_, err := load(c)
	return err
}
