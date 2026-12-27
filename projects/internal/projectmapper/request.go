// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"encoding/json"
	"strconv"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
)

// FromPathToProjectRefEntity is the project, or one of its parts, a path's
// team, project and part ids name, as userID; version as a DELETE's query
// sends it, 0 for none.
func FromPathToProjectRefEntity(ids []int64, userID int64, version string) projectentity.ProjectRef {
	ref := projectentity.ProjectRef{UserID: userID, TeamID: ids[0], ProjectID: ids[1], Version: FromQueryToVersionEntity(version)}
	if len(ids) > 2 {
		ref.ID = ids[2]
	}
	return ref
}

// FromQueryToVersionEntity is the version a query names, 0 for none.
func FromQueryToVersionEntity(s string) int64 {
	v, _ := strconv.ParseInt(s, 10, 64)
	return v
}

// FromStringToIDEntity is the id a request names, 0 for one that is not an id.
func FromStringToIDEntity(s string) int64 { return monoflake.IDFromBase62(s).Int64() }

// FromProjectRequestViewToCreateProjectRequestEntity is the project userID asks
// to create in teamID.
func FromProjectRequestViewToCreateProjectRequestEntity(v projectview.ProjectRequest, f projectentity.ProjectFields, userID, teamID int64) projectentity.CreateProjectRequest {
	return projectentity.CreateProjectRequest{UserID: userID, TeamID: teamID, Fields: f, IssueKey: v.IssueKey}
}

// FromProjectRequestViewToUpdateProjectRequestEntity is the change userID asks
// of the project a path's team and project ids name.
func FromProjectRequestViewToUpdateProjectRequestEntity(v projectview.ProjectRequest, f projectentity.ProjectFields, userID int64, ids []int64) projectentity.UpdateProjectRequest {
	return projectentity.UpdateProjectRequest{UserID: userID, TeamID: ids[0], ProjectID: ids[1], Version: v.Version, Fields: f}
}

// FromIssueFieldsEntityToCreateIssueRequestEntity is the issue userID asks to
// create in teamID.
func FromIssueFieldsEntityToCreateIssueRequestEntity(f projectentity.IssueFields, userID, teamID int64) projectentity.CreateIssueRequest {
	return projectentity.CreateIssueRequest{UserID: userID, TeamID: teamID, Fields: f}
}

// FromIssueRequestViewToUpdateIssueRequestEntity is the change asked of the
// issue ref names.
func FromIssueRequestViewToUpdateIssueRequestEntity(v projectview.IssueRequest, f projectentity.IssueFields, ref projectentity.IssueRef) projectentity.UpdateIssueRequest {
	return projectentity.UpdateIssueRequest{UserID: ref.UserID, TeamID: ref.TeamID, IssueID: ref.IssueID, Version: v.Version, Fields: f}
}

// FromQueryToIssueHistoryRefEntity is ref with the page of history a query asks
// for, or nil for a limit under 1 or a cursor that is not an id.
func FromQueryToIssueHistoryRefEntity(query func(string) string, ref projectentity.IssueRef) *projectentity.IssueRef {
	if l := query("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 {
			return nil
		}
		ref.Limit = n
	}
	if cur := query("cursor"); cur != "" {
		if ref.Cursor = FromStringToIDEntity(cur); ref.Cursor == 0 {
			return nil
		}
	}
	return &ref
}

// FromHTTPRequestToIssueKey is the issue key a request body asks to set; false
// for a body that is not one.
func FromHTTPRequestToIssueKey(body []byte) (string, bool) {
	var v projectview.SetIssueKeyRequest
	if json.Unmarshal(body, &v) != nil {
		return "", false
	}
	return v.IssueKey, true
}

// FromIssueKeyEntityToHTTPResponse answers a team's issue key.
func FromIssueKeyEntityToHTTPResponse(key string) []byte {
	b, _ := json.Marshal(projectview.IssueKeyResponse{IssueKey: key})
	return b
}
