// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountmove

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
)

// What the add-ons keep apart is not merged, and is told with why; of the rest
// each has what they say of it. The server asks as often as it likes.
func TestMergesOf(t *testing.T) {
	t.Cleanup(func() { parts = map[string]Part{} })
	ctx, down := context.Background(), errors.New("down")
	pairs := []addon.WorkspaceMerge{{WorkspaceID: 1, OtherID: 11, Name: "api"}, {WorkspaceID: 2, OtherID: 12, Name: "web", AllowsAll: true}, {WorkspaceID: 3, OtherID: 13, Name: "fix", ForkOfID: 2}}
	server := func(_ context.Context, m addon.AccountMove) ([]addon.WorkspaceMerge, error) {
		if m.FromUserID != 7 || m.ToUserID != 8 {
			t.Errorf("asked of %+v", m)
		}
		var out []addon.WorkspaceMerge
		for range 2 {
			apart, err := m.Apart(nil, pairs)
			if err != nil {
				return nil, err
			}
			out = slices.DeleteFunc(slices.Clone(pairs), func(p addon.WorkspaceMerge) bool { return slices.Contains(apart, p.WorkspaceID) })
		}
		return out, nil
	}
	says := func(words ...Word) sayer {
		return func(*gorm.DB, []addon.WorkspaceMerge) ([]Word, error) { return words, nil }
	}
	fails := func(*gorm.DB, []addon.WorkspaceMerge) ([]Word, error) { return nil, down }

	got, err := MergesOf(ctx, server, 7, 8)
	if want := "{[{{1 11 api 0 false} []} {{2 12 web 0 true} []} {{3 13 fix 2 false} []}] []}"; err != nil || fmt.Sprint(got) != want {
		t.Errorf("nobody says anything: %v, %v, want %s", got, err, want)
	}
	// An add-on the server was set up without is not asked.
	Have("teams", Part{Apart: fails, Merging: fails})
	if got, err := MergesOf(ctx, server, 7, 8); err != nil || len(got.Merged) != 3 {
		t.Errorf("without Teams: %v, %v", got, err)
	}
	for _, name := range []string{"teams", "webhook", "other"} {
		addon.Register(addon.AddOn{Name: name, Block: name, Defaults: []byte("enabled: false\n"), Build: func(addon.Host) (addon.Parts, error) { return addon.Parts{}, nil }})
	}
	// 99 is none of them, and says nothing.
	Have("teams", Part{Apart: says(Word{1, "Shared."}, Word{99, "Gone."})})
	Have("webhook", Part{Merging: says(Word{1, "Sends."}, Word{2, "Sends."})})
	Have("other", Part{Merging: says(Word{2, "More."})})
	got, err = MergesOf(ctx, server, 7, 8)
	if want := "{[{{2 12 web 0 true} [Sends. More.]} {{3 13 fix 2 false} []}] [{api Shared.}]}"; err != nil || fmt.Sprint(got) != want {
		t.Errorf("%v, %v, want %s", got, err, want)
	}
	if ids, err := Apart(nil, pairs); err != nil || !slices.Equal(ids, []int64{1, 99}) {
		t.Errorf("apart %v, %v", ids, err)
	}

	// Unread, nothing is taken for an answer.
	for _, p := range []Part{{Apart: fails}, {Merging: fails}} {
		Have("other", p)
		if got, err := MergesOf(ctx, server, 7, 8); !errors.Is(err, down) || got.Merged != nil {
			t.Errorf("failing: %v, %v", got, err)
		}
	}
	Have("other", Part{Apart: fails})
	if _, err := Apart(nil, pairs); !errors.Is(err, down) {
		t.Errorf("failing as it moves: %v", err)
	}
}
