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
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
)

// accountData is Teams' section of an account's data export, and its part in
// importing one.
func accountData(store *teamrepo.Repo, data *teamdata.Controller) *addon.AccountData {
	in := func(step func(context.Context, teamdata.Repository, teamentity.AccountDataImport) (addon.AccountDataResult, error)) func(*gorm.DB, addon.AccountDataImport) (addon.AccountDataResult, error) {
		return func(tx *gorm.DB, section addon.AccountDataImport) (addon.AccountDataResult, error) {
			rq, err := teammapper.FromSectionToAccountDataImportEntity(section)
			if err != nil {
				return addon.AccountDataResult{}, err
			}
			ctx, r := store.In(tx)
			return step(ctx, r, rq)
		}
	}
	return &addon.AccountData{
		Version: teammapper.AccountDataVersion,
		Export: func(ctx context.Context, accountID int64) (json.RawMessage, error) {
			d, err := data.Export(ctx, accountID)
			if err != nil {
				return nil, err
			}
			return teammapper.FromAccountDataEntityToSection(d), nil
		},
		Check: in(data.Check),
		Write: in(data.Import),
	}
}
