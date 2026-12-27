// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/teams/internal/license"
	"github.com/agentrq/agentrq/backend/addon"
)

// now is the clock license keys are checked by, checkLicense the check a
// save makes, and cover the one the start makes; tests replace them.
var (
	now          = time.Now
	checkLicense = license.Check
	cover        = license.Cover
)

// checkOwnKey refuses a key of Teams' own that is set and is not genuine, or
// does not cover Teams. One that is only not current passes.
func checkOwnKey(key string) error {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	if _, err := checkLicense(key, now()); !errors.Is(err, license.ErrNotCurrent) {
		return err
	}
	return nil
}

// licensed is nil when a license covers Teams, and logs the license;
// otherwise it is addon.ErrNotLicensed, with the reason, and the server
// starts without Teams, whose rows wait. Its own key is tried first, then
// the server's, then the one set for Projects alone, which covers Teams as
// Projects does not run without it.
func licensed(h addon.Host, own string) error {
	var projects struct {
		LicenseKey string `yaml:"licenseKey"`
	}
	// A block that cannot be read is refused by the add-on it is of.
	_ = h.Config.Populate("projects", &projects)
	var errs []error
	for _, key := range keysFor(own, h.LicenseKey, projects.LicenseKey) {
		l, err := cover(h.LicenseEdition, key, h.LicenseNames, now())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !l.ExpiresAt.IsZero() && l.ExpiresAt.Before(now()) {
			zlog.Warn().Str("server", l.ServerName).Time("ended", l.ExpiresAt).Time("off after", l.ExpiresAt.Add(license.Grace)).Str("public_key", license.PublicKey()).
				Msg("[teams] the license key has ended: renew it, or the add-on is off at the first start after its grace")
			return nil
		}
		ev := zlog.Info().Str("server", l.ServerName).Str("type", l.Type).Str("public_key", license.PublicKey())
		if !l.ExpiresAt.IsZero() {
			ev = ev.Time("until", l.ExpiresAt)
		}
		ev.Msg("[teams] licensed")
		return nil
	}
	if len(errs) == 0 {
		errs = append(errs, license.ErrNoKey)
	}
	err := errors.Join(errs...)
	if errors.Is(err, license.ErrNotThisServer) {
		zlog.Warn().Err(err).Strs("accepted", h.LicenseNames).
			Msg("[teams] off: the license key names another server; a key must name one of the names this server's own license accepts")
	}
	return fmt.Errorf("teams: %w; for a license, email license@agentrq.com: %w", err, addon.ErrNotLicensed)
}

// keysFor are the keys to try, in order, each once: one key from Contextual,
// Inc. may license the server and its add-ons together.
func keysFor(all ...string) []string {
	var keys []string
	for _, k := range all {
		if k = strings.TrimSpace(k); k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}
