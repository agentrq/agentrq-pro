// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountmove

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/utils/tests"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
)

// What each add-on says is told together, Teams' before Projects', and a list
// of nothing is left out.
func TestWhatTheAddOnsSay(t *testing.T) {
	t.Cleanup(func() { parts = map[string]Part{} })
	ctx, down := context.Background(), errors.New("down")
	db, err := columnstest.Open(tests.DummyDialector{})
	if err != nil {
		t.Fatal(err)
	}
	says := func(titles ...string) func(*gorm.DB, int64) ([]Staying, error) {
		return func(_ *gorm.DB, from int64) ([]Staying, error) {
			out := []Staying{{Title: "Nothing"}}
			for _, title := range titles {
				out = append(out, Staying{Title: title, Names: []string{fmt.Sprint(from)}})
			}
			return out, nil
		}
	}
	refuses := func(why string) func(context.Context, int64, int64) ([]string, error) {
		return func(_ context.Context, from, to int64) ([]string, error) {
			return []string{fmt.Sprint(why, " ", from, " ", to)}, nil
		}
	}
	uses := func(id int64) func(*gorm.DB, int64) (bool, error) {
		return func(_ *gorm.DB, workspaceID int64) (bool, error) { return workspaceID == id, nil }
	}
	Have("projects", Part{Stays: says("Projects")})
	Have("teams", Part{Stays: says("Teams"), Uses: uses(5)})
	Have("limits", Part{Refuses: refuses("machines")})
	Have("webhook", Part{Uses: uses(6)})

	if got, err := Stays(ctx, db, 7); err != nil || fmt.Sprint(got) != "[{Teams [7]} {Projects [7]}]" {
		t.Errorf("stays %v, %v", got, err)
	}
	if got, err := Refuses(ctx, 7, 8); err != nil || fmt.Sprint(got) != "[machines 7 8]" {
		t.Errorf("refuses %v, %v", got, err)
	}
	for id, want := range map[int64]bool{4: false, 5: true, 6: true} {
		if got, err := Uses(nil, id); err != nil || got != want {
			t.Errorf("uses %d: %v, %v", id, got, err)
		}
	}

	// One that is off says nothing any more, and one that fails is no silence.
	Have("teams", Part{})
	if got, _ := Uses(nil, 5); got {
		t.Error("an add-on that is off uses it")
	}
	Have("limits", Part{
		Stays:   func(*gorm.DB, int64) ([]Staying, error) { return nil, down },
		Refuses: func(context.Context, int64, int64) ([]string, error) { return nil, down },
		Uses:    func(*gorm.DB, int64) (bool, error) { return false, down },
	})
	_, stays := Stays(ctx, db, 7)
	_, refusesErr := Refuses(ctx, 7, 8)
	_, usesErr := Uses(nil, 5)
	for _, err := range []error{stays, refusesErr, usesErr} {
		if !errors.Is(err, down) {
			t.Errorf("failed with %v", err)
		}
	}
}
