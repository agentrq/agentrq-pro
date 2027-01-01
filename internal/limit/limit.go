// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package limit is where an add-on says that a thing it makes can have a
// limit, and asks for a place as it makes one. The Limits add-on holds the
// limits. Without it every place is given, so no add-on depends on it.
package limit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
)

type err string

func (e err) Error() string { return string(e) }

// ErrMeanwhile is a Keeper's answer when somebody else took a place in the
// same organization at that moment and tx can no longer tell how many are
// left. A new transaction can.
const ErrMeanwhile err = "somebody else took a place meanwhile"

type (
	// Category is a heading on the admin's page, and a line on what is under
	// it.
	Category struct{ Title, Help string }

	// Kind is a thing each account of an organization can have only so many of.
	Kind struct {
		// Key is the name the limit is stored under: never renamed.
		Key string
		// Label is its name for people, as in "Active agent connections".
		Label string
		// Help says in a sentence what is counted, for the admin's page.
		Help string
		// Unit is what its number counts, as in "days", for the field on the
		// admin's page; "" where the label says it.
		Unit string
		// Free is what frees a place, as in "Stop": a refusal says it, with how
		// many. Empty for a kind that Deletes.
		Free string
		// Else is another way out, if there is one, as in "leave a team". A
		// limit of zero has none, so it is not said then.
		Else string
		// Note is a sentence for who is refused, on what is counted that they
		// may not expect; "" for most.
		Note string
		// Least is the smallest number it can be.
		Least int64
		// Deletes is whether it is no number of places but how long something
		// is kept: a lower one deletes, and nobody asks it for a place.
		Deletes bool
		// Category is where the admin's page shows it, and Order its place
		// among all kinds. Those of a category come one after another.
		Category Category
		Order    int
		// Count is how many the organization of account has in tx, with what
		// tx has made so far; nil for a kind that Deletes.
		Count func(tx *gorm.DB, account int64) (int64, error)
		// CountEach is Count of each of accounts, in one query for all; one
		// that has none may be left out. Without it they are counted one by
		// one.
		CountEach func(tx *gorm.DB, accounts []int64) (map[int64]int64, error)
	}

	// Keeper is how many places there are, and by how many the organization
	// is over them with what tx made last: 0 when that has a place.
	// ErrMeanwhile asks the person to try again. others are Take's.
	Keeper func(tx *gorm.DB, account int64, others []int64, k Kind) (places, over int64, err error)
)

// TeamsAndProjects has a kind from each of two add-ons.
var TeamsAndProjects = Category{"Teams and projects", "The teams each user may be in, and the projects of those. Lowering a limit removes nothing."}

var (
	mu     sync.RWMutex
	kinds  []Kind
	keeper atomic.Pointer[Keeper]
)

// Register adds a kind to those an admin can limit. An add-on calls it once
// for each, from its init. It panics on a kind that is not whole, or is there.
func Register(k Kind) {
	mu.Lock()
	defer mu.Unlock()
	if k.Key == "" || k.Label == "" || k.Help == "" || k.Category.Title == "" || k.Category.Help == "" || !k.Deletes && (k.Free == "" || k.Count == nil) {
		panic(fmt.Sprintf("limit: the kind %q needs a key, a label, a line of help, what frees a place, a category and a count", k.Key))
	}
	if slices.ContainsFunc(kinds, func(o Kind) bool { return o.Key == k.Key }) {
		panic(fmt.Sprintf("limit: the kind %q is registered twice", k.Key))
	}
	kinds = append(kinds, k)
	slices.SortStableFunc(kinds, func(a, b Kind) int { return a.Order - b.Order })
}

// Kinds are the registered kinds, in their Order.
func Kinds() []Kind {
	mu.RLock()
	defer mu.RUnlock()
	return slices.Clone(kinds)
}

// Keep has Take ask k; with nil, every place is given.
func Keep(k Keeper) {
	if k == nil {
		keeper.Store(nil)
		return
	}
	keeper.Store(&k)
}

// Take asks for a place for the thing of the kind k that tx has just made
// for account. Call it once the thing is saved, and end tx with its error. A
// refusal is an *addon.Refusal with a text for the person. Until tx ends,
// whoever else takes a place in the same organization waits. others are the
// accounts whose organizations the thing counts in too: they are not asked for
// a place, but nobody takes one there meanwhile either.
func Take(tx *gorm.DB, account int64, k Kind, others ...int64) error {
	_, no, err := Short(tx, account, k, 0, others...)
	if errors.Is(err, ErrMeanwhile) {
		return &addon.Refusal{Status: http.StatusConflict, Message: "Something else was being added to your organization at the same moment. Please try again."}
	}
	if err != nil {
		return err
	}
	if no != nil {
		return no
	}
	return nil
}

// Short is how many of more things of the kind k there would be no place for,
// if account got them all, and the refusal that says so; 0 and nil when they
// all have one. It is for saying beforehand what will not fit: it takes no
// place, so ask Take as each is made. With more 0 it is Take for a job, which
// runs again: ErrMeanwhile is its error, not a refusal.
func Short(tx *gorm.DB, account int64, k Kind, more int64, others ...int64) (int64, *addon.Refusal, error) {
	keep := keeper.Load()
	if keep == nil {
		return 0, nil, nil
	}
	asked := k
	if more > 0 {
		asked.Count = func(tx *gorm.DB, account int64) (int64, error) {
			n, err := k.Count(tx, account)
			return n + more, err
		}
	}
	places, over, err := (*keep)(tx, account, others, asked)
	if err != nil {
		return 0, nil, fmt.Errorf("limit: %s: %w", k.Key, err)
	}
	if over <= 0 {
		return 0, nil, nil
	}
	plan, err := PlanOf(tx, account)
	if err != nil {
		return 0, nil, fmt.Errorf("limit: %s: %w", k.Key, err)
	}
	way := "ask the admin of this server for more."
	if plan.ID != 0 {
		member, err := IsMember(tx, account)
		if err != nil {
			return 0, nil, fmt.Errorf("limit: %s: %w", k.Key, err)
		}
		if way = "get more under Settings, Billing."; member {
			way = "ask an admin of your organization for more."
		}
	}
	return over, &addon.Refusal{Status: http.StatusForbidden, Message: refusal(k, places, over, k.Key == Agents && plan.Extra > 0, way)}, nil
}

// refusal is what the person is told: over is how many have to go before one
// more fits, which is more than one after a limit was lowered, say. extras is
// whether places were bought that the organization shares, and way how to get
// another. It names nobody who has one.
func refusal(k Kind, places, over int64, extras bool, way string) string {
	msg := fmt.Sprintf("You have reached your limit of %s (%d). ", strings.ToLower(k.Label), places)
	if extras {
		msg += "No additional agent connection is free. "
	}
	if k.Note != "" {
		msg += k.Note + " "
	}
	many := "one"
	if over > 1 {
		many = strconv.FormatInt(over, 10)
	}
	msg += k.Free + " " + many + " first, "
	if k.Else != "" && places > 0 {
		msg += k.Else + ", "
	}
	return msg + "or " + way
}

type expiring struct{}

// Expiring is ctx for deleting what was kept for long enough: nobody deletes
// it, so what it belongs to stays as it is.
func Expiring(ctx context.Context) context.Context { return context.WithValue(ctx, expiring{}, true) }

// IsExpiring is whether ctx is one from Expiring.
func IsExpiring(ctx context.Context) bool { return ctx.Value(expiring{}) != nil }
