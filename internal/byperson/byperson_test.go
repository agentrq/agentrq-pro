// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package byperson

import (
	"context"
	"errors"
	"testing"
)

func TestOnlyAPersonWhoIsNotTheAccountIsNamed(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		ctx  context.Context
		want int64
	}{
		{ctx, 0},
		{With(ctx, 1, 1), 0},
		{With(ctx, 2, 1), 2},
	} {
		if got := Of(c.ctx); got != c.want {
			t.Errorf("Of = %d, want %d", got, c.want)
		}
	}
}

func TestAChangeThatMayShareNothingNewSaysWhy(t *testing.T) {
	ctx := context.Background()
	why := errors.New("no")
	if got := NoNewShares(ctx); got != nil {
		t.Errorf("NoNewShares = %v", got)
	}
	if got := NoNewShares(WithoutNewShares(ctx, why)); got != why {
		t.Errorf("NoNewShares = %v", got)
	}
}
