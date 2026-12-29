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
	"sync"
	"time"
)

const (
	// Longest is how long a failure is waited out: longer than a database
	// takes to restart or fail over.
	Longest = 10 * time.Minute
	// The first wait, doubled after each failure up to most.
	first = 250 * time.Millisecond
	most  = 5 * time.Second
	// Grace is how long the last tries have in all once the server begins to
	// stop: one that hangs must not take the time of what stops after it.
	Grace = 3 * time.Second
)

// tries has a slot for each call made again at one time, of the whole
// process: a database that is short of connections is not asked for more the
// longer it fails.
var tries = make(chan struct{}, 8)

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
// again after it failed halfway. A nil sleep is Sleep. Only a few calls made
// again run at one time, whoever makes them.
func Do(ctx context.Context, sleep func(context.Context, time.Duration) bool, within time.Duration, f func() error) error {
	if sleep == nil {
		sleep = Sleep
	}
	err := f()
	for wait := first; ; wait = min(2*wait, most) {
		if err == nil || within <= 0 || ctx.Err() != nil || errors.As(err, new(final)) {
			return err
		}
		wait = min(wait, within)
		within -= wait
		sleep(ctx, wait)
		err = one(f)
	}
}

// one calls f in one of the slots of tries.
func one(f func() error) error {
	tries <- struct{}{}
	defer func() { <-tries }()
	return f()
}

// Working is a context for work begun under ctx: it has ctx's values, and
// ends Grace after ctx does.
func Working(ctx context.Context) context.Context {
	work, cancel := context.WithCancel(context.WithoutCancel(ctx))
	context.AfterFunc(ctx, func() { time.AfterFunc(Grace, cancel) })
	return work
}

// Group does work again in the background, until it is stopped.
type Group struct {
	sleep  func(context.Context, time.Duration) bool
	ctx    context.Context
	cancel context.CancelFunc
	work   context.Context
	mu     sync.Mutex
	wg     sync.WaitGroup
}

// NewGroup is a group whose waits are sleep's; nil is Sleep.
func NewGroup(sleep func(context.Context, time.Duration) bool) *Group {
	ctx, cancel := context.WithCancel(context.Background())
	return &Group{sleep: sleep, ctx: ctx, cancel: cancel, work: Working(ctx)}
}

// Go does f, which failed with err, again as Do does, for up to Longest, and
// calls lost with the last error if it never succeeds. f is given ctx's
// values, not its end: the request ctx is of may be over. A group that is
// stopped tries nothing more.
func (g *Group) Go(ctx context.Context, err error, f func(context.Context) error, lost func(error)) {
	g.mu.Lock()
	if g.ctx.Err() != nil {
		g.mu.Unlock()
		lost(err)
		return
	}
	g.wg.Add(1)
	g.mu.Unlock()
	go func() {
		defer g.wg.Done()
		work, cancel := context.WithCancel(context.WithoutCancel(ctx))
		defer cancel()
		defer context.AfterFunc(g.work, cancel)()
		if err := Do(g.ctx, g.sleep, Longest, func() error { return f(work) }); err != nil {
			lost(err)
		}
	}()
}

// Stop has what waits tried once more, and returns once all is done, or
// ctx's error if it ends first.
func (g *Group) Stop(ctx context.Context) error {
	g.mu.Lock()
	g.cancel()
	g.mu.Unlock()
	done := make(chan struct{})
	go func() {
		g.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
