// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/model"
)

// What another add-on that builds on the organizations uses. It imports this
// package, so it registers, builds and starts after it, and its hooks run
// after this one's.

// built is whether the add-on was built in this start.
var built atomic.Bool

// Built is whether the add-on was built in this start: on, and licensed. Its
// setting alone does not say it.
func Built() bool { return built.Load() }

// Memberships selects who is in which organization: id, organization_id and
// user_id. id is the account's own for its Personal organization, the one
// that what they make belongs to, and any other id for the others.
func Memberships(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Member{}).Select("id", "organization_id", "user_id")
}

// Organizations selects the id of every organization.
func Organizations(db *gorm.DB) *gorm.DB {
	return db.Model(&model.Organization{}).Select("id")
}
