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
	// Nobody to name reads nothing.
	if err := users.Name(context.Background(), []Person{{}}); err != nil || len(asked) != 1 {
		t.Errorf("nobody: asked %v, %v", asked, err)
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
