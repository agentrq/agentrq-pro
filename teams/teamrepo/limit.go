// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// Teams are those the organization of the account is in, made or joined.
var Teams = limit.Kind{Key: "teams", Label: "Teams", Help: "Teams a user is in, made or joined.", Free: "Leave", Category: limit.TeamsAndProjects, Order: 30, Count: func(tx *gorm.DB, account int64) (n int64, err error) {
	return n, tx.Model(&teammodel.TeamMember{}).Where("user_id = ?", account).Count(&n).Error
}, CountEach: func(tx *gorm.DB, accounts []int64) (map[int64]int64, error) {
	return limit.CountByAccount(tx.Model(&teammodel.TeamMember{}).Where("user_id IN ?", accounts))
}}
