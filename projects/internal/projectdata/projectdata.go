// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projectdata is Projects' section of an account's data export, and its
// part in importing one. The rules:
//
//   - A section holds the projects of the teams the account is in, which every
//     member reads whole. Others in it are names, never ids.
//   - What somebody else did stays theirs by name (ImportedPerson), and belongs
//     to no account here. Whoever imports is who they were in the file.
//   - Check and Import make the same plan, so what a person approves is what
//     comes in. Check writes nothing. Import goes by what the database has as
//     well, as the teams' shares and the tasks are not there for Check.
//   - What the file names, a task, a doc or a workspace, is looked for among
//     the account's own, and left out where it is not there.
package projectdata

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectconfig"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

type (
	// Reader is what an export, and naming people, reads.
	Reader interface {
		AccountRows(ctx context.Context, accountID int64) (projectmodel.AccountRows, error)
		PeopleReader
	}

	// PeopleReader reads the names of people who came with an import.
	PeopleReader interface {
		ImportedPeople(ctx context.Context, ids []int64) (map[int64]string, error)
	}

	// Repository is what an import reads and writes, in the import's
	// transaction.
	Repository interface {
		LockImportTeams(ctx context.Context, teamIDs []int64) error
		AccountState(ctx context.Context, accountID int64, teamIDs []int64, now time.Time) (projectmodel.AccountState, error)
		OwnTasks(ctx context.Context, accountID int64, ids []int64) (map[int64]projectmodel.TaskOnIssue, error)
		ProjectsWithoutPlace(ctx context.Context, accountID int64, teamIDs []int64, more int) (short int, why string, err error)
		AddAccountRows(ctx context.Context, accountID int64, teamIDs []int64, rows projectmodel.AccountRows) error
	}

	// Params are what a Controller is made of.
	Params struct {
		Reader Reader
		// Users reads accounts and imported people (WithImported).
		Users  people.Users
		NextID func() int64
		// Origin and Origins are the server's own (addon.Host).
		Origin  string
		Origins []string
		Caps    projectconfig.ProjectCapSettings
		Now     func() time.Time
	}

	// Controller exports and imports the projects of an account's teams.
	Controller struct {
		p Params
		// origin is the server's, and origins all of its own.
		origin  string
		origins []string
	}
)

// New is a Controller of p.
func New(p Params) *Controller {
	return &Controller{p: p, origin: strings.TrimRight(p.Origin, "/"), origins: linkclass.Origins(p.Origin, p.Origins)}
}

// WithImported is users, with the people who came with an import: where a row
// names no account, it may be one of them.
func WithImported(users people.Users, repo PeopleReader) people.Users {
	return func(ctx context.Context, ids []int64) (map[int64]addon.User, error) {
		found := map[int64]addon.User{}
		if users != nil {
			accounts, err := users(ctx, ids)
			if err != nil {
				return nil, err
			}
			maps.Copy(found, accounts)
		}
		var others []int64
		for _, id := range ids {
			if _, is := found[id]; !is {
				others = append(others, id)
			}
		}
		if len(others) == 0 {
			return found, nil
		}
		names, err := repo.ImportedPeople(ctx, others)
		for id, name := range names {
			found[id] = addon.User{ID: id, Name: name}
		}
		return found, err
	}
}

// Export is what the account's file has of its teams' projects.
func (c *Controller) Export(ctx context.Context, accountID int64) (projectentity.AccountData, error) {
	rows, err := c.p.Reader.AccountRows(ctx, accountID)
	if err != nil {
		return projectentity.AccountData{}, err
	}
	names := map[int64]string{}
	var everyone []people.Person
	found := map[int64]*string{}
	for _, id := range projectmapper.AccountPeople(rows) {
		if found[id] == nil && id != 0 {
			found[id] = new(string)
			everyone = append(everyone, people.Person{ID: id, Name: found[id]})
		}
	}
	if err := c.p.Users.Name(ctx, everyone); err != nil {
		return projectentity.AccountData{}, err
	}
	for id, name := range found {
		names[id] = *name
	}
	return projectmapper.FromAccountRowsModelToEntity(rows, projectmapper.AccountNames{Account: accountID, Names: names, Workspaces: setOf(rows.Own), Tasks: setOf(rows.OwnTasks), OwnPage: c.ownPage}), nil
}

func setOf(ids []int64) map[int64]bool {
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// ownPage is whether u is a task's or an issue's page on this server.
func (c *Controller) ownPage(u string) bool {
	found, ok := linkclass.Classify(u, "", c.origins...)
	return ok && found.Provider == linkclass.ProviderAgentRQ
}

// originOf is the origin of u, "" when it has none.
func originOf(u string) string {
	at, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return at.Scheme + "://" + at.Host
}

// Check is what Import would bring in. It writes nothing.
func (c *Controller) Check(ctx context.Context, r Repository, in projectentity.AccountDataImport) (addon.AccountDataResult, error) {
	p, err := c.plan(ctx, r, in, false)
	if err != nil {
		return addon.AccountDataResult{}, err
	}
	return p.result, nil
}

// Import brings the section into the account's teams, on r, the import's
// transaction.
func (c *Controller) Import(ctx context.Context, r Repository, in projectentity.AccountDataImport) (addon.AccountDataResult, error) {
	p, err := c.plan(ctx, r, in, true)
	if err != nil {
		return addon.AccountDataResult{}, err
	}
	if len(p.teamIDs) == 0 {
		return p.result, nil
	}
	return p.result, r.AddAccountRows(ctx, in.AccountID, slices.Clone(p.teamIDs), p.rows)
}
