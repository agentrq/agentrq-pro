// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// What the account's file says of its projects is what the importing server
// reads.
func TestAccountProjectsSurviveTheFile(t *testing.T) {
	const launch = int64(482467435371298805)
	d := FromProjectModelsToAccountData([]projectmodel.Project{{ID: launch, Name: "Launch", Description: "not in it"}})
	section := FromAccountDataEntityToSection(d)
	if want := `{"projects":[{"id":"` + accountdata.FormatID(launch) + `","name":"Launch"}]}`; string(section) != want {
		t.Errorf("the section is %s, want %s", section, want)
	}
	got, err := FromSectionToAccountDataImportEntity(addon.AccountDataImport{AccountID: 5, PersonID: 6, Data: section, Triggers: []addon.AccountDataTrigger{{ID: 7, EventID: 8, TargetID: launch, Title: "Check it", Body: "b"}}})
	want := projectentity.AccountDataImport{AccountID: 5, Data: d, Triggers: []projectentity.AccountTrigger{{ID: 7, Title: "Check it", ProjectID: launch}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("read back %+v, %v", got, err)
	}
	if FromAccountDataEntityToSection(FromProjectModelsToAccountData(nil)) != nil {
		t.Error("an account whose teams have no project has a section")
	}
	var refused *addon.Refusal
	if _, err := FromSectionToAccountDataImportEntity(addon.AccountDataImport{Data: json.RawMessage(`[]`)}); !errors.As(err, &refused) {
		t.Errorf("no section: %v", err)
	}
}
