// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// AccountDataVersion is the shape of the section below. Raise it when a field
// changes its meaning or goes, not when one is added.
const AccountDataVersion = 1

// maxAccountRecords is how many webhooks and events of theirs a section may
// hold.
const maxAccountRecords = 100_000

// The section as the file has it. Its fields only grow: a file of an older
// server has to be read too. It has no field for a secret, so none is written.
type (
	accountSection struct {
		Webhooks []accountWebhook `json:"webhooks"`
	}
	accountWebhook struct {
		WorkspaceID string    `json:"workspaceId"`
		URL         string    `json:"url"`
		Description string    `json:"description"`
		Events      []string  `json:"events"`
		CreatedAt   time.Time `json:"createdAt"`
	}
)

// FromWebhookModelToAccountEntity is a stored webhook as an export holds it.
func FromWebhookModelToAccountEntity(m model.Webhook) entity.AccountWebhook {
	w := FromWebhookModelToEntity(m)
	return entity.AccountWebhook{WorkspaceID: w.WorkspaceID, URL: w.URL, Description: w.Description, Events: w.Events, CreatedAt: w.CreatedAt}
}

// FromAccountWebhooksEntityToSection is the account's section, nil when it has
// no webhook.
func FromAccountWebhooksEntityToSection(ws []entity.AccountWebhook) json.RawMessage {
	if len(ws) == 0 {
		return nil
	}
	out := accountSection{Webhooks: make([]accountWebhook, len(ws))}
	for i, w := range ws {
		out.Webhooks[i] = accountWebhook{
			WorkspaceID: accountdata.FormatID(w.WorkspaceID), URL: w.URL, Description: w.Description, Events: w.Events, CreatedAt: w.CreatedAt.UTC(),
		}
	}
	b, _ := json.Marshal(out) // texts and times of rows: it cannot fail
	return b
}

// FromSectionToAccountDataImportEntity reads a section being imported, an
// *addon.Refusal when it is not one. An id that is none reads as -1.
func FromSectionToAccountDataImportEntity(in addon.AccountDataImport) (entity.AccountDataImport, error) {
	var s accountSection
	if err := accountdata.Read("webhook", in.Data, maxAccountRecords, &s); err != nil {
		return entity.AccountDataImport{}, err
	}
	out := entity.AccountDataImport{AccountID: in.AccountID, Cutoff: in.Cutoff, Workspaces: in.Workspaces, Webhooks: make([]entity.AccountWebhook, len(s.Webhooks))}
	for i, w := range s.Webhooks {
		out.Webhooks[i] = entity.AccountWebhook{
			WorkspaceID: accountdata.ParseID(w.WorkspaceID), URL: w.URL, Description: w.Description, Events: w.Events, CreatedAt: w.CreatedAt,
		}
	}
	return out, nil
}
