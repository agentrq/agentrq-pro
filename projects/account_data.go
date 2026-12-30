// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"encoding/json"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/projects/internal/projectdata"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

// accountData is Projects' section of an account's data export, and its part in
// importing one: where the triggers into its projects go.
func accountData(store *projectrepo.DataStore, data *projectdata.Controller) *addon.AccountData {
	bring := func(tx *gorm.DB, section addon.AccountDataImport) (addon.AccountDataResult, error) {
		rq, err := projectmapper.FromSectionToAccountDataImportEntity(section)
		if err != nil {
			return addon.AccountDataResult{}, err
		}
		ctx, r := store.In(tx)
		return data.ImportAccount(ctx, r, rq)
	}
	return &addon.AccountData{
		Version: projectmapper.AccountDataVersion,
		Export: func(ctx context.Context, accountID int64) (json.RawMessage, error) {
			d, err := data.ExportAccount(ctx, accountID)
			if err != nil {
				return nil, err
			}
			return projectmapper.FromAccountDataEntityToSection(d), nil
		},
		Check: bring,
		Write: bring,
	}
}

// exports is what writes Projects' part of a team's file, once Build has run.
var exports atomic.Pointer[projectdata.Controller]

// projectsOff is what whoever exports a team is told while Projects is off.
const projectsOff = "Projects are turned off on this server, so none are in this file. If the team has any, have them turned on again first, and export the team once more."

// teamData writes Projects' part of a team's file: nothing while the add-on is
// off, whose pages show nobody the projects either.
func teamData(ctx context.Context, teamID int64, w addon.DataFileWriter) (teamentity.TeamDataPart, error) {
	data := exports.Load()
	if data == nil {
		return teamentity.TeamDataPart{Missing: projectsOff}, nil
	}
	wrote, err := data.Export(ctx, teamID, w)
	return teamentity.TeamDataPart{Projects: wrote.Projects, Issues: wrote.Issues, People: wrote.People}, err
}
