// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"context"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"

	"github.com/agentrq/agentrq-pro/teams/teamdata"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
)

// filesPerDay is how many exports of a team are made in 24 hours, and how many
// imports taken of an account. A file is imported again for what was not there
// the first time, so of several teams there are many in a day.
const filesPerDay = 50

// teamFile is a team's own file, with its projects: whoever is in the team
// exports it, and anybody imports one, where teams are made.
func teamFile(store *teamrepo.Repo, data *teamdata.Controller, gitSyncChanged func(ctx context.Context, accountID int64)) addon.DataFile {
	return addon.DataFile{
		Kind: "team", Version: teammapper.TeamDataVersion, Name: "a team's export", Where: "where you make a new team", PerDay: filesPerDay,
		MayExport: func(ctx context.Context, q addon.DataFileQuery) error { return data.MayExport(ctx, q.AccountID, q.Of) },
		Export: func(ctx context.Context, q addon.DataFileQuery, w addon.DataFileWriter) ([]addon.DataNote, error) {
			wrote, err := data.Export(ctx, q.AccountID, q.Of, w)
			if err != nil {
				return nil, err
			}
			return teammapper.FromTeamDataExportedToNotes(wrote), nil
		},
		Exported: auditExport,
		MayImport: func(_ context.Context, q addon.DataFileQuery) error {
			if q.Of != 0 {
				return addon.ErrNotFound // the file says which team it is, not the address
			}
			return nil
		},
		Check: func(tx *gorm.DB, in addon.DataFileImport) (addon.DataFileResult, error) {
			rq, err := teammapper.FromDataFileImportToEntity(in)
			if err != nil {
				return addon.DataFileResult{}, err
			}
			ctx, r := store.In(tx)
			return data.With(importTeamParts(tx)).CheckTeam(ctx, r, rq)
		},
		Write: func(tx *gorm.DB, in addon.DataFileImport) (addon.DataFileResult, error) {
			rq, err := teammapper.FromDataFileImportToEntity(in)
			if err != nil {
				return addon.DataFileResult{}, err
			}
			ctx, r := store.In(tx)
			stored, _ := in.Stored.(teamdata.StoredSkills)
			result, did, err := data.With(importTeamParts(tx)).ImportTeam(ctx, r, rq, stored)
			if err == nil {
				addon.AfterCommit(tx, func(ctx context.Context) {
					auditImported(ctx, in, did)
					gitSyncChanged(ctx, in.AccountID) // it may have new skills to push
				})
			}
			return result, err
		},
		Store: func(ctx context.Context, in addon.DataFileImport) (any, error) {
			rq, err := teammapper.FromDataFileImportToEntity(in)
			if err != nil {
				return teamdata.StoredSkills{}, err
			}
			return data.StoreSkills(ctx, store, rq)
		},
		Drop: func(_ context.Context, _ addon.DataFileQuery, stored any) {
			skills, _ := stored.(teamdata.StoredSkills)
			data.DropSkills(skills)
		},
		Imported: auditNotImported,
	}
}

// auditImported is the audit line of an import that is in, which has ids and
// counts only.
func auditImported(ctx context.Context, in addon.DataFileImport, did teamentity.TeamDataImported) {
	audit.SuccessFromContext(ctx, teamentity.AuditTeamImport).Str("team_id", monoflake.ID(did.TeamID).String()).Str("account_id", monoflake.ID(in.AccountID).String()).
		Bool("new", did.New).Str("job_id", monoflake.ID(in.JobID).String()).Str("sha256", in.SHA256).Int("projects", did.Projects).Int("issues", did.Issues).Int("matched", did.Matched).Msg("team imported")
}

// auditLinked is the audit line of what an import says somebody did becoming an
// account's, which joined with their address: who approved the import, and how
// much it is.
func auditLinked(ctx context.Context, from teammodel.ImportedMember, accountID int64) {
	audit.SuccessFromContext(ctx, teamentity.AuditTeamImportLink).Str("team_id", monoflake.ID(from.TeamID).String()).Str("account_id", monoflake.ID(accountID).String()).
		Str("imported_by", monoflake.ID(from.ImportedBy).String()).Str("job_id", monoflake.ID(from.JobID).String()).
		Int("issues", from.Issues).Int("entries", from.Entries).Int("chosen", from.Chosen).Msg("imported work linked")
}

// auditNotImported is the audit line of an approved import that is not in. Of
// one that is, auditImported has more to say.
func auditNotImported(ctx context.Context, q addon.DataFileQuery, r addon.DataFileImported) {
	if r.Err == nil {
		return
	}
	audit.FailureFromContext(ctx, teamentity.AuditTeamImport, string(r.Reason)).Str("account_id", monoflake.ID(q.AccountID).String()).
		Str("job_id", monoflake.ID(r.JobID).String()).Str("sha256", r.SHA256).Msg("team not imported")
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
		return teammapper.FromAccountDataToExportNotes(d, addon.ExportWithout(ctx)), nil
	}
}
