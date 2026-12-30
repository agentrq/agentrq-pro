// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamentity

import "github.com/agentrq/agentrq/backend/audit"

// The audit trail's actions of Teams, under the names the server's own team
// code wrote, so a trail reads the same across the move. Teams writes them
// through the audit package's helpers, as core writes its own, and names
// them by the same convention (docs/agents/audit.md).
//
// Everything done to a team or for its members is team.<action>, so one
// prefix finds all of it.
const (
	AuditTeamCreate audit.Action = "team.create"
	AuditTeamRename audit.Action = "team.rename"
	AuditTeamDelete audit.Action = "team.delete"
	// AuditTeamExport is a team's file, with its members' addresses, written
	// for one of them.
	AuditTeamExport audit.Action = "team.export"
	// AuditTeamImport is a team's file brought into a team, or not.
	AuditTeamImport audit.Action = "team.import"
	// AuditTeamImportLink is what an import says somebody did becoming that of
	// the account that joined with their address.
	AuditTeamImportLink        audit.Action = "team.import.link"
	AuditTeamMemberRemove      audit.Action = "team.member.remove"
	AuditTeamLeave             audit.Action = "team.leave"
	AuditTeamInvitationCreate  audit.Action = "team.invitation.create"
	AuditTeamInvitationRevoke  audit.Action = "team.invitation.revoke"
	AuditTeamInvitationAccept  audit.Action = "team.invitation.accept"
	AuditTeamInvitationDecline audit.Action = "team.invitation.decline"
	// AuditTeamInvitationExpire is the server's: invitations past their
	// time, counted hourly.
	AuditTeamInvitationExpire audit.Action = "team.invitation.expire"
	// AuditTeamWorkspaceUpdate sets the mission and note a team workspace
	// gives the agents of the workspaces shared into it.
	AuditTeamWorkspaceUpdate audit.Action = "team.workspace.update"
	// What the team's agents get: its skills, and its Git Sync.
	AuditTeamWorkspaceSkillGive       audit.Action = "team.workspace.skill.give"
	AuditTeamWorkspaceSkillImport     audit.Action = "team.workspace.skill.import"
	AuditTeamWorkspaceSkillDelete     audit.Action = "team.workspace.skill.delete"
	AuditTeamWorkspaceSkillFileSave   audit.Action = "team.workspace.skill.file.save"
	AuditTeamWorkspaceSkillFileDelete audit.Action = "team.workspace.skill.file.delete"
	AuditWorkspaceTeamSkillUpdate     audit.Action = "workspace.team_skill.update"
	AuditTeamWorkspaceGitSyncSave     audit.Action = "team.workspace.git_sync.save"
	AuditTeamWorkspaceGitSyncDelete   audit.Action = "team.workspace.git_sync.delete"
)
