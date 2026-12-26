// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package peopletest

import (
	"context"
	"reflect"
	"testing"

	"github.com/agentrq/agentrq/backend/addon"
)

func TestUsers(t *testing.T) {
	ann := addon.User{ID: 1, Name: "Ann"}
	got, err := Users(ann, addon.User{ID: 2})(context.Background(), []int64{1, 3})
	if err != nil || !reflect.DeepEqual(got, map[int64]addon.User{1: ann}) {
		t.Errorf("read %v, %v", got, err)
	}
}
