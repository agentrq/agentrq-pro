// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"encoding/json"
	"slices"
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

// bringer is what writes Projects' part of a team's file, and brings it in.
type bringer struct {
	data  *projectdata.Controller
	store *projectrepo.DataStore
}

// brings is the bringer, once Build has run.
var brings atomic.Pointer[bringer]

// projectsOff is what whoever exports a team is told while Projects is off.
const projectsOff = "Projects are turned off on this server, so none are in this file. If the team has any, have them turned on again first, and export the team once more."

// projectsKept is what they are told while the server's admin lets no project
// into a file.
const projectsKept = "The admin of this server has switched off exports of projects, so the team's projects and issues are not in this file."

// teamData writes Projects' part of a team's file: nothing while the add-on is
// off, whose pages show nobody the projects either.
func teamData(ctx context.Context, teamID int64, w addon.DataFileWriter) (teamentity.TeamDataPart, error) {
	if slices.Contains(addon.ExportWithout(ctx), "projects") {
		return teamentity.TeamDataPart{Missing: projectsKept}, nil
	}
	b := brings.Load()
	if b == nil {
		return teamentity.TeamDataPart{Missing: projectsOff}, nil
	}
	wrote, err := b.data.Export(ctx, teamID, w)
	return teamentity.TeamDataPart{Projects: wrote.Projects, Issues: wrote.Issues, People: wrote.People}, err
}

// projectsNotImported is what whoever imports a team is told while Projects is
// off.
const projectsNotImported = "Projects are turned off on this server, so none of the file come in. Have them turned on, and import the file again: what is missing comes in then."

// importTeamData brings Projects' part of a team's file in, or says what of it
// would come in.
func importTeamData(tx *gorm.DB, in teamentity.TeamDataPartImport, write bool) (teamentity.TeamDataPartImported, error) {
	b := brings.Load()
	if b == nil {
		return teamentity.TeamDataPartImported{Result: addon.DataFileResult{Notes: []addon.DataNote{{Text: projectsNotImported}}}}, nil
	}
	rq, err := projectmapper.FromTeamDataPartImportToEntity(in)
	if err != nil {
		return teamentity.TeamDataPartImported{}, err
	}
	ctx, r := b.store.In(tx)
	result, did, err := b.data.Import(ctx, r, rq, write)
	return projectmapper.FromTeamDataImportedToPart(result, did), err
}
