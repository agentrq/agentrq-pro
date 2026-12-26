// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq/backend/addon"
)

func TestAccount(t *testing.T) {
	down := errors.New("down")
	for _, err := range []error{nil, down} {
		var asked addon.Person
		a := ServerAccounts{Find: func(_ context.Context, p addon.Person) (addon.User, error) {
			asked = p
			return addon.User{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}, err
		}}
		want := entity.Account{ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}
		if err != nil {
			want = entity.Account{}
		}
		got, gotErr := a.Account(context.Background(), entity.Person{Email: "ada@example.com", Name: "A", Picture: "https://p/a", SignUpRegion: "eu"})
		if gotErr != err || got != want || asked != (addon.Person{Email: "ada@example.com", Name: "A", Picture: "https://p/a", SignUpRegion: "eu"}) {
			t.Errorf("found %+v, %v, having asked for %+v", got, gotErr, asked)
		}
	}
}

func TestPeople(t *testing.T) {
	down := errors.New("down")
	for _, err := range []error{nil, down} {
		a := ServerAccounts{Users: func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
			return map[int64]addon.User{ids[0]: {ID: ids[0], Email: "ada@example.com", Name: "Ada", Picture: "/p"}}, err
		}}
		want := map[int64]entity.Account{7: {ID: 7, Email: "ada@example.com", Name: "Ada", Picture: "/p"}}
		if err != nil {
			want = nil
		}
		if got, gotErr := a.People(context.Background(), []int64{7, 8}); gotErr != err || !reflect.DeepEqual(got, want) {
			t.Errorf("found %+v, %v", got, gotErr)
		}
	}
}
