// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/projects/internal/projectdata"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
)

// accountData is Projects' section of an account's data export, and its part
// in importing one.
func accountData(store *projectrepo.AccountStore, data *projectdata.Controller) *addon.AccountData {
	in := func(step func(context.Context, projectdata.Repository, projectentity.AccountDataImport) (addon.AccountDataResult, error)) func(*gorm.DB, addon.AccountDataImport) (addon.AccountDataResult, error) {
		return func(tx *gorm.DB, section addon.AccountDataImport) (addon.AccountDataResult, error) {
			rq, err := projectmapper.FromSectionToAccountDataImportEntity(section)
			if err != nil {
				return addon.AccountDataResult{}, err
			}
			ctx, r := store.In(tx)
			return step(ctx, r, rq)
		}
	}
	return &addon.AccountData{
		Version: projectmapper.AccountDataVersion,
		Export: func(ctx context.Context, accountID int64) (json.RawMessage, error) {
			d, err := data.Export(ctx, accountID)
			if err != nil {
				return nil, err
			}
			return projectmapper.FromAccountDataEntityToSection(d), nil
		},
		Check: in(data.Check),
		Write: in(data.Import),
	}
}
