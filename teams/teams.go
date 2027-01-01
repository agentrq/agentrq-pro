// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teams is the Teams add-on: teams of accounts, their invitations
// and activity, the workspaces and Pano docs their members share with them,
// team workspaces with their skills and Git Sync, and team mode, which reads
// a teammate's shared tasks and memory. It is built from the add-on API
// alone; a server built with it imports it for its init.
package teams

import (
	"context"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/internal/frozen"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/teams/team"
	"github.com/agentrq/agentrq-pro/teams/teamapi"
	"github.com/agentrq/agentrq-pro/teams/teamdata"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teamgit"
	"github.com/agentrq/agentrq-pro/teams/teamlive"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamparts"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq-pro/teams/teamskill"
	"github.com/agentrq/agentrq-pro/teams/teamview"
)

// AddOn is the add-on as it registers. Its team skills' files are kept like
// the server's skills: the migration that handed them over from the
// server's own tables moved their content into this very store.
var AddOn = addon.AddOn{
	Name:      "teams",
	Block:     Block,
	Defaults:  []byte(Defaults),
	Models:    teammodel.Models(),
	Sealed:    &addon.Sealed{}, // no table holds anything sealed
	Hooks:     serverHooks(),
	Check:     check,
	Build:     build,
	Telemetry: telemetry(),
	FilesLike: "skills",

	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "license@agentrq.com",
	LicenseSubject: "Commercial License for Teams Add-on",
	// Its own key, which the config page leaves out while the server's covers it.
	LicenseField: "licenseKey",
	LicensedBy:   licensedBy,
}

func init() {
	addon.Register(AddOn)
	limit.Register(teamrepo.Teams)
	frozen.On(accountFrozen)
	// While Teams is off its shares are there, and move with a workspace.
	accountmove.Have(AddOn.Name, accountmove.Part{Apart: teamrepo.SharedApart})
}

// build makes the team code on the host, once the license covers it: the team rows' store, the
// controllers over it, their routes, and the parts the server reads.
func build(h addon.Host) (addon.Parts, error) {
	cfg, err := load(h.Config)
	if err != nil {
		return addon.Parts{}, err
	}
	if err := licensed(h, cfg.LicenseKey); err != nil {
		return addon.Parts{}, err
	}
	if err := accountid.CatchUp(context.Background(), h, moveAccountID); err != nil {
		return addon.Parts{}, err
	}
	// Teams' changes run the hooks other add-ons added to Teams' own list
	// (AddHooks).
	store := teamrepo.New(teamrepo.OnContext(h.DB), hookDeps(h.LockUser))
	live := teamlive.Live{Live: h.Live, Listening: h.Listening, AnyListening: h.AnyListening, LiveTask: h.LiveTask, Users: h.Users}
	reads := hostReads{h}
	skills := teamskill.New(teamskill.Params{
		Store:          store,
		NextID:         h.NextID,
		Rules:          h.Skills,
		Files:          h.Files,
		ImportSkills:   h.ImportSkills,
		Accounts:       h.AccountSkills,
		GitSyncChanged: h.GitSyncChanged,
		Owner:          skillOwner(h),
		OwnOn:          h.AccountSkills.On,
		Changed:        skillChanged(h, store, live),
		MaxSkills:      cfg.maxSkills,
	})
	git := teamgit.New(teamgit.Params{
		Store:           store,
		NextID:          h.NextID,
		GitTarget:       h.GitTarget,
		GitRepositories: h.GitRepositories,
		GitSyncChanged:  h.GitSyncChanged,
		Count:           h.Count,
	})
	teams := team.New(team.Params{
		Repository:              store,
		IDGen:                   nextID(h.NextID),
		Count:                   h.Count,
		Emit:                    h.Emit,
		Skills:                  skills,
		Accounts:                reads,
		Mail:                    invitationMail(h, cfg),
		BaseURL:                 h.Origin,
		MaxInvitesPerDay:        cfg.MaxInvitesPerDay,
		MaxInvitesPerUserPerDay: cfg.MaxInvitesPerUserPerDay,
		MaxTeamsPerUser:         cfg.MaxTeamsPerUser,
	})
	data := teamdata.New(teamdata.Params{Reader: store, Users: h.Users, NextID: h.NextID, Now: time.Now, SkillFiles: skills.GitFiles, Parts: teamDataParts,
		MaxTeamsPerUser: cfg.MaxTeamsPerUser, CheckSkill: skills.CheckTeamSkill, StoreSkill: skills.StoreTeamSkill, DropFiles: skills.PurgeTeamSkillBlobs, MaxSkills: skills.MaxSkills})
	view := teamview.New(teamview.Params{Teams: teams, Tasks: reads, Reads: reads, Repository: store, Users: h.Users, Count: h.Count})

	parts := teamparts.Parts(store, h.Users)
	parts.WorkspaceSkills = teamparts.WorkspaceSkills(func() teamparts.TeamSkills { return skills })
	parts.GitSync = teamparts.GitSync(store, skills.GitFiles, gitSyncPushed(h))
	parts.AccountData = accountData(store, data)
	parts.DataFiles = []addon.DataFile{teamFile(store, data, h.GitSyncChanged)}
	parts.ExportNotes = exportNotes(data)
	parts.Routes = teamapi.Routes(teamapi.Params{
		Teams: teams, View: view, Skills: skills, Git: git,
		// A member is an account here, as is the owner of what is shared with a
		// team: the two are joined, and the server asks by a workspace's owner.
		UserID:       h.AccountID,
		Request:      h.Request,
		Audit:        h.Audit,
		AuditRefused: h.AuditRefused,
		SendFile:     h.SendFile,
	})
	accountmove.Have("teams", accountmove.Part{Stays: store.Staying, Uses: teamrepo.UsesWorkspace, Apart: teamrepo.SharedApart})
	w := &worker{h: h, store: store, teams: teams, live: live, sweep: invitationSweep, now: time.Now}
	parts.Start = w.start
	parts.Stop = w.stop
	built.Store(true)
	return parts, nil
}

// invitationMail sends invitations through the host's mail; nil when
// invitations go by link, or the server sends no email, and the inviter is
// then given the link to send.
func invitationMail(h addon.Host, cfg Config) func(ctx context.Context, to, subject, body string) error {
	if !cfg.EmailInvites || h.MailOn == nil || !h.MailOn() {
		return nil
	}
	return h.Mail
}

// telemetry are the team actions Teams counts, under the names the server's
// own team actions had: a team workspace's push under its outcome.
func telemetry() []addon.TelemetryAction {
	out := make([]addon.TelemetryAction, len(teamentity.Telemetry))
	for i, name := range teamentity.Telemetry {
		out[i] = addon.TelemetryAction{Name: name}
		if name == teamentity.CountTeamGitSyncPush {
			out[i].Outcomes = []string{addon.GitPushSuccess, addon.GitPushFailed}
		}
	}
	return out
}
