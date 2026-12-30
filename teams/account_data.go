// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/teams/teamdata"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
)

// accountData is Teams' section of an account's data export, and its part in
// importing one: the names of the account's teams, each of which has a file of
// its own.
func accountData(store *teamrepo.Repo, data *teamdata.Controller) *addon.AccountData {
	return &addon.AccountData{
		Version: teammapper.AccountDataVersion,
		Export: func(ctx context.Context, accountID int64) (json.RawMessage, error) {
			d, err := data.ExportAccount(ctx, accountID)
			if err != nil {
				return nil, err
			}
			return teammapper.FromAccountDataEntityToSection(d), nil
		},
		Check: func(_ *gorm.DB, section addon.AccountDataImport) (addon.AccountDataResult, error) {
			rq, err := teammapper.FromSectionToAccountDataImportEntity(section)
			if err != nil {
				return addon.AccountDataResult{}, err
			}
			return data.CheckAccount(rq), nil
		},
		Write: func(tx *gorm.DB, section addon.AccountDataImport) (addon.AccountDataResult, error) {
			rq, err := teammapper.FromSectionToAccountDataImportEntity(section)
			if err != nil {
				return addon.AccountDataResult{}, err
			}
			ctx, r := store.In(tx)
			return data.ImportAccount(ctx, r, rq)
		},
	}
}
