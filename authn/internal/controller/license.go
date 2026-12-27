// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"fmt"

	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq/backend/addon"
)

// Licensed is whether the add-on may run by c, and ended whether by a license
// that is in its days of grace; addon.ErrNotLicensed when it may not.
func Licensed(c license.Choice) (ended bool, err error) {
	ended, err = license.Choose(c)
	if err != nil {
		return false, fmt.Errorf("authn: %w; for a license, email license@agentrq.com: %w", err, addon.ErrNotLicensed)
	}
	return ended, nil
}
