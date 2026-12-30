// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectdata

import (
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/projects/internal/projectconfig"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// An account's file has the names of its projects, for its triggers.
func TestExportAccount(t *testing.T) {
	s := &store{out: projectmodel.TeamRows{Projects: []projectmodel.Project{{ID: 2, Name: "Launch"}}}}
	c := controller(s, projectconfig.ProjectCapSettings{})
	if d, err := c.ExportAccount(t.Context(), me); err != nil || !reflect.DeepEqual(d, projectentity.AccountData{Projects: []projectentity.AccountProject{{ID: 2, Name: "Launch"}}}) {
		t.Errorf("exported %+v, %v", d, err)
	}
	// While the admin lets no team into a file, nor what its projects are called.
	if d, err := c.ExportAccount(addon.WithExportWithout(t.Context(), []string{"teams"}), me); err != nil || !reflect.DeepEqual(d, projectentity.AccountData{Projects: []projectentity.AccountProject{{ID: 2}}}) {
		t.Errorf("without teams: exported %+v, %v", d, err)
	}
	s.fails = "read"
	if _, err := c.ExportAccount(t.Context(), me); !errors.Is(err, errDown) {
		t.Errorf("with no database: %v", err)
	}
}

// A trigger goes to what its project became here, by the name it has here. One
// whose project is not here stays out, and is named.
func TestImportAccount(t *testing.T) {
	s := &store{here: map[int64]projectmodel.Project{2: {ID: 60, Name: "Launch, renamed"}}}
	c := controller(s, projectconfig.ProjectCapSettings{})
	in := projectentity.AccountDataImport{AccountID: me, Data: projectentity.AccountData{Projects: []projectentity.AccountProject{{ID: 2, Name: "Launch"}, {ID: 3, Name: "Later"}}}}
	if got, err := c.ImportAccount(t.Context(), s, in); err != nil || !reflect.DeepEqual(got, addon.AccountDataResult{}) || s.asked != nil {
		t.Errorf("without a trigger: %+v, %v, asked for %v", got, err, s.asked)
	}
	in.Triggers = []projectentity.AccountTrigger{{ID: 5, Title: "Check it", ProjectID: 2}, {ID: 6, Title: "Plan it", ProjectID: 3}}
	got, err := c.ImportAccount(t.Context(), s, in)
	if err != nil || !maps.Equal(got.Triggers, map[int64]addon.AccountDataTarget{5: {ID: 60, Name: "Launch, renamed"}}) || !slices.Equal(s.asked, []int64{2, 3}) ||
		!slices.Equal(got.Skipped, []string{`the project "Later" of trigger "Plan it" is not here: import its team's file first, or make the trigger again once it is`}) {
		t.Errorf("imported %+v, %v", got, err)
	}
	in.Data.Projects[1].Name = ""
	if got, err := c.ImportAccount(t.Context(), s, in); err != nil || !slices.Equal(got.Skipped, []string{`the project of trigger "Plan it" is not here: import its team's file first, or make the trigger again once it is`}) {
		t.Errorf("of a file without the project's name: %+v, %v", got, err)
	}
	s.fails = "here"
	if _, err := c.ImportAccount(t.Context(), s, in); !errors.Is(err, errDown) {
		t.Errorf("with no database: %v", err)
	}
}
