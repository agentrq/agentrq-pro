// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountid

// err is an error of this package's.
type err string

func (e err) Error() string { return string(e) }

const (
	// ErrReadResets is a reset log that could not be read.
	ErrReadResets err = "read the account id resets"
	// ErrMoveRows is a catch-up whose rows could not be moved: none were.
	ErrMoveRows err = "move the rows by the account id resets"
	// ErrModel is a model GORM cannot read.
	ErrModel err = "read the model"
)
