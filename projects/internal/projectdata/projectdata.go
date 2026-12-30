// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projectdata is Projects' part of a team's file, and of importing one,
// and its small section of an account's. The rules:
//
//   - A team's file holds all its projects, which every member reads whole, and
//     the ids of everybody's workspaces and tasks on them, as every member sees
//     them. Of a task there is no more.
//   - What somebody else did stays theirs by name (ImportedPerson), and belongs
//     to no account here. Whoever imports is who Teams says they are in the file.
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
		TeamRows(ctx context.Context, teamID int64) (projectmodel.TeamRows, error)
		IssueRows(ctx context.Context, teamID, after int64, limit int) (projectmodel.TeamRows, error)
		AccountProjects(ctx context.Context, accountID int64) ([]projectmodel.Project, error)
		PeopleReader
	}

	// PeopleReader reads the people who came with an import.
	PeopleReader interface {
		ImportedPeople(ctx context.Context, ids []int64) ([]projectmodel.ImportedPerson, error)
	}

	// Repository is what an import reads and writes, in the import's
	// transaction.
	Repository interface {
		LockImportTeam(ctx context.Context, teamID int64) error
		ImportState(ctx context.Context, accountID, teamID int64) (projectmodel.ImportState, error)
		OwnTasks(ctx context.Context, accountID int64, ids []int64, hold bool) (map[int64]projectmodel.TaskOnIssue, error)
		ProjectsWithoutPlace(ctx context.Context, accountID, teamID int64, more int) (short int, why string, err error)
		AddImport(ctx context.Context, accountID, teamID int64, at time.Time, rows projectmodel.TeamRows) error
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

	// Controller exports and imports a team's projects.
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
// names no account, it may be one of them. Who joined since with their address is
// shown as the account they are, and by no name once that is gone.
//
// What came with a file stays marked as that for good, by mark after the name: a
// file can be edited, and says who did what in it.
func WithImported(users people.Users, repo PeopleReader, mark string) people.Users {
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
		imported, err := repo.ImportedPeople(ctx, others)
		if err != nil {
			return nil, err
		}
		var joined []int64
		for _, p := range imported {
			if p.UserID != 0 {
				joined = append(joined, p.UserID)
			} else {
				found[p.ID] = addon.User{ID: p.ID, Name: p.Name + mark}
			}
		}
		if len(joined) == 0 || users == nil {
			return found, nil
		}
		accounts, err := users(ctx, joined)
		for _, p := range imported {
			if a, is := accounts[p.UserID]; is {
				a.Name += mark
				found[p.ID] = a
			}
		}
		return found, err
	}
}

// issuePage is how many issues an export holds at a time.
const issuePage = 200

// Export writes the projects of a team, whoever asked being in it, which the
// caller made sure of. One made while it writes is not in it, nor its issues.
func (c *Controller) Export(ctx context.Context, teamID int64, w addon.DataFileWriter) (projectentity.TeamDataExported, error) {
	out := projectentity.TeamDataExported{People: map[int64]string{}}
	names := &projectmapper.TeamNames{Names: map[int64]string{}, Accounts: map[int64]int64{}, OwnPage: c.ownPage, Named: out.People}
	asked := map[int64]bool{0: true}
	rows, err := c.p.Reader.TeamRows(ctx, teamID)
	if err != nil {
		return out, err
	}
	if err := c.name(ctx, rows, names, asked); err != nil {
		return out, err
	}
	d := projectmapper.FromTeamRowsModelToEntity(rows, names)
	if err := projectmapper.WriteTeamProjects(w, d); err != nil {
		return out, err
	}
	out.Projects = len(d.Projects)
	there := map[int64]bool{}
	for _, p := range d.Projects {
		there[p.ID] = true
	}
	for after, more := int64(0), true; more; {
		rows, err := c.p.Reader.IssueRows(ctx, teamID, after, issuePage)
		if err != nil {
			return out, err
		}
		if more = len(rows.Issues) > 0; more {
			after = rows.Issues[len(rows.Issues)-1].Number
		}
		if err := c.name(ctx, rows, names, asked); err != nil {
			return out, err
		}
		issues := slices.DeleteFunc(projectmapper.FromIssueRowsModelToEntity(rows, names), func(i projectentity.DataIssue) bool { return !there[i.ProjectID] })
		// A team without any has the empty list.
		if err := projectmapper.WriteTeamIssues(w, issues); err != nil {
			return out, err
		}
		out.Issues += len(issues)
	}
	return out, nil
}

// name adds to names those of the people rows name who were not asked for
// before. One who is gone has none.
func (c *Controller) name(ctx context.Context, rows projectmodel.TeamRows, names *projectmapper.TeamNames, asked map[int64]bool) error {
	var everyone []people.Person
	found := map[int64]*addon.User{}
	for _, id := range projectmapper.TeamPeople(rows) {
		if !asked[id] {
			asked[id], found[id] = true, &addon.User{}
			everyone = append(everyone, people.Person{ID: id, Name: &found[id].Name, Email: &found[id].Email, Account: &found[id].ID})
		}
	}
	if len(everyone) == 0 {
		return nil
	}
	if err := c.p.Users.Name(ctx, everyone); err != nil {
		return err
	}
	for id, u := range found {
		// Somebody whose name is unknown has an address, and is still there.
		if u.Name != "" || u.Email != "" {
			names.Names[id], names.Accounts[id] = u.Name, u.ID
		}
	}
	return nil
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

// Import brings the projects of a team's file into the team, on r, the import's
// transaction; with write false it only says what it would, and writes nothing.
func (c *Controller) Import(ctx context.Context, r Repository, in projectentity.TeamDataImport, write bool) (addon.DataFileResult, projectentity.TeamDataImported, error) {
	p, err := c.plan(ctx, r, in, write)
	if err != nil {
		return addon.DataFileResult{}, projectentity.TeamDataImported{}, err
	}
	if !write {
		p.result.Texts = p.texts()
	} else {
		err = r.AddImport(ctx, in.AccountID, in.TeamID, p.now, p.rows)
	}
	work := map[int64]projectentity.ImportedWork{}
	for id, did := range p.theirs {
		if in.Linked[id] == 0 {
			work[id] = projectentity.ImportedWork(did)
		}
	}
	return p.result, projectentity.TeamDataImported{Projects: len(p.rows.Projects), Issues: len(p.rows.Issues), Work: work}, err
}
