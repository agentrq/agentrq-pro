// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import "errors"

type err string

func (e err) Error() string { return string(e) }

// ErrNotFound is a row that is not there.
const ErrNotFound err = "not found"

// WrittenMeanwhile is whether err is another transaction's doing, which a new
// one gets past. Where the operator made REPEATABLE READ the database's
// default, Postgres ends whoever waited for a row so, as what they see is from
// before the wait.
func WrittenMeanwhile(err error) bool {
	var pg interface{ SQLState() string }
	return errors.As(err, &pg) && (pg.SQLState() == "40001" || pg.SQLState() == "40P01") // serialization failure, deadlock
}
