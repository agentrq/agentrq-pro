// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamapi

import (
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq/backend/audit"
)

// registerTeamRoutes adds teams, their members, invitations and activity,
// the account's own invitations, and the sharing of a workspace or a Pano
// doc with a team.
// Every change sends the team's version it was made from: in its body, or
// as ?version= on a DELETE.
func (h *handler) registerTeamRoutes(router fiber.Router) {
	r := router.Group("/teams")
	r.Get("", h.listTeams()).Name("team:list")
	r.Post("", h.createTeam()).Name("team:create")
	r.Get("/:teamId", h.getTeam()).Name("team:read")
	r.Patch("/:teamId", h.renameTeam()).Name("team:update")
	r.Delete("/:teamId", h.deleteTeam()).Name("team:delete")
	r.Get("/:teamId/members", h.listTeamMembers()).Name("team_member:list")
	r.Delete("/:teamId/members/:userId", h.removeTeamMember()).Name("team_member:delete")
	r.Post("/:teamId/leave", h.leaveTeam()).Name("team:leave")
	r.Get("/:teamId/invitations", h.listTeamInvitations()).Name("team_invitation:list")
	r.Post("/:teamId/invitations", h.createTeamInvitation()).Name("team_invitation:create")
	r.Delete("/:teamId/invitations/:invitationId", h.revokeTeamInvitation()).Name("team_invitation:delete")
	r.Get("/:teamId/activities", h.listTeamActivities()).Name("team_activity:list")

	i := router.Group("/invitations")
	i.Get("", h.listMyInvitations()).Name("invitation:list")
	i.Post("/preview", h.previewInvitation()).Name("invitation:preview")
	i.Post("/accept", h.acceptInvitation()).Name("invitation:accept")
	i.Post("/:invitationId/accept", h.acceptInvitationByID()).Name("invitation:accept")
	i.Post("/:invitationId/decline", h.declineInvitation()).Name("invitation:decline")

	router.Get("/workspaces/:id/shares", h.listWorkspaceShares()).Name("workspace_share:list")
	router.Put("/workspaces/:id/shares/:teamId", h.shareWorkspace()).Name("workspace_share:update")
	router.Delete("/workspaces/:id/shares/:teamId", h.unshareWorkspace()).Name("workspace_share:delete")
	router.Get("/teams/:teamId/team-workspaces/:teamWorkspaceId", h.getTeamWorkspace()).Name("team_workspace:read")
	router.Put("/teams/:teamId/team-workspaces/:teamWorkspaceId", h.setTeamWorkspace()).Name("team_workspace:update")
	router.Get("/pano/:id/shares", h.listPanoDocShares()).Name("pano_share:list")
	router.Put("/pano/:id/shares/:teamId", h.sharePanoDoc()).Name("pano_share:update")
	router.Delete("/pano/:id/shares/:teamId", h.unsharePanoDoc()).Name("pano_share:delete")
}

// pathIDs reads the named base62 ids from the path; false when one is not an
// id.
func pathIDs(c fiber.Ctx, names ...string) ([]int64, bool) {
	ids := make([]int64, len(names))
	for i, name := range names {
		if ids[i] = monoflake.IDFromBase62(c.Params(name)).Int64(); ids[i] == 0 {
			return nil, false
		}
	}
	return ids, true
}

// teamRoute answers a request on the ids in its path, with fn's body or
// error. A path id that is not one answers 400.
func teamRoute(names []string, fn func(c fiber.Ctx, ids []int64) ([]byte, error)) fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, names...)
		if !ok {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		b, err := fn(c, ids)
		if err == errBadRequest {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		if err != nil {
			return teamError(c, err)
		}
		if b == nil {
			return c.SendStatus(fiber.StatusNoContent)
		}
		c.Set(_headerContentType, _mimeJSON)
		return c.Send(b)
	}
}

// auditedTeamRoute is teamRoute, auditing a when fn succeeds, with the
// path's ids under fields, one for each of names in order.
func (h *handler) auditedTeamRoute(a audit.Action, names, fields []string, fn func(c fiber.Ctx, ids []int64) ([]byte, error)) fiber.Handler {
	return teamRoute(names, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		b, err := fn(c, ids)
		if err == nil {
			e := h.p.Audit(c, a)
			for i, field := range fields {
				e = e.Str(field, c.Params(names[i]))
			}
			e.Msg("team access changed")
		}
		h.auditTeamRefusal(c, a, err)
		return b, err
	})
}

// auditTeamRefusal writes the audit line of a change to who can reach a team
// that was refused: a non-member probing a team answers 404 like any id that
// is not there, and the trail keeps it. A server error is no refusal, and a
// malformed request reaches no team.
func (h *handler) auditTeamRefusal(c fiber.Ctx, a audit.Action, err error) {
	if err == nil || err == errBadRequest {
		return
	}
	_, status := teamErrorBody(err)
	reason, refused := teamRefusalReasons[status]
	if !refused {
		return
	}
	e := h.p.AuditRefused(c, a, reason)
	if id := c.Params("teamId"); id != "" {
		e = e.Str("team_id", id)
	}
	e.Msg("team access change refused")
}

// teamRefusalReasons are the reason codes of the statuses a team route
// refuses with.
var teamRefusalReasons = map[int]string{
	fiber.StatusBadRequest:      "invalid",
	fiber.StatusForbidden:       "forbidden",
	fiber.StatusNotFound:        "not_found",
	fiber.StatusConflict:        "conflict",
	fiber.StatusGone:            "gone",
	fiber.StatusTooManyRequests: "rate_limited",
	fiber.StatusPaymentRequired: "limit_reached",
}

// body reads the request's JSON body into v; errBadRequest when it is not
// JSON.
func body(c fiber.Ctx, v any) error {
	if !FromHTTPRequestToTeamRequestView(c.Body(), v) {
		return errBadRequest
	}
	return nil
}

// change is the team change a request makes from the version it sends,
// which a team's versions start at 1; errBadRequest when it sends none.
func (h *handler) change(c fiber.Ctx, teamID, version int64) (teamentity.TeamChange, error) {
	if version < 1 {
		return teamentity.TeamChange{}, errBadRequest
	}
	return teamentity.TeamChange{UserID: h.account(c), TeamID: teamID, Version: version}, nil
}

// bodyChange is change from the version in the JSON body.
func (h *handler) bodyChange(c fiber.Ctx, teamID int64) (teamentity.TeamChange, error) {
	var rq TeamVersionRequest
	if err := body(c, &rq); err != nil {
		return teamentity.TeamChange{}, err
	}
	return h.change(c, teamID, rq.Version)
}

// queryChange is change from ?version=, as a DELETE sends it.
func (h *handler) queryChange(c fiber.Ctx, teamID int64) (teamentity.TeamChange, error) {
	v, _ := strconv.ParseInt(c.Query("version"), 10, 64)
	return h.change(c, teamID, v)
}

var (
	teamPathNone         = []string{}
	teamPathTeam         = []string{"teamId"}
	teamPathMember       = []string{"teamId", "userId"}
	teamPathInvitation   = []string{"teamId", "invitationId"}
	teamPathMyInvitation = []string{"invitationId"}
	teamPathShare        = []string{"id", "teamId"}
	teamPathWorkspace    = []string{"id"}
	teamPathTeamWS       = []string{"teamId", "teamWorkspaceId"}
)

// The audit fields a path's ids are written under, in the path's order.
var (
	auditTeam       = []string{"team_id"}
	auditMember     = []string{"team_id", "target_user_id"}
	auditInvitation = []string{"team_id", "invitation_id"}
)

func (h *handler) listTeams() fiber.Handler {
	return teamRoute(teamPathNone, func(c fiber.Ctx, _ []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		teams, err := h.p.Teams.ListTeams(ctx, h.account(c))
		return FromTeamEntitiesToHTTPResponse(teams), err
	})
}

func (h *handler) createTeam() fiber.Handler {
	return func(c fiber.Ctx) error {
		var rq TeamNameRequest
		if body(c, &rq) != nil {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ctx, cancel := h.request(c)
		defer cancel()
		team, err := h.p.Teams.CreateTeam(ctx, h.account(c), rq.Name)
		if err != nil {
			return teamError(c, err)
		}
		h.p.Audit(c, teamentity.AuditTeamCreate).Str("team_id", monoflake.ID(team.ID).String()).Msg("team access changed")
		c.Set(_headerContentType, _mimeJSON)
		return c.Status(fiber.StatusCreated).Send(FromTeamEntityToHTTPResponse(team))
	}
}

func (h *handler) getTeam() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		team, err := h.p.Teams.GetTeam(ctx, h.account(c), ids[0])
		return FromTeamEntityToHTTPResponse(team), err
	})
}

func (h *handler) renameTeam() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		var rq TeamNameRequest
		if err := body(c, &rq); err != nil {
			return nil, err
		}
		ch, err := h.change(c, ids[0], rq.Version)
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		team, err := h.p.Teams.RenameTeam(ctx, ch, rq.Name)
		return FromTeamEntityToHTTPResponse(team), err
	})
}

func (h *handler) deleteTeam() fiber.Handler {
	return h.auditedTeamRoute(teamentity.AuditTeamDelete, teamPathTeam, auditTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ch, err := h.queryChange(c, ids[0])
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		return nil, h.p.Teams.DeleteTeam(ctx, ch)
	})
}

func (h *handler) listTeamMembers() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		members, err := h.p.Teams.ListMembers(ctx, h.account(c), ids[0])
		return FromTeamMembersEntityToHTTPResponse(members, h.account(c), h.elsewhere(c)), err
	})
}

// removeTeamMember answers the team's version, or no content when the
// caller removed themself: they no longer see the team.
func (h *handler) removeTeamMember() fiber.Handler {
	return h.auditedTeamRoute(teamentity.AuditTeamMemberRemove, teamPathMember, auditMember, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ch, err := h.queryChange(c, ids[0])
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		v, err := h.p.Teams.RemoveMember(ctx, ch, ids[1])
		if err != nil || ids[1] == ch.UserID {
			return nil, err
		}
		return FromTeamVersionToHTTPResponse(v), nil
	})
}

func (h *handler) leaveTeam() fiber.Handler {
	return h.auditedTeamRoute(teamentity.AuditTeamLeave, teamPathTeam, auditTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ch, err := h.bodyChange(c, ids[0])
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		return nil, h.p.Teams.LeaveTeam(ctx, ch)
	})
}

func (h *handler) listTeamInvitations() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		invs, err := h.p.Teams.ListTeamInvitations(ctx, h.account(c), ids[0])
		return FromTeamInvitationsEntityToHTTPResponse(invs), err
	})
}

// _acceptElsewhere refuses accepting an invitation from another account.
const _acceptElsewhere = "switch to your own account to accept this invitation"

// createTeamInvitation answers 201 with the invitation, whether or not the
// address has an account.
func (h *handler) createTeamInvitation() fiber.Handler {
	return func(c fiber.Ctx) error {
		ids, ok := pathIDs(c, teamPathTeam...)
		var rq CreateTeamInvitationRequest
		if !ok || body(c, &rq) != nil {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		ch, err := h.change(c, ids[0], rq.Version)
		if err != nil {
			return c.Status(fiber.StatusBadRequest).Send(_invalidPayload)
		}
		// An invitation admits an account for as long as it stays in the team.
		if err := h.ownAccount(c, "only somebody working in their own account can invite people"); err != nil {
			h.auditTeamRefusal(c, teamentity.AuditTeamInvitationCreate, err)
			return teamError(c, err)
		}
		ctx, cancel := h.request(c)
		defer cancel()
		rs, err := h.p.Teams.CreateInvitation(ctx, ch, rq.Email)
		if err != nil {
			return teamError(c, err)
		}
		h.p.Audit(c, teamentity.AuditTeamInvitationCreate).Str("team_id", c.Params("teamId")).
			Str("invitation_id", monoflake.ID(rs.Invitation.ID).String()).Msg("team access changed")
		c.Set(_headerContentType, _mimeJSON)
		return c.Status(fiber.StatusCreated).Send(FromCreateTeamInvitationEntityToHTTPResponse(rs))
	}
}

func (h *handler) revokeTeamInvitation() fiber.Handler {
	return h.auditedTeamRoute(teamentity.AuditTeamInvitationRevoke, teamPathInvitation, auditInvitation, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ch, err := h.queryChange(c, ids[0])
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		v, err := h.p.Teams.RevokeInvitation(ctx, ch, ids[1])
		return FromTeamVersionToHTTPResponse(v), err
	})
}

// listTeamActivities pages the team's activity: ?limit= of them, older than
// the activity ?before= names.
func (h *handler) listTeamActivities() fiber.Handler {
	return teamRoute(teamPathTeam, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		rq, ok := teammapper.FromQueryToTeamActivitiesRequestEntity(c, h.account(c), ids[0])
		if !ok {
			return nil, errBadRequest
		}
		ctx, cancel := h.request(c)
		defer cancel()
		as, err := h.p.Teams.ListActivities(ctx, rq)
		return FromTeamActivitiesEntityToHTTPResponse(as), err
	})
}

func (h *handler) listMyInvitations() fiber.Handler {
	return teamRoute(teamPathNone, func(c fiber.Ctx, _ []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		invs, err := h.p.Teams.ListMyInvitations(ctx, h.person(c))
		return FromTeamInvitationEntitiesToHTTPResponse(invs), err
	})
}

func (h *handler) previewInvitation() fiber.Handler {
	return teamRoute(teamPathNone, func(c fiber.Ctx, _ []int64) ([]byte, error) {
		var rq TeamInvitationTokenRequest
		if err := body(c, &rq); err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		p, err := h.p.Teams.PreviewInvitation(ctx, h.person(c), rq.Token)
		return FromTeamInvitationPreviewEntityToHTTPResponse(p), err
	})
}

func (h *handler) acceptInvitation() fiber.Handler {
	return teamRoute(teamPathNone, func(c fiber.Ctx, _ []int64) ([]byte, error) {
		var rq TeamInvitationTokenRequest
		if err := body(c, &rq); err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		// Accepted elsewhere, the team would not be on the page they see.
		if err := h.ownAccount(c, _acceptElsewhere); err != nil {
			h.auditTeamRefusal(c, teamentity.AuditTeamInvitationAccept, err)
			return nil, err
		}
		team, err := h.p.Teams.AcceptInvitation(ctx, h.person(c), rq.Token)
		h.auditTeamRefusal(c, teamentity.AuditTeamInvitationAccept, err)
		return FromTeamEntityToHTTPResponse(team), err
	})
}

func (h *handler) acceptInvitationByID() fiber.Handler {
	// Its success line is the team controller's, which knows the team.
	return teamRoute(teamPathMyInvitation, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		if err := h.ownAccount(c, _acceptElsewhere); err != nil {
			h.auditTeamRefusal(c, teamentity.AuditTeamInvitationAccept, err)
			return nil, err
		}
		team, err := h.p.Teams.AcceptInvitationByID(ctx, h.person(c), ids[0])
		h.auditTeamRefusal(c, teamentity.AuditTeamInvitationAccept, err)
		return FromTeamEntityToHTTPResponse(team), err
	})
}

func (h *handler) declineInvitation() fiber.Handler {
	// Its success line is the team controller's, which knows the team.
	return teamRoute(teamPathMyInvitation, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		err := h.p.Teams.DeclineInvitation(ctx, h.person(c), ids[0])
		h.auditTeamRefusal(c, teamentity.AuditTeamInvitationDecline, err)
		return nil, err
	})
}

func (h *handler) listWorkspaceShares() fiber.Handler {
	return teamRoute(teamPathWorkspace, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		shares, err := h.p.Teams.ListShares(ctx, h.account(c), ids[0])
		return FromWorkspaceShareEntitiesToHTTPResponse(shares), err
	})
}

func (h *handler) shareWorkspace() fiber.Handler {
	return teamRoute(teamPathShare, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		var rq ShareWorkspaceRequest
		if err := body(c, &rq); err != nil {
			return nil, err
		}
		ch, err := h.change(c, ids[1], rq.Version)
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		s, err := h.p.Teams.ShareWorkspace(ctx, ch, ids[0], FromShareWorkspaceRequestViewToSharedPartsEntity(rq))
		return FromWorkspaceShareEntityToHTTPResponse(s), err
	})
}

func (h *handler) getTeamWorkspace() fiber.Handler {
	return teamRoute(teamPathTeamWS, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		tw, err := h.p.Teams.GetTeamWorkspaceTexts(ctx, h.account(c), ids[0], ids[1])
		return FromTeamWorkspaceTextsEntityToHTTPResponse(tw), err
	})
}

func (h *handler) setTeamWorkspace() fiber.Handler {
	return teamRoute(teamPathTeamWS, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		var rq SetTeamWorkspaceRequest
		if err := body(c, &rq); err != nil {
			return nil, err
		}
		ch, err := h.change(c, ids[0], rq.Version)
		if err != nil {
			return nil, err
		}
		set, ok := FromSetTeamWorkspaceRequestViewToEntity(ids[1], rq)
		if !ok {
			return nil, errBadRequest
		}
		ctx, cancel := h.request(c)
		defer cancel()
		tw, err := h.p.Teams.SetTeamWorkspaceTexts(ctx, ch, set)
		return FromTeamWorkspaceTextsEntityToHTTPResponse(tw), err
	})
}

func (h *handler) unshareWorkspace() fiber.Handler {
	return teamRoute(teamPathShare, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ch, err := h.queryChange(c, ids[1])
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		v, err := h.p.Teams.UnshareWorkspace(ctx, ch, ids[0])
		return FromTeamVersionToHTTPResponse(v), err
	})
}

func (h *handler) listPanoDocShares() fiber.Handler {
	return teamRoute(teamPathWorkspace, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ctx, cancel := h.request(c)
		defer cancel()
		shares, err := h.p.Teams.ListPanoShares(ctx, h.account(c), ids[0])
		return FromPanoDocShareEntitiesToHTTPResponse(shares), err
	})
}

func (h *handler) sharePanoDoc() fiber.Handler {
	return teamRoute(teamPathShare, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ch, err := h.bodyChange(c, ids[1])
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		s, err := h.p.Teams.SharePanoDoc(ctx, ch, ids[0])
		return FromPanoDocShareEntityToHTTPResponse(s), err
	})
}

func (h *handler) unsharePanoDoc() fiber.Handler {
	return teamRoute(teamPathShare, func(c fiber.Ctx, ids []int64) ([]byte, error) {
		ch, err := h.queryChange(c, ids[1])
		if err != nil {
			return nil, err
		}
		ctx, cancel := h.request(c)
		defer cancel()
		v, err := h.p.Teams.UnsharePanoDoc(ctx, ch, ids[0])
		return FromTeamVersionToHTTPResponse(v), err
	})
}
