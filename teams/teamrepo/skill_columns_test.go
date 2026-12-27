// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"slices"
	"sync"
	"testing"

	"gorm.io/gorm/schema"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// Skill and SkillFile are read and written in place of the tables' models, and
// their columns are what the reads name: a column the model has and these lack
// would be read as empty.
func TestSkillRowsHaveEveryColumn(t *testing.T) {
	columns := func(m any) (string, []string) {
		t.Helper()
		s, err := schema.Parse(m, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		names := slices.Clone(s.DBNames)
		slices.Sort(names)
		return s.Table, names
	}
	for _, c := range []struct{ row, model any }{
		{&Skill{}, &teammodel.TeamSkill{}},
		{&SkillFile{}, &teammodel.TeamSkillFile{}},
	} {
		table, got := columns(c.row)
		modelTable, want := columns(c.model)
		if table != modelTable || !slices.Equal(got, want) {
			t.Errorf("%T is %s %v, want %s %v", c.row, table, got, modelTable, want)
		}
	}
}
