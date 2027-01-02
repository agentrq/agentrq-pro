// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// MoveAccount ends what an account shared with teams, in tx, once all it has is
// another account's, and what it set up there with its own connections. It
// stays a member, with what it did there. The team log keeps its lines.
func (r *Repo) MoveAccount(tx *gorm.DB, from int64) error {
	var docs []teammodel.PanoDocShare
	if err := tx.Where("user_id = ?", from).Order("team_id, doc_id").Find(&docs).Error; err != nil {
		return err
	}
	for _, m := range ownRows() {
		if err := tx.Where("user_id = ?", from).Delete(m).Error; err != nil {
			return err
		}
	}
	for _, d := range docs {
		if err := r.deps.PanoDocUnshared(tx, d.TeamID, d.DocID); err != nil {
			return err
		}
	}
	return nil
}

// Staying is what the move of everything of the account leaves behind: the
// teams it is in, what it shared with them, and the team workspaces whose Git
// Sync pushes with its connection.
func Staying(db *gorm.DB, account int64) ([]accountmove.Staying, error) {
	teams, err := New(func(context.Context) *gorm.DB { return db }, Deps{}).AccountTeams(db.Statement.Context, account)
	if err != nil {
		return nil, err
	}
	in := accountmove.Staying{Title: "Teams"}
	for _, t := range teams {
		in.Names = append(in.Names, t.Name)
	}
	out := []accountmove.Staying{in}
	for _, l := range []struct{ title, table, things, column, name string }{
		{"Workspaces no longer shared with a team", "addon_teams_workspace_shares", "workspaces", "workspace_id", "name"},
		{"Pano docs no longer shared with a team", "addon_teams_pano_doc_shares", "pano_docs", "doc_id", "title"},
		{"Git Sync of team workspaces, which you set up", "addon_teams_workspace_git_syncs", "addon_teams_workspaces", "team_workspace_id", "name"},
	} {
		var rows []struct{ Name, TeamName string }
		if err := db.Table(l.table+" AS s").
			Joins("JOIN "+l.things+" AS w ON w.id = s."+l.column).
			Joins("JOIN addon_teams_teams AS t ON t.id = s.team_id").
			Select("w."+l.name+" AS name, t.name AS team_name").
			Where("s.user_id = ?", account).Order("t.name, w." + l.name + ", w.id").Scan(&rows).Error; err != nil {
			return nil, err
		}
		some := accountmove.Staying{Title: l.title}
		for _, row := range rows {
			some.Names = append(some.Names, row.Name+" ("+row.TeamName+")")
		}
		out = append(out, some)
	}
	return out, nil
}

// SharedApart keeps two workspaces of one name as two where the one that is
// there already is shared with a team: its people would see the tasks that
// come. This is the one place that decides it. A share of the one that moves
// ends with the move, so it keeps nothing apart. It holds while Teams is off,
// when the shares are there and only nobody sees them.
func SharedApart(tx *gorm.DB, merges []addon.WorkspaceMerge) ([]accountmove.Word, error) {
	var out []accountmove.Word
	for _, m := range merges {
		var n int64
		if err := tx.Model(&teammodel.WorkspaceShare{}).Where("workspace_id = ?", m.OtherID).Count(&n).Error; err != nil {
			return nil, err
		}
		if n > 0 {
			out = append(out, accountmove.Word{WorkspaceID: m.WorkspaceID, Says: "The one there is shared with a team, which would see your tasks."})
		}
	}
	return out, nil
}

// UsesWorkspace is whether a team, or an account's choice for one, names the
// workspace.
func UsesWorkspace(tx *gorm.DB, workspaceID int64) (bool, error) {
	for _, m := range WorkspaceRows {
		var n int64
		if err := tx.Model(freshModel(m)).Where("workspace_id = ?", workspaceID).Count(&n).Error; err != nil || n > 0 {
			return n > 0, err
		}
	}
	return false, nil
}
