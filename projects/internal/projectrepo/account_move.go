// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"

	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
)

// Staying is what the move of everything of the account leaves behind: the
// projects of the teams it is in.
func (r *DataStore) Staying(ctx context.Context, account int64) ([]accountmove.Staying, error) {
	in := accountmove.Staying{Title: "Projects, with their issues"}
	db := r.conn(ctx)
	teams := teamrepo.SelectMembers(db).Select("team_id").Where("user_id = ?", account)
	err := db.Model(&projectmodel.Project{}).Where("team_id IN (?)", teams).Order("name, id").Pluck("name", &in.Names).Error
	return []accountmove.Staying{in}, err
}
