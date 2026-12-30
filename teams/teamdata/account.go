// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamdata

import (
	"context"
	"fmt"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
)

// ExportAccount is what the account's file has of its teams.
func (c *Controller) ExportAccount(ctx context.Context, accountID int64) (teamentity.AccountData, error) {
	rows, err := c.p.Reader.AccountTeams(ctx, accountID)
	if err != nil {
		return teamentity.AccountData{}, err
	}
	return teammapper.FromTeamModelsToAccountData(rows), nil
}

// CheckAccount says that the teams of an account's file are not in it, and that
// they go first: what comes before its team is left out for good.
func (c *Controller) CheckAccount(in teamentity.AccountDataImport) addon.AccountDataResult {
	var out addon.AccountDataResult
	var names []string
	for _, name := range in.Teams {
		names = append(names, fmt.Sprintf("%.60q", name))
	}
	if len(names) > 0 {
		out.Notes = []addon.DataNote{{Text: fmt.Sprintf("%s in this file only by name: %s. Each has a file of its own, with its projects: export it on the old server, in the team's settings. %s A trigger that creates issues comes in only when its team is here.",
			are(len(names)), accountdata.Names(names), teamentity.ImportOrder)}}
	}
	return out
}

func are(n int) string {
	if n == 1 {
		return "1 team is"
	}
	return fmt.Sprintf("%d teams are", n)
}

// ImportAccount keeps what the account's workspaces were called in the file, on
// r, the import's transaction.
func (c *Controller) ImportAccount(ctx context.Context, r Repository, in teamentity.AccountDataImport) (addon.AccountDataResult, error) {
	return c.CheckAccount(in), r.KeepImportedWorkspaces(ctx, teammapper.ToImportedWorkspaceModels(in))
}
