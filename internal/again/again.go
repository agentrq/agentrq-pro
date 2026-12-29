// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package again does work that a passing failure stopped, such as a database
// connection that ended, once more: what an event asks for is done by nobody
// else, so left undone it is lost.
package again

import (
	"context"
	"errors"
	"time"
)

const (
	// Longest is how long a failure is waited out: longer than a database
	// takes to restart or fail over.
	Longest = 10 * time.Minute
	// The first wait, doubled after each failure up to most.
	first = 250 * time.Millisecond
	most  = 5 * time.Second
)

// final is an error that trying again does not help.
type final struct{ error }

func (f final) Unwrap() error { return f.error }

// Final marks err, if any, as one that trying again does not help.
func Final(err error) error {
	if err == nil {
		return nil
	}
	return final{err}
}

// Sleep waits for d, or until ctx ends, which it reports as false.
func Sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// Do calls f until it succeeds or its error is Final, with waits of within in
// all between the calls, and returns the last error. Once ctx ends it calls f
// one last time, at once. f is called at least once, and must be safe to call
// again after it failed halfway. A nil sleep is Sleep.
func Do(ctx context.Context, sleep func(context.Context, time.Duration) bool, within time.Duration, f func() error) error {
	if sleep == nil {
		sleep = Sleep
	}
	for wait := first; ; wait = min(2*wait, most) {
		err := f()
		if err == nil || within <= 0 || ctx.Err() != nil || errors.As(err, new(final)) {
			return err
		}
		wait = min(wait, within)
		within -= wait
		sleep(ctx, wait)
	}
}
