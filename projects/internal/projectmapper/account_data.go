// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"encoding/json"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// AccountDataVersion is the shape of the section below. Raise it when a field
// changes its meaning or goes, not when one is added.
const AccountDataVersion = 1

// maxAccountProjects is how many projects a section may name.
const maxAccountProjects = 100_000

// The section as the file has it. Its fields only grow: a file of an older
// server has to be read too.
type (
	accountSection struct {
		Projects []accountProject `json:"projects"`
	}
	accountProject struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
)

// FromProjectModelsToAccountData are the projects an account's file names.
func FromProjectModelsToAccountData(rows []projectmodel.Project) projectentity.AccountData {
	return projectentity.AccountData{Projects: each(rows, func(p projectmodel.Project) projectentity.AccountProject {
		return projectentity.AccountProject{ID: p.ID, Name: p.Name}
	})}
}

// FromAccountDataEntityToSection is the account's section, nil when its teams
// have no project.
func FromAccountDataEntityToSection(d projectentity.AccountData) json.RawMessage {
	if len(d.Projects) == 0 {
		return nil
	}
	b, _ := json.Marshal(accountSection{Projects: each(d.Projects, func(p projectentity.AccountProject) accountProject {
		return accountProject{ID: accountdata.FormatID(p.ID), Name: p.Name}
	})}) // texts: it cannot fail
	return b
}

// FromSectionToAccountDataImportEntity reads a section being imported, an
// *addon.Refusal when it is not one.
func FromSectionToAccountDataImportEntity(in addon.AccountDataImport) (projectentity.AccountDataImport, error) {
	var s accountSection
	if err := accountdata.Read("projects", in.Data, maxAccountProjects, &s); err != nil {
		return projectentity.AccountDataImport{}, err
	}
	return projectentity.AccountDataImport{
		AccountID: in.AccountID,
		Data: projectentity.AccountData{Projects: each(s.Projects, func(p accountProject) projectentity.AccountProject {
			return projectentity.AccountProject{ID: accountdata.ParseID(p.ID), Name: p.Name}
		})},
		Triggers: each(in.Triggers, func(t addon.AccountDataTrigger) projectentity.AccountTrigger {
			return projectentity.AccountTrigger{ID: t.ID, Title: t.Title, ProjectID: t.TargetID}
		}),
	}, nil
}
