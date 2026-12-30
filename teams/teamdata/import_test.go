// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamdata

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// In the file Alice is 500 and Bob 501, and its team 9. Here Alice's
// workspaces are site, whose fork is site-2, and lab, which were 10, 12 and 11.
const (
	aAlice, aBob = int64(500), int64(501)
	fileTeam     = int64(9)
	acme         = int64(9000)
)

// target is what an import adds to, and what it wrote.
type target struct {
	was    teammodel.TeamOfFile
	state  teammodel.ImportState
	short  int
	fails  string
	fault  error
	wrote  []string
	team   teammodel.Team
	from   teammodel.OrganizationTeam
	places []teammodel.TeamWorkspace
	skills []teammodel.TeamSkill
	files  []teammodel.TeamSkillFile
	shares []teammodel.WorkspaceShare
	docs   []teammodel.PanoDocShare
	acts   []teammodel.TeamManagementActivity
	rows   []teammodel.ImportedRow
	kept   []teammodel.ImportedMember
}

func (s *target) step(name string) error {
	s.wrote = append(s.wrote, name)
	if s.fails == name {
		if s.fault != nil {
			return s.fault
		}
		return errDown
	}
	return nil
}

func (s *target) TeamOfFile(_ context.Context, accountID, fileTeamID int64) (teammodel.TeamOfFile, error) {
	if accountID != alice || fileTeamID != fileTeam {
		return teammodel.TeamOfFile{}, errors.New("another file's team")
	}
	return s.was, s.step("find")
}
func (s *target) HoldTeam(context.Context, int64) error    { return s.step("hold") }
func (s *target) LockAccount(context.Context, int64) error { return s.step("lock") }
func (s *target) ImportState(context.Context, int64, int64, time.Time) (teammodel.ImportState, error) {
	return s.state, s.step("state")
}
func (s *target) TeamsWithoutPlace(context.Context, int64, int) (int, string, error) {
	return s.short, "Your limit is reached.", s.step("place")
}
func (s *target) AddImportedTeam(_ context.Context, t teammodel.Team, first teammodel.TeamMember, from teammodel.OrganizationTeam, _ teammodel.TeamManagementActivity) error {
	if first.UserID != alice || first.TeamID != t.ID {
		return fmt.Errorf("the first member is %+v", first)
	}
	s.team, s.from = t, from
	return s.step("new")
}
func (s *target) AddToTeam(context.Context, int64, int64, time.Time) error { return s.step("add") }
func (s *target) AddTeamWorkspaces(_ context.Context, all []teammodel.TeamWorkspace) error {
	s.places = all
	return s.step("workspaces")
}
func (s *target) AddImportedRows(_ context.Context, rows []teammodel.ImportedRow) error {
	s.rows = rows
	return s.step("rows")
}
func (s *target) AddTeamSkill(_ context.Context, k teammodel.TeamSkill, files []teammodel.TeamSkillFile) error {
	s.skills, s.files = append(s.skills, k), append(s.files, files...)
	return s.step("skill")
}
func (s *target) AddShare(_ context.Context, w teammodel.WorkspaceShare, act teammodel.TeamManagementActivity) error {
	s.shares, s.acts = append(s.shares, w), append(s.acts, act)
	return s.step("share")
}
func (s *target) AddDocShare(_ context.Context, d teammodel.PanoDocShare, _ teammodel.TeamManagementActivity) error {
	s.docs = append(s.docs, d)
	return s.step("doc")
}
func (s *target) SaveImportedMembers(_ context.Context, rows []teammodel.ImportedMember) error {
	s.kept = rows
	return s.step("people")
}
func (s *target) RecordImport(_ context.Context, act teammodel.TeamManagementActivity) error {
	s.acts = append(s.acts, act)
	return s.step("record")
}

// arriving is Alice's account once its own data is here, and no team yet.
func arriving() *target {
	return &target{was: teammodel.TeamOfFile{OrganizationID: acme}, state: teammodel.ImportState{
		Workspaces: map[int64]teammodel.OwnWorkspace{100: {ID: 100, Name: "site"}, 101: {ID: 101, Name: "lab"}, 102: {ID: 102, Name: "site-2", ForkOfID: 100}},
		Files:      map[int64]int64{10: 100, 11: 101, 12: 102},
		Docs:       map[int64]string{30: "Plan", 31: "Spec"},
	}}
}

var all = teamentity.SharedParts{Tasks: true, Memory: true, AutoOptInSkills: true, TeamMission: true, TeamSelfLearningNote: true}

// aTeam is a team's file.
func aTeam() teamentity.TeamDataImport {
	return teamentity.TeamDataImport{AccountID: alice, File: []byte(`{}`), Data: teamentity.TeamData{
		ID: fileTeam, Name: " core ", CreatedAt: now.AddDate(-1, 0, 0), Invitations: 2,
		Members: []teamentity.TeamDataMember{{TeamDataPerson: teamentity.TeamDataPerson{ID: aBob, Name: "Bob"}, Email: "bob@x.io"}, {TeamDataPerson: teamentity.TeamDataPerson{ID: aAlice, Name: "Alice"}, Email: " ALICE@X.io"}},
		People:  []teamentity.TeamDataPerson{{ID: 502, Name: "Carol"}},
		Workspaces: []teamentity.TeamDataWorkspace{
			{ID: 1, Name: " Backend ", Mission: "Be kind.", SelfLearningLoopNote: "Learn.", CreatedAt: now.AddDate(-1, 0, 0), GitSync: true},
			{ID: 2, Name: "Docs"},
		},
		Shares: []teamentity.TeamDataShare{
			{ID: 40, WorkspaceID: 10, TeamWorkspaceID: 1, Owner: aAlice, Parts: all},
			{ID: 41, WorkspaceID: 20, TeamWorkspaceID: 1, Owner: aBob, Parts: all},
		},
		Docs:   []teamentity.TeamDataDoc{{ID: 45, DocID: 30, Owner: aAlice}, {ID: 46, DocID: 33, Owner: aBob}},
		Skills: []teamentity.TeamDataSkill{{ID: 50, TeamWorkspaceID: 1, Name: "Ship", Files: map[string]string{"SKILL.md": "Ship it.", "how.md": "So."}}, {ID: 51, TeamWorkspaceID: 1, Name: "bad", Files: map[string]string{}}},
	}}
}

// importer is a controller with Projects' part, and what was asked of it.
type importer struct {
	*Controller
	asked   teamentity.TeamDataPartImport
	written bool
	part    error
	users   error
	most    int
	skills  int
	work    map[int64]teamentity.ImportedWork
	store   error
	dropped []string
}

func importing() *importer {
	id, i := int64(1000), &importer{}
	i.Controller = New(Params{
		Now: func() time.Time { return now }, NextID: func() int64 { id++; return id },
		Users: func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
			out := map[int64]addon.User{}
			for _, u := range []addon.User{{ID: alice, Name: "Alice, here", Email: "alice@x.io"}, {ID: bob, Email: "bob@x.io"}, {ID: carol, Name: "Carol"}} {
				if slices.Contains(ids, u.ID) {
					out[u.ID] = u
				}
			}
			return out, i.users
		},
		CheckSkill: func(name string, files map[string]string) (string, string, error) {
			if files["SKILL.md"] == "" {
				return "", "", errors.New("it has no SKILL.md")
			}
			return strings.ToLower(name), "About " + name, nil
		},
		StoreSkill: func(_ context.Context, files map[string]string) (out []teammodel.TeamSkillFile, _ error) {
			for _, path := range slices.Sorted(maps.Keys(files)) {
				out = append(out, teammodel.TeamSkillFile{Path: path, StorageID: "t-" + path})
			}
			return out, i.store
		},
		DropFiles: func(keys []string) { i.dropped = keys },
		MaxSkills: func() int { return i.skills },
	})
	i.Controller = i.With(func(_ context.Context, in teamentity.TeamDataPartImport, write bool) ([]teamentity.TeamDataPartImported, error) {
		i.asked, i.written = in, write
		return []teamentity.TeamDataPartImported{{Projects: 2, Issues: 5, Work: i.work, Result: addon.DataFileResult{
			Counts: []addon.AccountDataCount{{Label: "Projects", N: 2}}, Unchanged: 1, Skipped: []string{"a project"}, Shown: []addon.DataList{{Label: "Projects that come in"}}, Texts: []addon.DataText{{Label: "x"}}, Notes: []addon.DataNote{{Text: "y"}},
		}}}, i.part
	})
	return i
}

func counted(r addon.DataFileResult) string {
	var out []string
	for _, c := range r.Counts {
		out = append(out, fmt.Sprintf("%s: %d", c.Label, c.N))
	}
	return strings.Join(out, ", ")
}

func shown(r addon.DataFileResult, label string) []string {
	for _, l := range r.Shown {
		if l.Label == label {
			return l.Items
		}
	}
	return nil
}

// reasons are why a file is refused, nil when it is not.
func reasons(err error) []string {
	var no *addon.Refusal
	if errors.As(err, &no) {
		return no.Reasons
	}
	return nil
}

// A new team has the account alone in it, its own workspaces and docs, and the
// texts of the file; the check says all of that before, and writes nothing.
func TestImportANewTeam(t *testing.T) {
	c, s, in := importing(), arriving(), aTeam()
	checked, err := c.CheckTeam(t.Context(), s, in)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"find", "state", "place"}; !slices.Equal(s.wrote, want) || c.written {
		t.Errorf("a check runs %v, want %v", s.wrote, want)
	}
	stored, err := c.StoreSkills(t.Context(), s, in)
	if err != nil || len(stored) != 1 || len(stored[50]) != 2 {
		t.Fatalf("stored %v, %v", stored, err)
	}
	s.wrote = nil
	got, did, err := c.ImportTeam(t.Context(), s, in, stored)
	if err != nil || !reflect.DeepEqual(got, checked) {
		t.Fatalf("imported\n%+v, %v, and the check said\n%+v", got, err, checked)
	}
	if want := []string{"lock", "find", "state", "place", "new", "workspaces", "rows", "skill", "share", "doc", "people", "record"}; !slices.Equal(s.wrote, want) {
		t.Errorf("an import runs %v, want %v", s.wrote, want)
	}
	if did != (teamentity.TeamDataImported{TeamID: s.team.ID, New: true, Projects: 2, Issues: 5}) || s.team.Name != "core" || !s.team.CreatedAt.Equal(now.AddDate(-1, 0, 0)) || s.from != (teammodel.OrganizationTeam{OrganizationID: acme, FileTeamID: fileTeam, TeamID: s.team.ID, CreatedAt: now}) {
		t.Errorf("the team is %+v of %+v, and it says %+v", s.team, s.from, did)
	}
	if want := "Teams: 1, Team workspaces: 2, Team skills: 1, Workspaces of yours shared with the team: 1, Pano docs of yours shared with the team: 1, Projects: 2"; counted(got) != want || got.Unchanged != 1 {
		t.Errorf("counted %s and %d, want %s", counted(got), got.Unchanged, want)
	}
	for label, want := range map[string][]string{
		"Team":                         {`"core", a new team with you alone in it`},
		"Team workspaces that come in": {`"Backend"`, `"Docs"`},
		"You in this file":             {`"Alice": what they made is yours here, and so is what they lead or are to do`},
		"Your workspaces that everybody in the team will see": {`"site" with its tasks and memory, its agents taking the team's mission, self-learning note, skills`, `"site-2", a fork of "site", with its tasks and memory`},
		"Your Pano docs that everybody in the team will see":  {`"Plan"`},
	} {
		if !slices.Equal(shown(got, label), want) {
			t.Errorf("under %s it shows %q, want %q", label, shown(got, label), want)
		}
	}
	if want := []string{
		"1 other member: nobody comes in with a file, so invite them to the team: its members page lists them for 30 days", "2 open invitations: the file does not say to whom", `Git Sync of the team workspace "Backend": set it up again`,
		`the skill "bad" of "Backend": it has no SKILL.md`, "1 shared workspace of others: each of them connects theirs by importing this file again, once they are in the team and their account's data is here",
		"1 shared Pano doc that you do not have here: whoever has one can share it, or import this file again", "a project",
	}; !slices.Equal(got.Skipped, want) {
		t.Errorf("says\n%q, want\n%q", got.Skipped, want)
	}
	var texts []string
	for _, x := range got.Texts {
		texts = append(texts, x.Title+": "+x.Text)
	}
	if want := []string{"Backend: Be kind.", "Backend: Learn.", `ship/SKILL.md in "Backend": Ship it.`, `ship/how.md in "Backend": So.`, ": "}; !slices.Equal(texts, want) || len(got.Notes) != 1 {
		t.Errorf("the texts are %q, want %q, and the notes %v", texts, want, got.Notes)
	}
	backend := s.places[0]
	if backend.Name != "Backend" || backend.NameKey != "backend" || backend.TeamID != s.team.ID || backend.Mission != "Be kind." || backend.Version != 1 || !backend.CreatedAt.Equal(now.AddDate(-1, 0, 0)) || s.places[1].Name != "Docs" {
		t.Errorf("the team workspaces are %+v", s.places)
	}
	if k := s.skills[0]; k.Name != "ship" || k.Description != "About Ship" || k.TeamWorkspaceID != backend.ID || k.SourceType != "manual" || len(s.files) != 2 {
		t.Errorf("the skill is %+v with %+v", k, s.files)
	}
	if w := s.shares[0]; w.WorkspaceID != 100 || w.UserID != alice || w.TeamID != s.team.ID || w.TeamWorkspaceID != backend.ID || w.HideTasks || s.docs[0].DocID != 30 || s.docs[0].UserID != alice || s.acts[0].TeamID != s.team.ID {
		t.Errorf("shared %+v and %+v", w, s.docs)
	}
	if a := s.acts[len(s.acts)-1]; a.Action != teammodel.TeamActivityTeamImported || a.TeamID != s.team.ID || a.ActorUserID != alice {
		t.Errorf("recorded %+v", a)
	}
	// Projects goes by who Teams says somebody is, and what it lets be seen.
	if a := c.asked; !c.written || a.AccountID != alice || a.TeamID != s.team.ID || a.FileTeamID != fileTeam || a.Me != aAlice || !maps.Equal(a.People, map[int64]string{aAlice: "Alice", aBob: "Bob", 502: "Carol"}) ||
		a.Workspaces[10] != 100 || a.Workspaces[100] != 100 || !maps.Equal(a.SharedWorkspaces, map[int64]bool{100: true}) || !maps.Equal(a.SharedDocs, map[int64]bool{30: true}) || string(a.File) != `{}` {
		t.Errorf("Projects gets %+v", a)
	}
	c.DropSkills(stored)
	if !slices.Equal(c.dropped, []string{"t-SKILL.md", "t-how.md"}) {
		t.Errorf("dropped %v", c.dropped)
	}
}

// Before the account's data is here, the check says once what is best to do;
// and whoever the file does not know is nobody in it.
func TestImportATeamFirst(t *testing.T) {
	c, s, in := importing(), arriving(), aTeam()
	s.state.Workspaces, s.state.Files, s.state.Docs = nil, nil, nil
	got, err := c.CheckTeam(t.Context(), s, in)
	if err != nil || len(got.Notes) != 2 || got.Notes[0].Text != accountFirst || !slices.Contains(got.Skipped, "1 workspace of yours shared with the team and not here yet") || shown(got, "Your workspaces that everybody in the team will see") != nil {
		t.Errorf("says %+v, %v", got, err)
	}
	in.Data.Members = in.Data.Members[:1]
	got, err = c.CheckTeam(t.Context(), s, in)
	if err != nil || c.asked.Me != 0 || shown(got, "You in this file") != nil || len(got.Notes) != 2 || !strings.HasPrefix(got.Notes[0].Text, "Nobody in this file has the address you sign in with.") ||
		!slices.ContainsFunc(got.Skipped, func(s string) bool { return strings.HasPrefix(s, "2 shared workspaces of others") }) {
		t.Errorf("to a stranger it says %+v, %v", got, err)
	}
	// An account without an address is not whoever has none in the file.
	in.AccountID, in.Data.Members[0].Email = carol, ""
	p := &importPlan{c: c.Controller, in: in}
	if err := p.who(t.Context()); err != nil || p.me != 0 {
		t.Errorf("without an address they are %d, %v", p.me, err)
	}
}

// Into the team it became, a later file brings what is not there, and changes
// nothing that is.
func TestImportIntoTheTeamItBecame(t *testing.T) {
	c, s, in := importing(), arriving(), aTeam()
	s.was = teammodel.TeamOfFile{OrganizationID: acme, TeamID: core, Name: "Core, here", Member: true, Colleagues: []int64{bob}}
	s.state.MemberIDs = []int64{alice, bob}
	s.state.TeamWorkspaces = []teammodel.TeamWorkspace{{ID: 860, NameKey: "backend"}}
	s.state.Skills = []teammodel.TeamSkill{{ID: 870, TeamWorkspaceID: 860, Name: "ship"}}
	s.state.Shares = []teammodel.WorkspaceShare{{WorkspaceID: 100, UserID: alice}, {WorkspaceID: 101, UserID: alice, HideTasks: true}, {WorkspaceID: 200, UserID: bob}}
	s.state.DocShares = []teammodel.PanoDocShare{{DocID: 30, UserID: alice}, {DocID: 33, UserID: bob}}
	in.Data.Skills[1] = teamentity.TeamDataSkill{ID: 51, TeamWorkspaceID: 2, Name: "lint", Files: map[string]string{"SKILL.md": "Lint."}}
	got, did, err := c.ImportTeam(t.Context(), s, in, StoredSkills{51: nil})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"lock", "find", "hold", "state", "add", "workspaces", "rows", "skill", "people", "record"}; !slices.Equal(s.wrote, want) {
		t.Errorf("it runs %v, want %v", s.wrote, want)
	}
	if did.New || did.TeamID != core || counted(got) != "Team workspaces: 1, Team skills: 1, Projects: 2" || got.Unchanged != 4 || !slices.Equal(shown(got, "Team"), []string{`"Core, here", which is here already with 2 members: they see at once what comes in`}) {
		t.Errorf("it did %+v and says %+v", did, got)
	}
	if !maps.Equal(c.asked.SharedWorkspaces, map[int64]bool{100: true}) || !maps.Equal(c.asked.SharedDocs, map[int64]bool{30: true}) {
		t.Errorf("the team sees %v and %v of hers", c.asked.SharedWorkspaces, c.asked.SharedDocs)
	}
	if want := []teammodel.ImportedRow{{TeamID: core, FileID: 1, RowID: 860}, {TeamID: core, FileID: 2, RowID: s.places[0].ID}, {TeamID: core, FileID: 50, RowID: 870}, {TeamID: core, FileID: 51, RowID: s.skills[0].ID}}; !slices.Equal(s.rows, want) {
		t.Errorf("what the file became is %+v, want %+v", s.rows, want)
	}
	s.fails, s.fault = "hold", addon.ErrNotFound
	if _, err := c.CheckTeam(t.Context(), s, in); !errors.Is(err, ErrMeanwhile) || errors.Is(err, addon.ErrNotFound) {
		t.Errorf("into one that went meanwhile: %v", err)
	}
}

// A team workspace renamed here is still the file's, and what was deleted here
// does not come back with the file.
func TestImportKeepsToWhatChangedHere(t *testing.T) {
	c, s, in := importing(), arriving(), aTeam()
	s.was = teammodel.TeamOfFile{OrganizationID: acme, TeamID: core, Name: "core", Member: true}
	s.state.TeamWorkspaces = []teammodel.TeamWorkspace{{ID: 860, NameKey: "api"}}
	// "Docs" was deleted, and so was the skill "ship" of the first.
	s.state.Rows = map[int64]int64{1: 860, 2: 861, 50: 870}
	in.Data.Skills = []teamentity.TeamDataSkill{in.Data.Skills[0], {ID: 51, TeamWorkspaceID: 2, Name: "lint", Files: map[string]string{"SKILL.md": "Lint."}}}
	in.Data.Shares = append(in.Data.Shares[:0:0], teamentity.TeamDataShare{ID: 40, WorkspaceID: 10, TeamWorkspaceID: 1, Owner: aAlice, Parts: all}, teamentity.TeamDataShare{ID: 41, WorkspaceID: 11, TeamWorkspaceID: 2, Owner: aAlice, Parts: all})
	got, _, err := c.ImportTeam(t.Context(), s, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.places)+len(s.skills)+len(s.rows) != 0 || len(s.shares) != 1 || s.shares[0].WorkspaceID != 100 || s.shares[0].TeamWorkspaceID != 860 {
		t.Errorf("brings %+v, %+v and %+v", s.places, s.skills, s.shares)
	}
	for _, want := range []string{`the team workspace "Docs" is left out: an earlier file brought it in, and it was deleted here`, "1 workspace of yours in a team workspace that was deleted here: share it with the team by hand"} {
		if !slices.Contains(got.Skipped, want) {
			t.Errorf("says %q, want %q", got.Skipped, want)
		}
	}
}

// A fork that was shared with its parent is one workspace here, and what
// either kept back stays back.
func TestImportSharesNoMoreThanEitherDid(t *testing.T) {
	c, s, in := importing(), arriving(), aTeam()
	s.state.Files[12] = 100
	hidden := all
	hidden.Tasks, hidden.Memory, hidden.TeamMission, hidden.TeamSelfLearningNote, hidden.AutoOptInSkills = false, false, false, false, false
	onlyTasks, onlyMemory := all, all
	onlyTasks.Memory, onlyMemory.Tasks = false, false
	in.Data.Shares = []teamentity.TeamDataShare{{ID: 40, WorkspaceID: 10, TeamWorkspaceID: 1, Owner: aAlice, Parts: onlyMemory}, {ID: 41, WorkspaceID: 12, TeamWorkspaceID: 1, Owner: aAlice, Parts: onlyTasks}, {ID: 42, WorkspaceID: 11, TeamWorkspaceID: 1, Owner: aAlice, Parts: hidden}}
	got, err := c.CheckTeam(t.Context(), s, in)
	if want := []string{`"site" with neither tasks nor memory, its agents taking the team's mission, self-learning note, skills`, `"site-2", a fork of "site", with neither tasks nor memory`, `"lab" with neither tasks nor memory`}; err != nil || !slices.Equal(shown(got, "Your workspaces that everybody in the team will see"), want) || len(c.asked.SharedWorkspaces) != 0 {
		t.Errorf("shows %q, %v, want %q", shown(got, "Your workspaces that everybody in the team will see"), err, want)
	}
	for want, parts := range map[string]teamentity.SharedParts{"its tasks": onlyTasks, "its memory": onlyMemory} {
		in.Data.Shares = []teamentity.TeamDataShare{{ID: 40, WorkspaceID: 11, TeamWorkspaceID: 1, Owner: aAlice, Parts: parts}}
		if got, err := c.CheckTeam(t.Context(), s, in); err != nil || !strings.HasPrefix(shown(got, "Your workspaces that everybody in the team will see")[0], `"lab" with `+want+`, `) {
			t.Errorf("shows %+v, %v", got.Shown, err)
		}
	}
	// A fork is never shared by itself.
	s.state.Files[12] = 102
	in.Data.Shares = []teamentity.TeamDataShare{{ID: 41, WorkspaceID: 12, TeamWorkspaceID: 1, Owner: aAlice, Parts: all}}
	if got, err := c.CheckTeam(t.Context(), s, in); err != nil || shown(got, "Your workspaces that everybody in the team will see") != nil {
		t.Errorf("shows %+v, %v", got.Shown, err)
	}
}

// Who may not make a team, or has a colleague in it, is refused, and is told
// why.
func TestImportIsRefused(t *testing.T) {
	for want, set := range map[string]func(c *importer, s *target){
		"ask to be invited to it: bob@x.io, Carol": func(_ *importer, s *target) {
			s.was.TeamID, s.was.Name, s.was.Colleagues = core, "Secret", []int64{bob, carol, gone}
		},
		"a person may be in at most 3 teams on this server; leave one first": func(c *importer, s *target) { c.p.MaxTeamsPerUser, s.state.Teams = 3, 3 },
		"there is no place for one more team: Your limit is reached.":        func(_ *importer, s *target) { s.short = 1 },
	} {
		c, s := importing(), arriving()
		set(c, s)
		_, err := c.CheckTeam(t.Context(), s, aTeam())
		if got := strings.Join(reasons(err), "\n"); !strings.Contains(got, want) || strings.Contains(got, "Secret") {
			t.Errorf("says %q, %v, want %q", got, err, want)
		}
	}
	c, s, in := importing(), arriving(), aTeam()
	c.skills = 1
	in.Data.Skills = append(in.Data.Skills, teamentity.TeamDataSkill{ID: 52, TeamWorkspaceID: 1, Name: "lint", Files: map[string]string{"SKILL.md": "Lint."}}, teamentity.TeamDataSkill{ID: 53, TeamWorkspaceID: 1, Name: "SHIP", Files: map[string]string{"SKILL.md": "Ship."}})
	if got, err := c.CheckTeam(t.Context(), s, in); err != nil || !slices.Contains(got.Skipped, `the skill "lint" of "Backend": a team workspace may have at most 1`) || got.Unchanged != 2 {
		t.Errorf("past the skills it may have: %+v, %v", got, err)
	}
}

// A file no export wrote is refused, with every reason.
func TestImportRefusesWhatNoExportWrote(t *testing.T) {
	long := strings.Repeat("x", 129)
	for want, set := range map[string]func(d *teamentity.TeamData){
		"the team has no id AgentRQ made":                func(d *teamentity.TeamData) { d.ID = -1 },
		"the team: ":                                     func(d *teamentity.TeamData) { d.Name = "" },
		`two members of the team have one id`:            func(d *teamentity.TeamData) { d.Members = append(d.Members, d.Members[0]) },
		`the team workspace "Docs" has no id of its own`: func(d *teamentity.TeamData) { d.Workspaces[1].ID = 1 },
		"the name of a team workspace is 1 to 128":       func(d *teamentity.TeamData) { d.Workspaces[1].Name = long },
		`the team workspace "Docs" holds a NUL`:          func(d *teamentity.TeamData) { d.Workspaces[1].Mission = "a\x00" },
		`two team workspaces are named "BACKEND"`:        func(d *teamentity.TeamData) { d.Workspaces[1].Name = "BACKEND" },
		"or where it shows there, is not in the file":    func(d *teamentity.TeamData) { d.Shares[0].TeamWorkspaceID = 404 },
		"a Pano doc shared with the team has no id":      func(d *teamentity.TeamData) { d.Docs[0].DocID = -1 },
		`the skill "bad" has no id, or no team`:          func(d *teamentity.TeamData) { d.Skills[1].ID = 50 },
		`the skill "Ship" has no id, or no team`:         func(d *teamentity.TeamData) { d.Skills[0].ID = 1 },
		"its skills have 10001 files": func(d *teamentity.TeamData) {
			d.Skills[1].Files = map[string]string{}
			for n := range maxSkillFiles - 1 {
				d.Skills[1].Files[fmt.Sprint(n)] = ""
			}
		},
	} {
		c, s, in := importing(), arriving(), aTeam()
		set(&in.Data)
		stored, err := c.StoreSkills(t.Context(), s, in)
		if got := strings.Join(reasons(err), "\n"); !strings.Contains(got, want) || len(s.wrote) != 0 || len(stored) != 0 {
			t.Errorf("says %q, %v, want %q; ran %v", got, err, want, s.wrote)
		}
	}
}

func TestImportFailsWithTheDatabase(t *testing.T) {
	stored := StoredSkills{50: nil}
	for _, step := range []string{"lock", "find", "state", "place", "new", "workspaces", "rows", "skill", "share", "doc", "people", "record"} {
		c, s := importing(), arriving()
		s.fails = step
		if _, _, err := c.ImportTeam(t.Context(), s, aTeam(), stored); !errors.Is(err, errDown) {
			t.Errorf("%s failing: %v", step, err)
		}
	}
	// Gone from the team at the last moment, it runs again.
	c, s := importing(), arriving()
	s.was, s.fails, s.fault = teammodel.TeamOfFile{OrganizationID: acme, TeamID: core, Member: true}, "add", addon.ErrNotFound
	if _, _, err := c.ImportTeam(t.Context(), s, aTeam(), stored); !errors.Is(err, ErrMeanwhile) {
		t.Errorf("out of the team meanwhile: %v", err)
	}
	c, s = importing(), arriving()
	if _, _, err := c.ImportTeam(t.Context(), s, aTeam(), nil); !errors.Is(err, ErrMeanwhile) {
		t.Errorf("a skill without its files: %v", err)
	}
	c, s = importing(), arriving()
	c.users = errDown
	if _, err := c.CheckTeam(t.Context(), s, aTeam()); !errors.Is(err, errDown) {
		t.Errorf("with no people read: %v", err)
	}
	s.was.TeamID, s.was.Colleagues = core, []int64{bob}
	if _, err := c.CheckTeam(t.Context(), s, aTeam()); !errors.Is(err, errDown) {
		t.Errorf("with no colleagues read: %v", err)
	}
	c, s = importing(), arriving()
	c.part = errDown
	if _, err := c.CheckTeam(t.Context(), s, aTeam()); !errors.Is(err, errDown) {
		t.Errorf("another add-on failing its check: %v", err)
	}
	if _, _, err := c.ImportTeam(t.Context(), s, aTeam(), stored); !errors.Is(err, errDown) {
		t.Errorf("another add-on failing: %v", err)
	}
	// What was stored until then is named, to be deleted.
	c, s = importing(), arriving()
	c.store = errDown
	if stored, err := c.StoreSkills(t.Context(), s, aTeam()); !errors.Is(err, errDown) || len(stored[50]) != 2 {
		t.Errorf("a store that fails: %v, %v", stored, err)
	}
}
