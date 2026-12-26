// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// Projects are those of the teams the organization of the account is in,
// whoever made them; an archived one takes no place.
var Projects = limit.Kind{Key: "projects", Label: "Projects", Help: "Projects of the teams an organization is in, without the archived ones.", Free: "Archive or delete one", Category: limit.TeamsAndProjects, Order: 40, Count: func(tx *gorm.DB, account int64) (n int64, err error) {
	return n, tx.Model(&projectmodel.Project{}).Where("status <> ? AND team_id IN (?)", projectmodel.ProjectStatusArchived, teamsOf(tx, account)).Count(&n).Error
}}
