// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package limit

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
)

func none(*gorm.DB, int64) (int64, error) { return 0, nil }

// only has the registry hold kinds alone, and nothing keep the limits, while
// the test runs.
func only(t *testing.T, all ...Kind) {
	t.Helper()
	before, kept := kinds, keeper.Load()
	kinds = nil
	Keep(nil)
	t.Cleanup(func() { kinds = before; keeper.Store(kept) })
	for _, k := range all {
		Register(k)
	}
}

func TestRegister(t *testing.T) {
	at := Category{"All", "All there is."}
	things := Kind{Key: "things", Label: "Things", Help: "Every thing.", Free: "Drop", Category: at, Order: 20, Count: none}
	only(t, things, Kind{Key: "others", Label: "Others", Help: "The others.", Category: at, Order: 10, Least: 1, Deletes: true})
	if all := Kinds(); len(all) != 2 || all[0].Key != "others" || all[1].Key != "things" {
		t.Errorf("the kinds are %+v, want them in their order", all)
	}
	for name, k := range map[string]Kind{
		"no key": {Label: "More", Help: "More.", Free: "Drop", Category: at, Count: none}, "no label": {Key: "more", Help: "More.", Free: "Drop", Category: at, Count: none},
		"no help": {Key: "more", Label: "More", Free: "Drop", Category: at, Count: none}, "no advice": {Key: "more", Label: "More", Help: "More.", Category: at, Count: none},
		"no category": {Key: "more", Label: "More", Help: "More.", Free: "Drop", Category: Category{Help: "More."}, Count: none}, "a category without its line": {Key: "more", Label: "More", Help: "More.", Free: "Drop", Category: Category{Title: "More"}, Count: none},
		"no count": {Key: "more", Label: "More", Help: "More.", Free: "Drop", Category: at}, "there already": things,
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: registered", name)
				}
			}()
			Register(k)
		}()
	}
	if len(Kinds()) != 2 {
		t.Errorf("a refused kind was registered: %+v", Kinds())
	}
}

func TestTake(t *testing.T) {
	only(t)
	things := Kind{Key: "things", Label: "Active things", Free: "Drop"}
	if err := Take(nil, 7, things); err != nil {
		t.Errorf("with nothing that keeps the limits: %v", err)
	}
	tx, down := &gorm.DB{}, errors.New("down")
	places, over := int64(3), int64(1)
	var failing error
	Keep(func(in *gorm.DB, account int64, others []int64, k Kind) (int64, int64, error) {
		if in != tx || account != 7 || k.Key != "things" || !slices.Equal(others, []int64{8, 9}) {
			t.Errorf("asked for %d, %v, %s, or not in the transaction", account, others, k.Key)
		}
		return places, over, failing
	})
	var refusal *addon.Refusal
	err := Take(tx, 7, things, 8, 9)
	if !errors.As(err, &refusal) || refusal.Status != http.StatusForbidden ||
		refusal.Message != "Your organization has reached its limit of active things (3). Drop one first, or ask the admin of this server for more." {
		t.Errorf("with no place left: %v", err)
	}
	// How many have to go is said as it is, and what else may help.
	over, things.Note, things.Else = 6, "Those of others count too.", "leave"
	if err := Take(tx, 7, things, 8, 9); err == nil || err.Error() != "Your organization has reached its limit of active things (3). Those of others count too. Drop 6 first, leave, or ask the admin of this server for more." {
		t.Errorf("far over the limit: %v", err)
	}
	// Where the limit is zero, nothing else helps.
	places = 0
	if err := Take(tx, 7, things, 8, 9); err == nil || err.Error() != "Your organization has reached its limit of active things (0). Those of others count too. Drop 6 first, or ask the admin of this server for more." {
		t.Errorf("a limit of zero: %v", err)
	}
	places, over = 3, 0
	if err := Take(tx, 7, things, 8, 9); err != nil {
		t.Errorf("with a place: %v", err)
	}
	failing = down
	if err := Take(tx, 7, things, 8, 9); !errors.Is(err, down) || errors.As(err, &refusal) {
		t.Errorf("not known: %v", err)
	}
	failing = fmt.Errorf("%w: %w", ErrMeanwhile, down)
	if err := Take(tx, 7, things, 8, 9); !errors.As(err, &refusal) || refusal.Status != http.StatusConflict || refusal.Message != "Something else was being added to your organization at the same moment. Please try again." {
		t.Errorf("another took one meanwhile: %v", err)
	}
	if ErrMeanwhile.Error() != "somebody else took a place meanwhile" {
		t.Errorf("the error reads %q", ErrMeanwhile)
	}
}

func TestExpiring(t *testing.T) {
	if ctx := t.Context(); IsExpiring(ctx) || !IsExpiring(Expiring(ctx)) {
		t.Error("what expires is not told from what a person deletes")
	}
}
