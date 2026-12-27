// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teammapper

import (
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

// asked runs read on the request of a GET of target.
func asked(t *testing.T, target string, read func(c fiber.Ctx)) {
	t.Helper()
	app := fiber.New()
	app.Get("/", func(c fiber.Ctx) error {
		read(c)
		return nil
	})
	if _, err := app.Test(httptest.NewRequest("GET", target, nil)); err != nil {
		t.Fatal(err)
	}
}

func TestTeamTasksRequest(t *testing.T) {
	member := monoflake.ID(7).String()
	for _, c := range []struct {
		target string
		want   teamentity.ListTeamTasksRequest
		ok     bool
	}{
		{"/", teamentity.ListTeamTasksRequest{UserID: 1, TeamID: 2, Limit: 10}, true},
		{"/?limit=99&offset=-1&status=a,b&workspace=w&member=" + member, teamentity.ListTeamTasksRequest{UserID: 1, TeamID: 2, Member: 7, Workspace: "w", Status: []string{"a", "b"}, Limit: 50}, true},
		{"/?limit=3&offset=4", teamentity.ListTeamTasksRequest{UserID: 1, TeamID: 2, Limit: 3, Offset: 4}, true},
		{"/?member=!!", teamentity.ListTeamTasksRequest{}, false},
	} {
		asked(t, c.target, func(ctx fiber.Ctx) {
			got, ok := FromQueryToTeamTasksRequestEntity(ctx, 1, 2)
			if ok != c.ok || !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s = %+v, %v", c.target, got, ok)
			}
		})
	}
}

func TestTeamStatsRequest(t *testing.T) {
	for target, want := range map[string]teamentity.GetTeamStatsRequest{
		"/":                                   {UserID: 1, TeamID: 2, Range: "7d"},
		"/?from=3&to=4&range=30d&workspace=w": {UserID: 1, TeamID: 2, From: 3, To: 4, Range: "30d", Workspace: "w"},
	} {
		asked(t, target, func(c fiber.Ctx) {
			if got := FromQueryToTeamStatsRequestEntity(c, 1, 2); got != want {
				t.Errorf("%s = %+v", target, got)
			}
		})
	}
}

func TestTeamActivitiesRequest(t *testing.T) {
	before := monoflake.ID(9).String()
	for _, c := range []struct {
		target string
		want   teamentity.ListTeamActivitiesRequest
		ok     bool
	}{
		{"/", teamentity.ListTeamActivitiesRequest{UserID: 1, TeamID: 2}, true},
		{"/?limit=5&before=" + before, teamentity.ListTeamActivitiesRequest{UserID: 1, TeamID: 2, Limit: 5, Before: 9}, true},
		{"/?before=!!", teamentity.ListTeamActivitiesRequest{}, false},
	} {
		asked(t, c.target, func(ctx fiber.Ctx) {
			got, ok := FromQueryToTeamActivitiesRequestEntity(ctx, 1, 2)
			if ok != c.ok || got != c.want {
				t.Errorf("%s = %+v, %v", c.target, got, ok)
			}
		})
	}
}

func TestCloneTeamTaskRequest(t *testing.T) {
	want := teamentity.CloneTeamTaskRequest{UserID: 1, TeamID: 2, TaskID: 3, WorkspaceID: 4, Assignee: "human"}
	if got, ok := FromViewToCloneTeamTaskRequestEntity(1, 2, 3, monoflake.ID(4).String(), "human"); !ok || got != want {
		t.Errorf("a workspace = %+v, %v", got, ok)
	}
	if got, ok := FromViewToCloneTeamTaskRequestEntity(1, 2, 3, "", "human"); ok || got != (teamentity.CloneTeamTaskRequest{}) {
		t.Errorf("no workspace = %+v, %v", got, ok)
	}
}
