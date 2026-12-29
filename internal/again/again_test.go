// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package again

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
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

type key struct{}

// A group does its work again after the request that began it is over, with
// the request's values, and a stop has what waits tried once more.
func TestGroup(t *testing.T) {
	for name, works := range map[string]bool{"the last try works": true, "it never does": false} {
		asleep := make(chan struct{})
		g := NewGroup(func(ctx context.Context, _ time.Duration) bool {
			close(asleep)
			return Sleep(ctx, time.Hour)
		})
		ctx, cancel := context.WithCancel(context.WithValue(context.Background(), key{}, "agent"))
		cancel()
		calls, lost := 0, 0
		g.Go(ctx, errDown, func(ctx context.Context) error {
			calls++
			if ctx.Err() != nil || ctx.Value(key{}) != "agent" {
				t.Errorf("%s: ctx is %v with %v", name, ctx.Err(), ctx.Value(key{}))
			}
			if works && calls == 2 {
				return nil
			}
			return errDown
		}, func(error) { lost++ })
		<-asleep
		if err := g.Stop(context.Background()); err != nil || calls != 2 || works != (lost == 0) {
			t.Errorf("%s: %d calls, lost %d: %v", name, calls, lost, err)
		}
		g.Go(ctx, errDown, func(context.Context) error { calls++; return nil }, func(err error) {
			if lost++; !errors.Is(err, errDown) {
				t.Errorf("lost for %v", err)
			}
		})
		if calls != 2 || lost == 0 {
			t.Errorf("%s: stopped, it made %d calls and lost %d", name, calls, lost)
		}
	}
}

// Work that hangs ends soon after the stop, and a stop waits no longer than
// it may.
func TestAStopEndsWorkThatHangs(t *testing.T) {
	g := NewGroup(nil)
	hangs := make(chan struct{})
	g.Go(context.Background(), errDown, func(ctx context.Context) error {
		close(hangs)
		<-ctx.Done()
		return ctx.Err()
	}, func(error) {})
	<-hangs
	over, cancel := context.WithCancel(context.Background())
	cancel()
	if err := g.Stop(over); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	began := time.Now()
	if err := g.Stop(context.Background()); err != nil || time.Since(began) > Grace+5*time.Second {
		t.Errorf("stopped after %v: %v", time.Since(began), err)
	}
}

// However much fails, only a few calls are made again at one time.
func TestOnlyAFewTriesRunAtOnce(t *testing.T) {
	var running, highest, all atomic.Int32
	g := NewGroup(func(context.Context, time.Duration) bool { return true })
	var wg sync.WaitGroup
	for range 60 {
		wg.Add(1)
		again := false
		g.Go(context.Background(), errDown, func(context.Context) error {
			if !again {
				again = true
				return errDown
			}
			n := running.Add(1)
			defer running.Add(-1)
			for h := highest.Load(); n > h && !highest.CompareAndSwap(h, n); h = highest.Load() {
			}
			time.Sleep(time.Millisecond)
			all.Add(1)
			wg.Done()
			return nil
		}, func(error) {})
	}
	wg.Wait()
	if err := g.Stop(context.Background()); err != nil || all.Load() != 60 || int(highest.Load()) > cap(tries) {
		t.Errorf("%d done, %d at once: %v", all.Load(), highest.Load(), err)
	}
}
