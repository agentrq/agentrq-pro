// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issue

import (
	"context"
	"errors"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
)

// ownPeople are the issue's creator, assignee and worker, for people.Users to
// fill in where they are, as everyone below.
func ownPeople(iss *projectentity.Issue) []people.Person {
	out := []people.Person{projectmapper.FromTeamOwnerToPerson(&iss.CreatedBy)}
	for _, o := range []*projectentity.TeamOwner{iss.Assignee, iss.Worker} {
		if o != nil {
			out = append(out, projectmapper.FromTeamOwnerToPerson(o))
		}
	}
	return out
}

func issuePeople(issues []projectentity.Issue) []people.Person {
	out := make([]people.Person, 0, 3*len(issues))
	for i := range issues {
		out = append(out, ownPeople(&issues[i])...)
	}
	return out
}

func taskPeople(rows []projectrepo.IssueTaskRow) []people.Person {
	out := make([]people.Person, len(rows))
	for i := range rows {
		out[i] = people.Person{ID: rows[i].UserID, Name: &rows[i].OwnerName, Picture: &rows[i].OwnerPicture}
	}
	return out
}

func linkPeople(rows []projectrepo.IssueLinkRow) []people.Person {
	out := make([]people.Person, len(rows))
	for i := range rows {
		out[i] = people.Person{ID: rows[i].AddedByUserID, Name: &rows[i].AdderName, Picture: &rows[i].AdderPicture}
	}
	return out
}

// activityPeople are who made each change, and the assignees one moved the
// issue between: any other change's values are not people.
func activityPeople(rows []projectrepo.IssueActivityRow) []people.Person {
	out := make([]people.Person, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		out = append(out, people.Person{ID: r.ActorUserID, Name: &r.ActorName, Picture: &r.ActorPicture})
		if r.Action == projectmodel.IssueActionAssigneeChanged {
			out = append(out, people.Person{ID: r.FromValue, Name: &r.FromName}, people.Person{ID: r.ToValue, Name: &r.ToName})
		}
	}
	return out
}

// withOwner is err naming the owner of the open task it refuses another
// for, when it does. It is read here, once the change has rolled back, and
// left out when it cannot be: the refusal stands without it.
func (c *controller) withOwner(ctx context.Context, err error) error {
	var open *projectrepo.IssueOpenTask
	if errors.As(err, &open) {
		_ = c.users.Name(ctx, []people.Person{{ID: open.OwnerID, Name: &open.OwnerName}})
	}
	return err
}
