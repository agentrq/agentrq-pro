// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import "errors"

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrNotFound is a row that is not there.
	ErrNotFound err = "not found"
	// ErrObjectType is a kind of object this add-on does not know.
	ErrObjectType err = "no such type of object"
)

// WrittenMeanwhile is whether err is another transaction's doing, which a new
// one gets past.
func WrittenMeanwhile(err error) bool {
	var pg interface{ SQLState() string }
	return errors.As(err, &pg) && (pg.SQLState() == "40001" || pg.SQLState() == "40P01") // serialization failure, deadlock
}
