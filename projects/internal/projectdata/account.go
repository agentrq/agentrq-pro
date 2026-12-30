// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectdata

import (
	"context"
	"fmt"
	"slices"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// AccountRepository is what an account's import reads, in its transaction.
type AccountRepository interface {
	ImportedProjects(ctx context.Context, accountID int64, fileIDs []int64) (map[int64]projectmodel.Project, error)
}

// ExportAccount is what the account's file has of its teams' projects. What
// they are called is their team's: while the server's admin lets no team into a
// file, it has their ids alone, by which a trigger still finds its project.
func (c *Controller) ExportAccount(ctx context.Context, accountID int64) (projectentity.AccountData, error) {
	rows, err := c.p.Reader.AccountProjects(ctx, accountID)
	if err != nil {
		return projectentity.AccountData{}, err
	}
	d := projectmapper.FromProjectModelsToAccountData(rows)
	if slices.Contains(addon.ExportWithout(ctx), "teams") {
		for i := range d.Projects {
			d.Projects[i].Name = ""
		}
	}
	return d, nil
}

// ImportAccount says which project here each trigger of the file creates its
// issues in, and writes nothing: the server writes the trigger, once whoever
// imports was shown it with that name. One whose project is not here stays out,
// and is named, so that its owner can make it again.
func (c *Controller) ImportAccount(ctx context.Context, r AccountRepository, in projectentity.AccountDataImport) (addon.AccountDataResult, error) {
	var out addon.AccountDataResult
	if len(in.Triggers) == 0 {
		return out, nil
	}
	names := map[int64]string{}
	for _, p := range in.Data.Projects {
		names[p.ID] = p.Name
	}
	ids := make([]int64, len(in.Triggers))
	for i, t := range in.Triggers {
		ids[i] = t.ProjectID
	}
	here, err := r.ImportedProjects(ctx, in.AccountID, ids)
	if err != nil {
		return out, err
	}
	out.Triggers = map[int64]addon.AccountDataTarget{}
	for _, t := range in.Triggers {
		if p, is := here[t.ProjectID]; is {
			out.Triggers[t.ID] = addon.AccountDataTarget{ID: p.ID, Name: p.Name}
			continue
		}
		project := "the project"
		if name := names[t.ProjectID]; name != "" {
			project = fmt.Sprintf("the project %.60q", name)
		}
		out.Skipped = append(out.Skipped, fmt.Sprintf("%s of trigger %.60q is not here: import its team's file first, or make the trigger again once it is", project, t.Title))
	}
	return out, nil
}
