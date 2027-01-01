// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountmove

import (
	"context"
	"errors"
	"slices"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
)

// Word is a sentence on the merge whose WorkspaceID it names.
type Word struct {
	WorkspaceID int64
	Says        string
}

// Merge is two workspaces that become one, and what the person has to know of
// it.
type Merge struct {
	addon.WorkspaceMerge
	Says []string
}

// Kept is a workspace that stays beside the one of its name, and why.
type Kept struct{ Name, Why string }

// Merges is what the server would merge as everything of an account moves, each
// before its forks, and what stays as two.
type Merges struct {
	Merged []Merge
	Apart  []Kept
}

// MergesOf asks the server, by its Host.AccountMerges, what it would merge as
// everything of the account from moves to the account to.
func MergesOf(ctx context.Context, ask func(context.Context, addon.AccountMove) ([]addon.WorkspaceMerge, error), from, to int64) (Merges, error) {
	var says []Word
	var kept []Kept
	merged, err := ask(ctx, addon.AccountMove{FromUserID: from, ToUserID: to, Apart: func(tx *gorm.DB, merges []addon.WorkspaceMerge) ([]int64, error) {
		// It may be asked more than once: the last answer counts.
		why, err := words(tx, merges, func(p Part) sayer { return p.Apart })
		if err != nil {
			return nil, err
		}
		kept = nil
		for _, w := range why {
			if i := slices.IndexFunc(merges, func(m addon.WorkspaceMerge) bool { return m.WorkspaceID == w.WorkspaceID }); i >= 0 {
				kept = append(kept, Kept{Name: merges[i].Name, Why: w.Says})
			}
		}
		says, err = words(tx, merges, func(p Part) sayer { return p.Merging })
		return ids(why), err
	}})
	if err != nil {
		return Merges{}, err
	}
	out := Merges{Apart: kept}
	for _, m := range merged {
		one := Merge{WorkspaceMerge: m}
		for _, w := range says {
			if w.WorkspaceID == m.WorkspaceID {
				one.Says = append(one.Says, w.Says)
			}
		}
		out.Merged = append(out.Merged, one)
	}
	return out, nil
}

// Apart is addon.AccountMove.Apart: the merges that are not to be, by what every
// add-on says.
func Apart(tx *gorm.DB, merges []addon.WorkspaceMerge) ([]int64, error) {
	why, err := words(tx, merges, func(p Part) sayer { return p.Apart })
	return ids(why), err
}

type sayer = func(*gorm.DB, []addon.WorkspaceMerge) ([]Word, error)

// words are what the add-ons say by the func pick gives of each. A server set up
// without one of them, as a test's may be, has none of its tables to ask.
func words(tx *gorm.DB, merges []addon.WorkspaceMerge, pick func(Part) sayer) ([]Word, error) {
	var out []Word
	var errs []error
	for _, p := range all() {
		say := pick(p)
		if say == nil || !slices.ContainsFunc(addon.Registered(), func(a addon.AddOn) bool { return a.Name == p.name }) {
			continue
		}
		some, err := say(tx, merges)
		out, errs = append(out, some...), append(errs, err)
	}
	return out, errors.Join(errs...)
}

func ids(words []Word) []int64 {
	out := make([]int64, len(words))
	for i, w := range words {
		out[i] = w.WorkspaceID
	}
	return out
}
