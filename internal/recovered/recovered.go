// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package recovered keeps a panic in an add-on's background work from ending
// the server, which recovers no goroutine that is not its own.
package recovered

import (
	"fmt"
	"runtime/debug"

	"github.com/getsentry/sentry-go"
	zlog "github.com/rs/zerolog/log"
)

// Log, deferred itself, ends a panic here with one error line holding the
// stack. what names the work. The work must leave no lock held.
func Log(what string) {
	if v := recover(); v != nil {
		zlog.Error().Str("in", what).Str("panic", fmt.Sprint(v)).Bytes("stack", debug.Stack()).Msg("recovered from a panic")
		// Does nothing unless Sentry is set up.
		sentry.CurrentHub().Clone().Recover(v)
	}
}
