// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
)

// Projects are those of the teams the organization of the account is in,
// whoever made them; an archived one takes no place. Who counts is decided
// here and in takePlace alone.
var Projects = limit.Kind{Key: "projects", Label: "Projects", Help: "Projects of the teams a user is in, whoever made them, without the archived ones.",
	Free: "Archive or delete", Else: "leave a team", Note: "Every project of your teams counts, whoever made it.",
	Category: limit.TeamsAndProjects, Order: 40, Count: func(tx *gorm.DB, account int64) (n int64, err error) {
		return n, tx.Model(&projectmodel.Project{}).Where("status <> ? AND team_id IN (?)", projectmodel.ProjectStatusArchived, teamsOf(tx, account)).Count(&n).Error
	}, CountEach: func(tx *gorm.DB, accounts []int64) (map[int64]int64, error) {
		return limit.CountByAccount(tx.Table("(?) AS m", teams.Members(tx).Where("user_id IN ?", accounts)).
			Joins("JOIN (?) AS p ON p.team_id = m.team_id", tx.Model(&projectmodel.Project{}).Select("team_id").Where("status <> ?", projectmodel.ProjectStatusArchived)))
	}}

// takePlace asks for a place for the project tx has just made in the team, or
// taken out of the archive, in the organization of the account that did. The
// project counts for everybody in the team, so nobody of them takes a place
// until tx ends: two at once, in two teams they share, would both get the
// last one. Call it after every other lock.
func takePlace(tx *gorm.DB, account, teamID int64) error {
	var members []int64
	if err := teams.Members(tx).Select("user_id").Where("team_id = ?", teamID).Pluck("user_id", &members).Error; err != nil {
		return err
	}
	return limit.Take(tx, account, Projects, members...)
}
