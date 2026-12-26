// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq/backend/addon"
)

// now is the clock license keys are checked by, and cover the check the start
// makes; tests replace them.
var (
	now   = time.Now
	cover = license.Cover
)

// keyBlocks are the add-ons whose own license key covers signing in too: any
// genuine key does, so a server licensed through one of them needs no other.
var keyBlocks = []string{"teams", "projects", "webhooks"}

// licensed has no error when a license covers the add-on, and logs it; ended
// is then whether that license is in its days of grace, as no other covers it.
// Otherwise it is addon.ErrNotLicensed, with the reason, and the server starts
// without the add-on, letting only root in. The server's key is tried first,
// then the other add-ons' own.
func licensed(h addon.Host) (ended bool, err error) {
	var errs []error
	var last license.License
	for _, key := range keys(h) {
		l, err := cover(h.LicenseEdition, key, h.LicenseNames, now())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !l.ExpiresAt.IsZero() && l.ExpiresAt.Before(now()) {
			if last.ExpiresAt.Before(l.ExpiresAt) {
				last = l
			}
			continue
		}
		ev := zlog.Info().Str("server", l.ServerName).Str("type", l.Type).Str("public_key", license.PublicKey())
		if !l.ExpiresAt.IsZero() {
			ev = ev.Time("until", l.ExpiresAt)
		}
		ev.Msg("[authn] licensed")
		return false, nil
	}
	if !last.ExpiresAt.IsZero() {
		zlog.Warn().Str("server", last.ServerName).Time("ended", last.ExpiresAt).Time("off after", last.ExpiresAt.Add(license.Grace)).Str("public_key", license.PublicKey()).
			Msg("[authn] the license key has ended: renew it, or only root can sign in from the first start after its grace")
		return true, nil
	}
	if len(errs) == 0 {
		errs = append(errs, license.ErrNoKey)
	}
	err = errors.Join(errs...)
	if errors.Is(err, license.ErrNotThisServer) {
		zlog.Warn().Err(err).Strs("accepted", h.LicenseNames).
			Msg("[authn] off: the license key names another server; a key must name one of the names this server's own license accepts")
	}
	return false, fmt.Errorf("authn: %w; for a license, email hi@agentrq.com: %w", err, addon.ErrNotLicensed)
}

// keys are the license keys the server has, in the order they are tried, each
// once.
func keys(h addon.Host) []string {
	all := []string{h.LicenseKey}
	for _, block := range keyBlocks {
		var b struct {
			LicenseKey string `yaml:"licenseKey"`
		}
		// A block that cannot be read is refused by the add-on it is of.
		_ = h.Config.Populate(block, &b)
		all = append(all, b.LicenseKey)
	}
	var out []string
	for _, k := range all {
		if k = strings.TrimSpace(k); k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}
