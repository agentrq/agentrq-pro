// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teammapper turns a team route's request into the entity its
// controller takes, and the controller's entities into the rows of its
// repository and back.
package teammapper

import (
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

// FromQueryToTeamTasksRequestEntity is the page of a team's tasks the query
// asks for: 10 tasks unless it says, and never more than 50, as for the
// account's own list. It is false when ?member= names no one.
func FromQueryToTeamTasksRequestEntity(c fiber.Ctx, userID, teamID int64) (teamentity.ListTeamTasksRequest, bool) {
	rq := teamentity.ListTeamTasksRequest{UserID: userID, TeamID: teamID, Workspace: c.Query("workspace")}
	if s := c.Query("status"); s != "" {
		rq.Status = strings.Split(s, ",")
	}
	if m := c.Query("member"); m != "" {
		if rq.Member = monoflake.IDFromBase62(m).Int64(); rq.Member == 0 {
			return teamentity.ListTeamTasksRequest{}, false
		}
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 {
		limit = 10
	}
	offset, _ := strconv.Atoi(c.Query("offset"))
	rq.Limit, rq.Offset = min(limit, 50), max(offset, 0)
	return rq, true
}

// FromQueryToTeamStatsRequestEntity is the analytics the query asks for: of
// the last 7 days unless it says.
func FromQueryToTeamStatsRequestEntity(c fiber.Ctx, userID, teamID int64) teamentity.GetTeamStatsRequest {
	from, _ := strconv.ParseInt(c.Query("from"), 10, 64)
	to, _ := strconv.ParseInt(c.Query("to"), 10, 64)
	return teamentity.GetTeamStatsRequest{
		UserID: userID, TeamID: teamID, From: from, To: to,
		// Copied: the request's buffer is reused once it ends, and the host
		// may keep what it is given.
		Workspace: strings.Clone(c.Query("workspace")), Range: strings.Clone(c.Query("range", "7d")),
	}
}

// FromQueryToTeamActivitiesRequestEntity is the page of a team's activity:
// ?limit= of them, older than the activity ?before= names. It is false when
// ?before= names none.
func FromQueryToTeamActivitiesRequestEntity(c fiber.Ctx, userID, teamID int64) (teamentity.ListTeamActivitiesRequest, bool) {
	rq := teamentity.ListTeamActivitiesRequest{UserID: userID, TeamID: teamID}
	rq.Limit, _ = strconv.Atoi(c.Query("limit"))
	if b := c.Query("before"); b != "" {
		if rq.Before = monoflake.IDFromBase62(b).Int64(); rq.Before == 0 {
			return teamentity.ListTeamActivitiesRequest{}, false
		}
	}
	return rq, true
}

// FromViewToCloneTeamTaskRequestEntity is a teammate's task to clone into the
// workspace the body names. It is false when the body names none.
func FromViewToCloneTeamTaskRequestEntity(userID, teamID, taskID int64, workspaceID, assignee string) (teamentity.CloneTeamTaskRequest, bool) {
	ws := monoflake.IDFromBase62(workspaceID).Int64()
	if ws == 0 {
		return teamentity.CloneTeamTaskRequest{}, false
	}
	return teamentity.CloneTeamTaskRequest{UserID: userID, TeamID: teamID, TaskID: taskID, WorkspaceID: ws, Assignee: assignee}, true
}
