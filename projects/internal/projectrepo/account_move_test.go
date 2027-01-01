// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
)

// The projects of the teams an account is in stay when it moves, by name.
func TestStaying(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r testRepo) {
		projectSeed(t, db, "ENG")
		p := projectWithParts(t, r)
		for account, want := range map[int64]string{pjBob: fmt.Sprintf("[{Projects, with their issues [%s]}]", p.Name), 999: "[{Projects, with their issues []}]"} {
			if got, err := Staying(db, account); err != nil || fmt.Sprint(got) != want {
				t.Errorf("of %d: %v, %v, want %s", account, got, err, want)
			}
		}
		failTeamStatement(t, db, "query", "addon_projects_projects", 0)
		if _, err := Staying(db, pjBob); !errors.Is(err, errTeamDB) {
			t.Errorf("unread: %v", err)
		}
	})
}
