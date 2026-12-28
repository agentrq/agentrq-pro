// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"fmt"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/license"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq/backend/addon"
)

// Licensed is the type of the license the add-on may run on by c, and ended
// whether that one is in its days of grace; addon.ErrNotLicensed when it may
// not run.
func Licensed(c license.Choice) (of entity.LicenseType, ended bool, err error) {
	l, ended, err := license.Choose(c)
	if err != nil {
		return entity.LicenseUnknown, false, fmt.Errorf("authn: %w; for a license, email license@agentrq.com: %w", err, addon.ErrNotLicensed)
	}
	return mapper.LicenseTypeToEntity(l.Type), ended, nil
}
