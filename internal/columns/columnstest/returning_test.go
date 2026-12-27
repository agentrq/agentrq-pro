// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package columnstest

import "gorm.io/gorm/clause"

// returning names no column, so it is RETURNING *.
var returning = clause.Returning{}
