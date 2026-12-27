// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

type err string

func (e err) Error() string { return string(e) }

// ErrNotFound is a row that is not there.
const ErrNotFound err = "not found"
