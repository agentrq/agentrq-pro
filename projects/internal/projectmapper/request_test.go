// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"reflect"
	"testing"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectview"
)

func TestFromPathToProjectRefEntity(t *testing.T) {
	for version, c := range map[string]struct {
		ids  []int64
		want projectentity.ProjectRef
	}{
		"4": {[]int64{1, 2}, projectentity.ProjectRef{UserID: 9, TeamID: 1, ProjectID: 2, Version: 4}},
		"x": {[]int64{1, 2, 3}, projectentity.ProjectRef{UserID: 9, TeamID: 1, ProjectID: 2, ID: 3}},
	} {
		if got := FromPathToProjectRefEntity(c.ids, 9, version); got != c.want {
			t.Errorf("version %q: got %+v, want %+v", version, got, c.want)
		}
	}
}

func TestRequestEntitiesNameWhoAsksAndOfWhat(t *testing.T) {
	name, title := "name", "title"
	pf := projectentity.ProjectFields{Name: &name}
	f := projectentity.IssueFields{Title: &title}
	for _, c := range []struct{ got, want any }{
		{FromProjectRequestViewToCreateProjectRequestEntity(projectview.ProjectRequest{IssueKey: "ENG"}, pf, 1, 2),
			projectentity.CreateProjectRequest{UserID: 1, TeamID: 2, Fields: pf, IssueKey: "ENG"}},
		{FromProjectRequestViewToUpdateProjectRequestEntity(projectview.ProjectRequest{Version: 5}, pf, 1, []int64{2, 3}),
			projectentity.UpdateProjectRequest{UserID: 1, TeamID: 2, ProjectID: 3, Version: 5, Fields: pf}},
		{FromIssueFieldsEntityToCreateIssueRequestEntity(f, 1, 2), projectentity.CreateIssueRequest{UserID: 1, TeamID: 2, Fields: f}},
		{FromIssueRequestViewToUpdateIssueRequestEntity(projectview.IssueRequest{Version: 5}, f, projectentity.IssueRef{UserID: 1, TeamID: 2, IssueID: 3}),
			projectentity.UpdateIssueRequest{UserID: 1, TeamID: 2, IssueID: 3, Version: 5, Fields: f}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("got %+v, want %+v", c.got, c.want)
		}
	}
}

func TestFromQueryToIssueHistoryRefEntity(t *testing.T) {
	ref := projectentity.IssueRef{UserID: 1}
	for _, c := range []struct {
		limit, cursor string
		want          *projectentity.IssueRef
	}{
		{"", "", &projectentity.IssueRef{UserID: 1}},
		{"5", monoflake.ID(7).String(), &projectentity.IssueRef{UserID: 1, Limit: 5, Cursor: 7}},
		{"0", "", nil},
		{"x", "", nil},
		{"", "!!", nil},
	} {
		query := func(k string) string { return map[string]string{"limit": c.limit, "cursor": c.cursor}[k] }
		if got := FromQueryToIssueHistoryRefEntity(query, ref); !reflect.DeepEqual(got, c.want) {
			t.Errorf("limit %q cursor %q: got %+v", c.limit, c.cursor, got)
		}
	}
}

func TestIssueKeyRequestAndResponse(t *testing.T) {
	if key, ok := FromHTTPRequestToIssueKey([]byte(`{"issueKey":"ENG"}`)); !ok || key != "ENG" {
		t.Errorf("read %q, %v", key, ok)
	}
	if _, ok := FromHTTPRequestToIssueKey([]byte("{")); ok {
		t.Error("a body that is not one was read")
	}
	if got := string(FromIssueKeyEntityToHTTPResponse("ENG")); got != `{"issueKey":"ENG"}` {
		t.Errorf("answered %s", got)
	}
}
