// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package coredb is the few SQL helpers the add-on's repository shares, as
// AgentRQ's own of the same name: the error of a row that is not there, a
// version conflict, a one-row read and a LIKE escape. Teams' rows, their
// locks and their history are the Teams add-on's API's (package teams).
package coredb

import (
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
)

// ErrNotFound is a row that is not there, or one the caller may not see.
var ErrNotFound = addon.ErrNotFound

// TeamVersionConflict is a change made from a version another change has
// replaced: Current is the version now, and Of what changed, a team when
// empty.
type TeamVersionConflict struct {
	Current int64
	Of      string
}

func (e *TeamVersionConflict) Error() string {
	of := e.Of
	if of == "" {
		of = "team"
	}
	return fmt.Sprintf("the %s changed: it is at version %d", of, e.Current)
}

// First reads the one row q finds into a T, or ErrNotFound.
func First[T any](q *gorm.DB) (T, error) {
	var rows []T
	if err := q.Limit(1).Find(&rows).Error; err != nil {
		var zero T
		return zero, err
	}
	if len(rows) == 0 {
		var zero T
		return zero, ErrNotFound
	}
	return rows[0], nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// EscapeLike escapes s for a LIKE pattern with ESCAPE '\'.
func EscapeLike(s string) string { return likeEscaper.Replace(s) }
