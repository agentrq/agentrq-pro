// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import "github.com/agentrq/agentrq/backend/addon"

type err string

func (e err) Error() string { return string(e) }

// ErrNotFound is a webhook or delivery that is not there: the server's own,
// as its accounts and workspaces answer.
var ErrNotFound = addon.ErrNotFound

// ErrConflict is a change to a webhook changed since it was read.
const ErrConflict err = "the webhook was changed meanwhile; reload it and try again"
