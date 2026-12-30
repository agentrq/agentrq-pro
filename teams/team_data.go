// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"
	"net/http"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"

	"github.com/agentrq/agentrq-pro/teams/teamdata"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
)

// filesPerDay is how many exports of a team are made in 24 hours, and how many
// imports taken.
const filesPerDay = 10

// errNoImport refuses every import: this server only writes such files yet.
var errNoImport = &addon.Refusal{Status: http.StatusNotImplemented, Message: "This server cannot import a team yet."}

// teamFile is a team's own file, with its projects: whoever is in the team
// exports it.
func teamFile(data *teamdata.Controller) addon.DataFile {
	noImport := func(*gorm.DB, addon.DataFileImport) (addon.DataFileResult, error) {
		return addon.DataFileResult{}, errNoImport
	}
	return addon.DataFile{
		Kind: "team", Version: teammapper.TeamDataVersion, Name: "a team's export", Where: "in the settings of a team", PerDay: filesPerDay,
		MayExport: func(ctx context.Context, q addon.DataFileQuery) error { return data.MayExport(ctx, q.AccountID, q.Of) },
		Export: func(ctx context.Context, q addon.DataFileQuery, w addon.DataFileWriter) ([]addon.DataNote, error) {
			wrote, err := data.Export(ctx, q.AccountID, q.Of, w)
			if err != nil {
				return nil, err
			}
			return teammapper.FromTeamDataExportedToNotes(wrote), nil
		},
		Exported:  auditExport,
		MayImport: func(context.Context, addon.DataFileQuery) error { return errNoImport },
		Check:     noImport,
		Write:     noImport,
	}
}

// auditExport is the audit line of an export, which has ids and counts only.
func auditExport(ctx context.Context, q addon.DataFileQuery, r addon.DataFileExported) {
	team, account := monoflake.ID(q.Of).String(), monoflake.ID(q.AccountID).String()
	if r.Err != nil {
		audit.FailureFromContext(ctx, teamentity.AuditTeamExport, teammapper.ExportFailure(r.Err)).Str("team_id", team).Str("account_id", account).Msg("team not exported")
		return
	}
	audit.SuccessFromContext(ctx, teamentity.AuditTeamExport).Str("team_id", team).Str("account_id", account).Str("sha256", r.SHA256).
		Int("projects", r.Records["projects"]).Int("issues", r.Records["issues"]).Int("addresses", r.Records["members"]).Msg("team exported")
}

// exportNotes say before an account's export which teams have a file of their
// own.
func exportNotes(data *teamdata.Controller) func(ctx context.Context, accountID, personID int64) ([]addon.DataNote, error) {
	return func(ctx context.Context, accountID, _ int64) ([]addon.DataNote, error) {
		d, err := data.ExportAccount(ctx, accountID)
		if err != nil {
			return nil, err
		}
		return teammapper.FromAccountDataToExportNotes(d), nil
	}
}
