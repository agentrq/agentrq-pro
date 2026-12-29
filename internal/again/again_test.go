// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package again

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

var errDown = errors.New("down")

// failing fails its first n calls with err, and counts them all.
func failing(n int, err error, calls *int) func() error {
	return func() error {
		*calls++
		if *calls <= n {
			return err
		}
		return nil
	}
}

func TestDoTriesAgainEverLessOften(t *testing.T) {
	var waits []time.Duration
	calls := 0
	err := Do(context.Background(), func(_ context.Context, d time.Duration) bool {
		waits = append(waits, d)
		return true
	}, Longest, failing(7, errDown, &calls))
	ms := time.Millisecond
	if want := []time.Duration{250 * ms, 500 * ms, 1000 * ms, 2000 * ms, 4000 * ms, 5000 * ms, 5000 * ms}; err != nil || calls != 8 || !slices.Equal(waits, want) {
		t.Errorf("%d calls, waits %v: %v", calls, waits, err)
	}
}

func TestDoGivesUp(t *testing.T) {
	for name, c := range map[string]struct {
		within, waited time.Duration
		calls          int
		err            error
	}{
		"after within":           {within: time.Second, waited: time.Second, calls: 4, err: errDown},
		"with no time left":      {calls: 1, err: errDown},
		"at once on a final one": {within: time.Second, calls: 1, err: Final(errDown)},
	} {
		var waited time.Duration
		calls := 0
		err := Do(context.Background(), func(_ context.Context, d time.Duration) bool {
			waited += d
			return true
		}, c.within, failing(100, c.err, &calls))
		if !errors.Is(err, errDown) || calls != c.calls || waited != c.waited {
			t.Errorf("%s: %d calls after %v: %v", name, calls, waited, err)
		}
	}
	if Final(nil) != nil {
		t.Error("no error is final")
	}
}

// A server that stops tries what waits once more, without the wait.
func TestDoTriesOnceMoreAsTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := Do(ctx, nil, Longest, func() error {
		if calls++; calls == 2 {
			cancel()
		}
		return errDown
	})
	if !errors.Is(err, errDown) || calls != 2 {
		t.Errorf("%d calls: %v", calls, err)
	}
	calls = 0
	ctx, cancel = context.WithCancel(context.Background())
	if err := Do(ctx, func(ctx context.Context, d time.Duration) bool {
		cancel()
		return Sleep(ctx, time.Hour)
	}, Longest, failing(1, errDown, &calls)); err != nil || calls != 2 {
		t.Errorf("%d calls: %v", calls, err)
	}
}
