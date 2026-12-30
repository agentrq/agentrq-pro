// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	entity "github.com/agentrq/agentrq-pro/webhook/internal/entity"
	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

func TestTheAccountsSection(t *testing.T) {
	if FromAccountWebhooksEntityToSection(nil) != nil {
		t.Error("no webhook is a section")
	}
	const workspace = int64(482467435371298817)
	at := time.Date(2026, 12, 1, 9, 0, 0, 5000, time.UTC)
	until := at.Add(time.Hour)
	w := FromWebhookModelToAccountEntity(model.Webhook{
		ID: 7, WorkspaceID: workspace, UserID: 3, URL: "https://example.com/hook?token=x", Description: "d", Events: `["task.*"]`,
		Secret: "the-secret", PrevSecret: "the-old-one", PrevSecretUntil: &until, Enabled: true, CreatedAt: at.In(time.FixedZone("x", 3600)),
	})
	data := FromAccountWebhooksEntityToSection([]entity.AccountWebhook{w})
	if want := `{"webhooks":[{"workspaceId":"` + accountdata.FormatID(workspace) + `","url":"https://example.com/hook?token=x","description":"d","events":["task.*"],"createdAt":"2026-12-01T09:00:00.000005Z"}]}`; string(data) != want {
		t.Errorf("section = %s, want %s", data, want)
	}
	cutoff := at.Add(-time.Hour)
	got, err := FromSectionToAccountDataImportEntity(addon.AccountDataImport{AccountID: 9, Cutoff: cutoff, Workspaces: map[int64]int64{workspace: 5}, Data: data})
	w.CreatedAt = at
	if want := (entity.AccountDataImport{AccountID: 9, Cutoff: cutoff, Workspaces: map[int64]int64{workspace: 5}, Webhooks: []entity.AccountWebhook{w}}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("read back as %+v, %v, want %+v", got, err, want)
	}
	got, err = FromSectionToAccountDataImportEntity(addon.AccountDataImport{Data: json.RawMessage(`{"webhooks":[{"workspaceId":"../x"}]}`)})
	if err != nil || got.Webhooks[0].WorkspaceID != -1 {
		t.Errorf("no id: %+v, %v", got, err)
	}
	var refusal *addon.Refusal
	for _, bad := range []string{`{"webhooks":7}`, `{"webhooks":[` + strings.Repeat("0,", maxAccountRecords) + `0]}`} {
		if _, err := FromSectionToAccountDataImportEntity(addon.AccountDataImport{Data: json.RawMessage(bad)}); !errors.As(err, &refusal) {
			t.Errorf("%.40s: %v", bad, err)
		}
	}
}
