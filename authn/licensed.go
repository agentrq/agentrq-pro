// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"fmt"
	"time"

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

// licensed is license.Choose for the server's keys. When none covers the
// add-on it is addon.ErrNotLicensed, with the reason, and the server starts
// without the add-on, letting only root in.
func licensed(h addon.Host) (ended bool, err error) {
	ended, err = license.Choose(license.Choice{Edition: h.LicenseEdition, Keys: keys(h), Names: h.LicenseNames, Now: now(), Cover: cover})
	if err != nil {
		return false, fmt.Errorf("authn: %w; for a license, email license@agentrq.com: %w", err, addon.ErrNotLicensed)
	}
	return ended, nil
}

// keys are the license keys the server has: its own first, then the other
// add-ons'.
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
	return all
}
