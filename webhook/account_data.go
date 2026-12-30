// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package webhook

import (
	"context"
	"encoding/json"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"

	webhookctrl "github.com/agentrq/agentrq-pro/webhook/internal/controller"
	"github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/mapper"
	"github.com/agentrq/agentrq-pro/webhook/internal/repository"
)

// accountData is Webhooks' section of an account's data export, and its part
// in importing one.
func accountData(ctrl webhookctrl.Controller) *addon.AccountData {
	in := func(step func(context.Context, webhookctrl.Repository, entity.AccountDataImport) (addon.AccountDataResult, error)) func(*gorm.DB, addon.AccountDataImport) (addon.AccountDataResult, error) {
		return func(tx *gorm.DB, section addon.AccountDataImport) (addon.AccountDataResult, error) {
			rq, err := mapper.FromSectionToAccountDataImportEntity(section)
			if err != nil {
				return addon.AccountDataResult{}, err
			}
			ctx, r := repository.In(tx)
			return step(ctx, r, rq)
		}
	}
	return &addon.AccountData{
		Version: mapper.AccountDataVersion,
		Export: func(ctx context.Context, accountID int64) (json.RawMessage, error) {
			ws, err := ctrl.ExportAccountData(ctx, accountID)
			if err != nil {
				return nil, err
			}
			return mapper.FromAccountWebhooksEntityToSection(ws), nil
		},
		Check: in(ctrl.CheckAccountData),
		Write: in(ctrl.ImportAccountData),
	}
}
