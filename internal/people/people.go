// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package people puts accounts' names into rows that hold only their ids.
// Accounts are AgentRQ's, in tables of its own: an add-on's SQL never names
// them, and reads people through AgentRQ's Host alone.
package people

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/agentrq/agentrq/backend/addon"
)

// Users reads accounts by id, as addon.Host's Users does: one that is gone or
// deleted is left out.
type Users func(ctx context.Context, ids []int64) (map[int64]addon.User, error)

// Person is an account a row names by its id, 0 for none, and where the row
// shows it. A nil field is not shown.
type Person struct {
	ID                   int64
	Name, Email, Picture *string
	// Account is the account's own id, where the row may name it by another.
	Account *int64
}

// batch is how many accounts one read asks for: SQLite takes at most 32766
// values in a statement.
const batch = 30000

// Name fills in everyone in one read of up to batch accounts, however many
// rows name them, and reads nothing for nobody. Someone gone or deleted keeps what the row has. A nil
// Users leaves the rows as they are.
func (u Users) Name(ctx context.Context, everyone []Person) error {
	if u == nil {
		return nil
	}
	seen := map[int64]bool{0: true}
	var ids []int64
	for _, p := range everyone {
		if !seen[p.ID] {
			seen[p.ID] = true
			ids = append(ids, p.ID)
		}
	}
	users := make(map[int64]addon.User, len(ids))
	for some := range slices.Chunk(ids, batch) {
		read, err := u(ctx, some)
		if err != nil {
			return err
		}
		maps.Copy(users, read)
	}
	for _, p := range everyone {
		if a, ok := users[p.ID]; ok {
			set(p.Name, a.Name)
			set(p.Email, a.Email)
			set(p.Picture, a.Picture)
			set(p.Account, a.ID)
		}
	}
	return nil
}

func set[T any](to *T, v T) {
	if to != nil {
		*to = v
	}
}

// FoldEmail is an address as two are compared by. Letters beyond ASCII stay:
// some become an ASCII one in lower case, and another mailbox's address with
// them.
func FoldEmail(email string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, strings.TrimSpace(email))
}

// LowerEmail is an address as team invitations had it before FoldEmail: in lower
// case. A letter that becomes an ASCII one stays, as in FoldEmail.
func LowerEmail(email string) string {
	return strings.Map(func(r rune) rune {
		if l := unicode.ToLower(r); r < utf8.RuneSelf || l >= utf8.RuneSelf {
			return l
		}
		return r
	}, strings.TrimSpace(email))
}
