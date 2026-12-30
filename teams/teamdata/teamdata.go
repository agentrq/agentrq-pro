// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teamdata is a team's file, and Teams' small section of an account's.
// The rules:
//
//   - A team's file holds what any member sees of it, and is for a member alone:
//     to anybody else the team does not exist.
//   - The addresses in it are of those who are members now. Whoever left is a
//     name, and of open invitations there is only how many.
//   - An account's section holds the names of its teams alone. It is there for
//     an import to say that each has a file of its own, and to keep what the
//     account's workspaces were called, which a team's file names them by.
//   - A file is whatever somebody uploaded: it gives nobody access to anything.
//     Whoever imports it is alone in a new team, and only their own workspaces
//     and Pano docs are shared, each by name in what they approve.
//   - A team is brought into an organization once: a later file adds to it what
//     is not there yet, and changes nothing that is.
package teamdata

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

type (
	// Reader is what an export reads, and the record it leaves.
	Reader interface {
		GetTeamMember(ctx context.Context, teamID, userID int64) (teammodel.TeamMember, error)
		TeamRows(ctx context.Context, teamID, accountID int64, now time.Time) (teammodel.TeamRows, error)
		RecordExport(ctx context.Context, act teammodel.TeamManagementActivity) error
		AccountTeams(ctx context.Context, accountID int64) ([]teammodel.Team, error)
	}

	// ImportRepository is what a team's import reads and writes, in the import's
	// transaction.
	ImportRepository interface {
		TeamOfFile(ctx context.Context, accountID, fileTeamID int64) (teammodel.TeamOfFile, error)
		HoldTeam(ctx context.Context, teamID int64) error
		LockAccount(ctx context.Context, accountID int64) error
		ImportState(ctx context.Context, accountID, teamID int64, now time.Time) (teammodel.ImportState, error)
		TeamsWithoutPlace(ctx context.Context, accountID int64, more int) (short int, why string, err error)
		AddImportedTeam(ctx context.Context, team teammodel.Team, first teammodel.TeamMember, from teammodel.OrganizationTeam, act teammodel.TeamManagementActivity) error
		AddToTeam(ctx context.Context, teamID, accountID int64, at time.Time) error
		AddTeamWorkspaces(ctx context.Context, all []teammodel.TeamWorkspace) error
		AddImportedRows(ctx context.Context, rows []teammodel.ImportedRow) error
		AddTeamSkill(ctx context.Context, s teammodel.TeamSkill, files []teammodel.TeamSkillFile) error
		AddShare(ctx context.Context, s teammodel.WorkspaceShare, act teammodel.TeamManagementActivity) error
		AddDocShare(ctx context.Context, s teammodel.PanoDocShare, act teammodel.TeamManagementActivity) error
		SaveImportedMembers(ctx context.Context, rows []teammodel.ImportedMember) error
		RecordImport(ctx context.Context, act teammodel.TeamManagementActivity) error
	}

	// Repository is what an account's import writes, in its transaction.
	Repository interface {
		KeepImportedWorkspaces(ctx context.Context, rows []teammodel.ImportedWorkspace) error
	}

	// Params are what a Controller is made of.
	Params struct {
		Reader Reader
		Users  people.Users
		NextID func() int64
		Now    func() time.Time
		// SkillFiles are the files of a team skill. An error that is
		// fs.ErrNotExist says that one is lost.
		SkillFiles func(ctx context.Context, skillID int64) ([]addon.SkillFile, error)
		// Parts writes the other add-ons' parts of a team's file.
		Parts func(ctx context.Context, teamID int64, w addon.DataFileWriter) ([]teamentity.TeamDataPart, error)

		// MaxTeamsPerUser is how many teams an account may be in; 0 is no cap.
		MaxTeamsPerUser int
		// CheckSkill holds a skill to the rules one saved by hand is, and is the
		// name it is kept under and its description.
		CheckSkill func(name string, files map[string]string) (canonical, description string, err error)
		// StoreSkill puts a skill's files into the store, and answers those that
		// are in it, however it ends; DropFiles deletes them.
		StoreSkill func(ctx context.Context, files map[string]string) ([]teammodel.TeamSkillFile, error)
		DropFiles  func(keys []string)
		// MaxSkills is how many skills a team workspace may have; 0 is no cap.
		MaxSkills func() int
		// ImportParts has the other add-ons bring in their parts of a team's
		// file, or, without write, say what they would.
		ImportParts func(ctx context.Context, in teamentity.TeamDataPartImport, write bool) ([]teamentity.TeamDataPartImported, error)
	}

	// Controller exports and imports teams.
	Controller struct{ p Params }
)

// New is a Controller of p.
func New(p Params) *Controller { return &Controller{p} }

// With is c with the parts of the other add-ons brought in by f, in the
// transaction f is of.
func (c *Controller) With(f func(ctx context.Context, in teamentity.TeamDataPartImport, write bool) ([]teamentity.TeamDataPartImported, error)) *Controller {
	with := *c
	with.p.ImportParts = f
	return &with
}

// MayExport is addon.ErrNotFound for whoever is not in the team: every member
// may, as each reads all of it.
func (c *Controller) MayExport(ctx context.Context, accountID, teamID int64) error {
	_, err := c.p.Reader.GetTeamMember(ctx, teamID, accountID)
	return err
}

// Export writes the file of a team the account is in, and answers what it
// holds: addon.ErrNotFound for any other. The team's activity says so before
// Export answers, so a file its members cannot know of is never handed over.
func (c *Controller) Export(ctx context.Context, accountID, teamID int64, w addon.DataFileWriter) (teamentity.TeamDataExported, error) {
	var out teamentity.TeamDataExported
	now := c.p.Now().UTC()
	rows, err := c.p.Reader.TeamRows(ctx, teamID, accountID, now)
	if err != nil {
		return out, err
	}
	d := teammapper.FromTeamRowsModelToEntity(rows)
	d.ExportedBy = accountID
	others, err := c.people(ctx, &d, rows.Members)
	if err != nil {
		return out, err
	}
	out.Addresses = len(d.Members)
	if err := teammapper.WriteTeamData(w, d); err != nil {
		return out, err
	}
	if out.SkillsLost, err = c.skills(ctx, d.Skills, w); err != nil {
		return out, err
	}
	parts, err := c.p.Parts(ctx, teamID, w)
	if err != nil {
		return out, err
	}
	for _, p := range parts {
		out.Projects += p.Projects
		out.Issues += p.Issues
		maps.Copy(others, p.People)
		if p.Missing != "" {
			out.Missing = append(out.Missing, p.Missing)
		}
	}
	for _, m := range d.Members {
		delete(others, m.ID)
	}
	left := make([]teamentity.TeamDataPerson, 0, len(others))
	for _, id := range slices.Sorted(maps.Keys(others)) {
		left = append(left, teamentity.TeamDataPerson{ID: id, Name: others[id]})
	}
	if err := teammapper.WriteTeamPeople(w, left); err != nil {
		return out, err
	}
	return out, c.p.Reader.RecordExport(ctx, teammapper.ToTeamExportedActivityModel(c.p.NextID(), now, accountID, teamID, out))
}

// skills writes the team's skills with their files, one at a time, and answers
// which have lost a file and stay out.
func (c *Controller) skills(ctx context.Context, skills []teamentity.TeamDataSkill, w addon.DataFileWriter) (lost []string, err error) {
	for _, s := range skills {
		files, err := c.skillFiles(ctx, s.ID)
		if errors.Is(err, fs.ErrNotExist) {
			lost = append(lost, s.Name)
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(files) == 0 {
			continue // deleted meanwhile
		}
		s.Files = make(map[string]string, len(files))
		for _, f := range files {
			s.Files[f.Path] = string(f.Content)
		}
		if err := teammapper.WriteTeamSkill(w, s); err != nil {
			return nil, err
		}
	}
	return lost, nil
}

// skillFiles are the files of a skill. One saved again meanwhile has its old
// file gone and the new there, so what is lost is looked for twice.
func (c *Controller) skillFiles(ctx context.Context, id int64) ([]addon.SkillFile, error) {
	files, err := c.p.SkillFiles(ctx, id)
	if errors.Is(err, fs.ErrNotExist) {
		return c.p.SkillFiles(ctx, id)
	}
	return files, err
}

// people names the team's members, with their addresses, and answers the names
// of whoever else shared something with it. Of one who is gone there is not
// even the id.
func (c *Controller) people(ctx context.Context, d *teamentity.TeamData, members []teammodel.TeamMember) (map[int64]string, error) {
	found := map[int64]*addon.User{}
	var everyone []people.Person
	add := func(id int64) {
		if found[id] == nil && id != 0 {
			found[id] = &addon.User{}
			everyone = append(everyone, people.Person{ID: id, Name: &found[id].Name, Email: &found[id].Email})
		}
	}
	for _, m := range members {
		add(m.UserID)
	}
	for _, s := range d.Shares {
		add(s.Owner)
	}
	for _, s := range d.Docs {
		add(s.Owner)
	}
	if err := c.p.Users.Name(ctx, everyone); err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for id, u := range found {
		// Somebody whose name is unknown has an address, and is still there.
		if u.Name != "" || u.Email != "" {
			names[id] = u.Name
		}
	}
	for _, m := range members {
		if name, there := names[m.UserID]; there {
			d.Members = append(d.Members, teamentity.TeamDataMember{TeamDataPerson: teamentity.TeamDataPerson{ID: m.UserID, Name: name}, Email: found[m.UserID].Email, JoinedAt: m.CreatedAt})
		}
	}
	for i := range d.Shares {
		if _, there := names[d.Shares[i].Owner]; !there {
			d.Shares[i].Owner = 0
		}
	}
	for i := range d.Docs {
		if _, there := names[d.Docs[i].Owner]; !there {
			d.Docs[i].Owner = 0
		}
	}
	return names, nil
}
