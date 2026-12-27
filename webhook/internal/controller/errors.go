// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

type err string

func (e err) Error() string { return string(e) }

const (
	// errTooLarge is a message over maxPayload, which is never queued.
	errTooLarge  err = "the message is larger than a delivery may be"
	errBadSecret err = "webhook: malformed secret"
)
