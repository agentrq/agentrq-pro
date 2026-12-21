// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package imports is the imports add-on: a person brings the file Export
// my data downloads into their account, checked at once and imported in
// the background. A server built with it imports it for its init.
package imports

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	importsctrl "github.com/agentrq/agentrq-pro/imports/internal/controller"
	"github.com/agentrq/agentrq-pro/imports/internal/handler"
	"github.com/agentrq/agentrq-pro/imports/internal/license"
	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/agentrq/agentrq-pro/imports/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
	zlog "github.com/rs/zerolog/log"
)

// block is the add-on's config block.
const block = "imports"

// defaults seed the add-on's block. maxImportsPerDay is how many imports
// one account may start in any 24 hours, 0 no cap. licenseKey is the
// commercial license's key, which an admin may also paste on the config
// page.
const defaults = `enabled: ${AGENTRQ_IMPORTS_ENABLED:false}
licenseKey: ${AGENTRQ_ADDONS_IMPORTS_LICENSE_KEY:}
maxImportsPerDay: ${AGENTRQ_IMPORTS_MAX_IMPORTS_PER_DAY:2}
`

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:       "imports",
	Block:      block,
	Defaults:   []byte(defaults),
	Models:     []any{&model.Job{}},
	Check:      check,
	Build:      build,
	Telemetry:  importsctrl.Telemetry,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "hi@agentrq.com",
	LicenseSubject: "Commercial License for Imports Add-on",
}

func init() { addon.Register(AddOn) }

// config is the add-on's block.
type config struct {
	LicenseKey       string `yaml:"licenseKey"`
	MaxImportsPerDay int    `yaml:"maxImportsPerDay"`
}

// now is the clock license keys are checked by, checkLicense the check a
// save makes, and cover the one the start makes; tests replace them.
var (
	now          = time.Now
	checkLicense = license.Check
	cover        = license.Cover
)

// load reads the block, refusing a negative cap.
func load(c addon.Config) (config, error) {
	var cfg config
	if err := c.Populate(block, &cfg); err != nil {
		return config{}, err
	}
	if cfg.MaxImportsPerDay < 0 {
		return config{}, fmt.Errorf("imports.maxImportsPerDay: %d is negative", cfg.MaxImportsPerDay)
	}
	return cfg, nil
}

// check refuses a block an admin may not save: a negative cap, or a
// license key that is set and is not genuine, or not for this add-on.
// AgentRQ runs it at every start too, so a key that has merely ended
// passes: it must not stop the server, and the start logs it. Which server
// the key is for is checked at the start, where the server's host is known.
func check(c addon.Config) error {
	cfg, err := load(c)
	if err != nil {
		return err
	}
	if strings.TrimSpace(cfg.LicenseKey) == "" {
		return nil
	}
	_, err = checkLicense(cfg.LicenseKey, now())
	if errors.Is(err, license.ErrNotCurrent) {
		return nil
	}
	return err
}

// licensed is nil when the server's license covers the add-on, and logs the
// license; otherwise it is addon.ErrNotLicensed, with the reason, and the
// server starts without the add-on. Its own key is tried first, then the
// server's.
func licensed(h addon.Host, own string) error {
	names := h.LicenseNames
	var errs []error
	for _, key := range keysFor(own, h.LicenseKey) {
		l, err := cover(h.LicenseEdition, key, names, now())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !l.ExpiresAt.IsZero() && l.ExpiresAt.Before(now()) {
			zlog.Warn().Str("server", l.ServerName).Time("ended", l.ExpiresAt).Time("off after", l.ExpiresAt.Add(license.Grace)).Str("public_key", license.PublicKey()).
				Msg("[imports] the license key has ended: renew it, or the add-on is off at the first start after its grace")
			return nil
		}
		ev := zlog.Info().Str("server", l.ServerName).Str("type", l.Type).Str("public_key", license.PublicKey())
		if !l.ExpiresAt.IsZero() {
			ev = ev.Time("until", l.ExpiresAt)
		}
		ev.Msg("[imports] licensed")
		return nil
	}
	if len(errs) == 0 {
		errs = append(errs, license.ErrNoKey)
	}
	err := errors.Join(errs...)
	if errors.Is(err, license.ErrNotThisServer) {
		zlog.Warn().Err(err).Strs("accepted", names).
			Msg("[imports] off: the license key names another server; a key must name one of the names this server's own license accepts")
	}
	return fmt.Errorf("imports: %w; for a license, email hi@agentrq.com: %w", err, addon.ErrNotLicensed)
}

// keysFor are the keys an add-on tries, its own and then the server's, each
// once: one key from Contextual, Inc. may license the server and its
// add-ons together.
func keysFor(own, server string) []string {
	var keys []string
	for _, k := range []string{strings.TrimSpace(own), strings.TrimSpace(server)} {
		if k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

func build(h addon.Host) (addon.Parts, error) {
	cfg, err := load(h.Config)
	if err != nil {
		return addon.Parts{}, err
	}
	if err := licensed(h, cfg.LicenseKey); err != nil {
		return addon.Parts{}, err
	}
	ctrl := importsctrl.New(importsctrl.Params{
		Repository: repository.New(h.DB),
		Host:       h,
		Settings:   importsctrl.Settings{MaxImportsPerDay: cfg.MaxImportsPerDay},
	})
	return addon.Parts{
		Routes: handler.Routes(ctrl, h.UserID),
		Start:  ctrl.Start,
		Stop:   ctrl.Stop,
	}, nil
}
