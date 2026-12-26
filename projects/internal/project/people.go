// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package project

import (
	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
)

// ownPeople are the project's lead, creator and the shown of those working on
// it, for people.Users to fill in where they are, as everyone below.
func ownPeople(p *projectentity.Project) []people.Person {
	out := []people.Person{p.CreatedBy.Person()}
	if p.Lead != nil {
		out = append(out, p.Lead.Person())
	}
	for i := range p.Working.People {
		out = append(out, p.Working.People[i].Person())
	}
	return out
}

func projectPeople(ps []projectentity.Project) []people.Person {
	var out []people.Person
	for i := range ps {
		out = append(out, ownPeople(&ps[i])...)
	}
	return out
}

func linkPeople(rows []projectrepo.ProjectLinkRow) []people.Person {
	out := make([]people.Person, len(rows))
	for i := range rows {
		out[i] = people.Person{ID: rows[i].UserID, Name: &rows[i].AdderName, Picture: &rows[i].AdderPicture}
	}
	return out
}

func workspacePeople(rows []projectrepo.ProjectWorkspaceRow) []people.Person {
	out := make([]people.Person, len(rows))
	for i := range rows {
		out[i] = people.Person{ID: rows[i].UserID, Name: &rows[i].OwnerName, Picture: &rows[i].OwnerPicture}
	}
	return out
}
