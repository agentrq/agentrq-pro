// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"fmt"

	"github.com/agentrq/agentrq-pro/projects/internal/license"
	"github.com/agentrq/agentrq/backend/addon"
)

// licensed is license.Choose for the add-on's own key, then the server's.
// When neither covers it, it is addon.ErrNotLicensed, with the reason, and
// the server starts without the add-on.
func licensed(h addon.Host, own string) error {
	err := license.Choose(license.Choice{Edition: h.LicenseEdition, Keys: []string{own, h.LicenseKey}, Names: h.LicenseNames, Now: now(), Cover: cover})
	if err != nil {
		return fmt.Errorf("projects: %w; for a license, email license@agentrq.com: %w", err, addon.ErrNotLicensed)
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
