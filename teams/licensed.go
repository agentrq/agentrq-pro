// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"fmt"
	"time"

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
func checkOwnKey(key string) error { return license.CheckSaved(key, now(), checkLicense) }

// licensed is license.Choose for the add-on's own key, then the server's,
// then the one set for Projects alone, which covers Teams as Projects does
// not run without it. When none covers it, it is addon.ErrNotLicensed, with
// the reason, and the server starts without Teams, whose rows wait.
func licensed(h addon.Host, own string) error {
	var projects struct {
		LicenseKey string `yaml:"licenseKey"`
	}
	// A block that cannot be read is refused by the add-on it is of.
	_ = h.Config.Populate("projects", &projects)
	err := license.Choose(license.Choice{Edition: h.LicenseEdition, Keys: []string{own, h.LicenseKey, projects.LicenseKey}, Names: h.LicenseNames, Now: now(), Cover: cover})
	if err != nil {
		return fmt.Errorf("teams: %w; for a license, email license@agentrq.com: %w", err, addon.ErrNotLicensed)
	}
	return nil
}

// licensedBy is whether the server's own license covers the add-on, as
// licensed finds at the start, for the admin's config page: it asks often, so
// nothing is logged.
func licensedBy(edition, key string, names []string) bool {
	_, err := cover(edition, key, names, now())
	return err == nil
}
