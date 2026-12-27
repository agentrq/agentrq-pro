// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package columns names a model's columns for the queries that write their
// own select list. No statement an add-on makes answers *: while two releases
// share a Postgres database, a column the newer one adds would fail the older
// one's next such read on every connection that had it cached ("cached plan
// must not change result type").
package columns

import (
	"strings"

	"gorm.io/gorm"
)

// Of is every column of model that this build knows, each under table (a
// table's name or its alias), as a select list. model is one of our models,
// which parse.
func Of(db *gorm.DB, model any, table string) string {
	stmt := &gorm.Statement{DB: db}
	_ = stmt.Parse(model)
	named := make([]string, len(stmt.Schema.DBNames))
	for i, c := range stmt.Schema.DBNames {
		named[i] = table + "." + c
	}
	return strings.Join(named, ", ")
}
