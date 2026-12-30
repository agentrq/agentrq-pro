// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package people

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/agentrq/agentrq/backend/addon"
)

type row struct {
	id                   int64
	name, email, picture string
}

func (r *row) person() Person {
	return Person{ID: r.id, Name: &r.name, Email: &r.email, Picture: &r.picture}
}

// Everyone is read at once, each id once, and put where their row shows
// them. Someone the server has no account for keeps what the row had.
func TestName(t *testing.T) {
	var asked []string
	users := Users(func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
		asked = append(asked, fmt.Sprint(ids))
		return map[int64]addon.User{1: {ID: 1, Name: "Ann", Email: "ann@x.io", Picture: "a.png"}, 2: {ID: 2}}, nil
	})
	rows := []row{{id: 1}, {id: 2, name: "old"}, {id: 1}, {id: 3, email: "3@deleted"}, {}}
	everyone := []Person{{ID: 1}} // shown nowhere
	for i := range rows {
		everyone = append(everyone, rows[i].person())
	}
	if err := users.Name(context.Background(), everyone); err != nil {
		t.Fatal(err)
	}
	want := "[{1 Ann ann@x.io a.png} {2   } {1 Ann ann@x.io a.png} {3  3@deleted } {0   }]"
	if got := fmt.Sprint(rows); got != want {
		t.Errorf("the rows are\n%s, want\n%s", got, want)
	}
	if fmt.Sprint(asked) != "[[1 2 3]]" {
		t.Errorf("asked for %v, want one read of 1, 2 and 3", asked)
	}
	account := int64(9)
	if err := users.Name(context.Background(), []Person{{ID: 1, Account: &account}}); err != nil || account != 1 {
		t.Errorf("the account is %d, %v", account, err)
	}
	asked = asked[:1]
	// Nobody to name reads nothing.
	if err := users.Name(context.Background(), []Person{{}}); err != nil || len(asked) != 1 {
		t.Errorf("nobody: asked %v, %v", asked, err)
	}
}

// More people than a statement takes values are read in as many parts.
func TestNameReadsManyInBatches(t *testing.T) {
	var asked []int
	users := Users(func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
		asked = append(asked, len(ids))
		out := make(map[int64]addon.User, len(ids))
		for _, id := range ids {
			out[id] = addon.User{ID: id, Name: fmt.Sprint(id)}
		}
		return out, nil
	})
	rows := make([]row, batch+5)
	everyone := make([]Person, len(rows))
	for i := range rows {
		rows[i].id = int64(i + 1)
		everyone[i] = rows[i].person()
	}
	if err := users.Name(context.Background(), everyone); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(asked) != fmt.Sprint([]int{batch, 5}) || batch > 32766 {
		t.Errorf("asked for %v at once", asked)
	}
	for _, r := range rows {
		if r.name != fmt.Sprint(r.id) {
			t.Fatalf("%d is named %q", r.id, r.name)
		}
	}
}

func TestNameWithoutAnAnswer(t *testing.T) {
	r := row{id: 1, name: "as it was"}
	down := errors.New("database unavailable")
	failing := Users(func(context.Context, []int64) (map[int64]addon.User, error) { return nil, down })
	if err := failing.Name(context.Background(), []Person{r.person()}); !errors.Is(err, down) {
		t.Errorf("a failed read answered %v", err)
	}
	if err := Users(nil).Name(context.Background(), []Person{r.person()}); err != nil || r.name != "as it was" {
		t.Errorf("no Users: %q, %v", r.name, err)
	}
}

// Two addresses that are one mailbox's are equal, and a letter that only looks
// like one in lower case, the Kelvin sign, stays another's.
func TestFoldEmail(t *testing.T) {
	for in, want := range map[string]string{" Alice@X.io ": "alice@x.io", "\u212aim@x.io": "\u212aim@x.io", "": ""} {
		if got := FoldEmail(in); got != want {
			t.Errorf("%q is %q, want %q", in, got, want)
		}
	}
}

// A letter that lower case makes an ASCII one is another mailbox's.
func TestLowerEmail(t *testing.T) {
	for from, want := range map[string]string{" Émile@X.io ": "émile@x.io", "\u212Aim@x.io": "\u212Aim@x.io", "ann@x.io": "ann@x.io"} {
		if got := LowerEmail(from); got != want {
			t.Errorf("%q is %q, want %q", from, got, want)
		}
	}
}
