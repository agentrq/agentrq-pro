// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package team

import (
	"testing"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/audit"
)

func TestAudit_TeamRenameAndTexts(t *testing.T) {
	each(t, func(f *fixture) {
		carolID := monoflake.ID(carol).String()
		f.ctx = auditCtx(audit.ActorUser, audit.RequestSourceAPI, carolID)
		f.db.Create(&workspaceRow{ID: 700, UserID: alice, Name: "api"})
		must(f.c.ShareWorkspace(f.ctx, f.ch(alice), 700, teamentity.SharedParts{Tasks: true, TeamMission: true}))
		var tw teammodel.TeamWorkspace
		f.db.Where("team_id = ?", f.team).First(&tw)
		l := auditCapture(t)

		if _, err := f.c.RenameTeam(f.ctx, f.ch(carol), "platform"); err != nil {
			t.Fatal(err)
		}
		l.only(t, teamentity.AuditTeamRename, auditBy(audit.ActorUser, audit.RequestSourceAPI, carolID, map[string]any{
			"team_id": monoflake.ID(f.team).String(), "name": nil,
		}))

		if _, err := f.c.SetTeamWorkspaceTexts(f.ctx, f.ch(carol), teamentity.SetTeamWorkspaceTexts{TeamWorkspaceID: tw.ID, Mission: "Ship."}); err != nil {
			t.Fatal(err)
		}
		l.only(t, teamentity.AuditTeamWorkspaceUpdate, auditBy(audit.ActorUser, audit.RequestSourceAPI, carolID, map[string]any{
			"team_id": monoflake.ID(f.team).String(), "team_workspace_id": monoflake.ID(tw.ID).String(), "mission": nil,
		}))
	})
}

// An answer to an invitation names the team, whichever way it was answered.
func TestAudit_InvitationAnswersNameTheTeam(t *testing.T) {
	each(t, func(f *fixture) {
		daveID := monoflake.ID(dave).String()
		team := monoflake.ID(f.team).String()

		byLink := must(f.c.CreateInvitation(f.ctx, f.ch(alice), "dave@example.com"))
		l := auditCapture(t)
		f.ctx = auditCtx(audit.ActorUser, audit.RequestSourceAPI, daveID)
		if _, err := f.c.AcceptInvitation(f.ctx, dave, token(byLink.Link)); err != nil {
			t.Fatal(err)
		}
		l.only(t, teamentity.AuditTeamInvitationAccept, auditBy(audit.ActorUser, audit.RequestSourceAPI, daveID, map[string]any{
			"team_id": team, "invitation_id": monoflake.ID(byLink.Invitation.ID).String(),
		}))

		if err := f.c.LeaveTeam(f.ctx, f.ch(dave)); err != nil {
			t.Fatal(err)
		}
		declined := must(f.c.CreateInvitation(f.ctx, f.ch(alice), "dave@example.com"))
		l.buf.Reset()
		if err := f.c.DeclineInvitation(f.ctx, dave, declined.Invitation.ID); err != nil {
			t.Fatal(err)
		}
		l.only(t, teamentity.AuditTeamInvitationDecline, auditBy(audit.ActorUser, audit.RequestSourceAPI, daveID, map[string]any{
			"team_id": team, "invitation_id": monoflake.ID(declined.Invitation.ID).String(),
		}))

		byID := must(f.c.CreateInvitation(f.ctx, f.ch(alice), "dave@example.com"))
		l.buf.Reset()
		if _, err := f.c.AcceptInvitationByID(f.ctx, dave, byID.Invitation.ID); err != nil {
			t.Fatal(err)
		}
		l.only(t, teamentity.AuditTeamInvitationAccept, auditBy(audit.ActorUser, audit.RequestSourceAPI, daveID, map[string]any{
			"team_id": team, "invitation_id": monoflake.ID(byID.Invitation.ID).String(),
		}))
	})
}

// Whom an imported file names is in the team's invitations until they join, and
// on the invitation for the owner of the address alone. That they join names
// the import in the log.
func TestInvitingSomebodyAFileNames(t *testing.T) {
	each(t, func(f *fixture) {
		if err := f.repo.SaveImportedMembers(f.ctx, []teammodel.ImportedMember{
			{ID: 900, TeamID: f.team, FileID: 70, Name: "Dave, there", Email: "dave@example.com", MatchedUserID: dave, ImportedBy: alice, JobID: 77, Issues: 2, CreatedAt: t0},
			{ID: 901, TeamID: f.team, FileID: 71, Name: "Zoe", Email: "zoe@else.io", ImportedBy: alice, JobID: 77, CreatedAt: t0},
		}); err != nil {
			t.Fatal(err)
		}
		want := teamentity.ImportedMember{ID: 900, Name: "Dave, there", Email: "dave@example.com", Work: teamentity.ImportedWork{Issues: 2}, JobID: 77, MatchedUserID: dave}
		if got := must(f.c.ListTeamInvitations(f.ctx, alice, f.team)).Imported; len(got) != 2 || got[0] != want || got[1].Name != "Zoe" {
			t.Errorf("the team lists %+v", got)
		}
		rs := must(f.c.CreateInvitation(f.ctx, f.ch(alice), " Dave@Example.com"))
		if rs.Imported != want {
			t.Errorf("inviting him says %+v", rs.Imported)
		}
		if got := must(f.c.ListMyInvitations(f.ctx, dave)); len(got) != 1 || got[0].Imported != want {
			t.Errorf("his invitations are %+v", got)
		}
		if got := must(f.c.PreviewInvitation(f.ctx, dave, token(rs.Link))); got.Imported != want {
			t.Errorf("his invitation says %+v", got.Imported)
		}
		if got := must(f.c.PreviewInvitation(f.ctx, eve, token(rs.Link))); got.Imported != (teamentity.ImportedMember{}) {
			t.Errorf("to somebody else his invitation says %+v", got.Imported)
		}
		l := auditCapture(t)
		f.ctx = auditCtx(audit.ActorUser, audit.RequestSourceAPI, monoflake.ID(dave).String())
		if _, err := f.c.AcceptInvitation(f.ctx, dave, token(rs.Link)); err != nil {
			t.Fatal(err)
		}
		l.only(t, teamentity.AuditTeamInvitationAccept, auditBy(audit.ActorUser, audit.RequestSourceAPI, monoflake.ID(dave).String(), map[string]any{
			"team_id": monoflake.ID(f.team).String(), "invitation_id": monoflake.ID(rs.Invitation.ID).String(), "job_id": monoflake.ID(77).String(),
		}))
		if got := must(f.c.ListTeamInvitations(f.ctx, alice, f.team)).Imported; len(got) != 1 || got[0].Name != "Zoe" {
			t.Errorf("once he joined, the team lists %+v", got)
		}
	})
}
