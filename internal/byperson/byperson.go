// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package byperson carries, in a request's context, who makes its change
// where that is not the account the change is made on, for the histories that
// say who did something.
package byperson

import "context"

type key struct{}

// With is the context of a request of person's on account: ctx itself when
// they are the account.
func With(ctx context.Context, person, account int64) context.Context {
	if person == account {
		return ctx
	}
	return context.WithValue(ctx, key{}, person)
}

// Of is the person ctx names, 0 when the account itself makes the change, or
// nobody is signed in.
func Of(ctx context.Context) int64 {
	id, _ := ctx.Value(key{}).(int64)
	return id
}
