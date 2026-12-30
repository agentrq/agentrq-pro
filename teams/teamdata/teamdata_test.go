// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamdata

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

const me = int64(7)

var (
	errDown = errors.New("down")
	now     = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	before  = now.Add(-48 * time.Hour)
	cutoff  = now.Add(-24 * time.Hour)
	since   = now.Add(-time.Hour)
)

// store keeps what an import writes; the step named fails fails.
type store struct {
	state  teammodel.AccountState
	short  int
	fails  string
	with   error // what fails fails with; errDown when nil
	done   []string
	teams  []teammodel.Team
	first  []teammodel.TeamMember
	from   []teammodel.ImportedTeam
	spaces []teammodel.TeamWorkspace
	shares []teammodel.WorkspaceShare
	docs   []teammodel.PanoDocShare
	acts   []teammodel.TeamManagementActivity
}

func (s *store) step(name string) error {
	s.done = append(s.done, name)
	if s.fails == name {
		if s.with != nil {
			return s.with
		}
		return errDown
	}
	return nil
}

func (s *store) AccountTeams(context.Context, int64, time.Time) (teammodel.AccountTeams, error) {
	return teammodel.AccountTeams{Teams: []teammodel.Team{{ID: 1, Name: "core"}}, Members: map[int64]int{1: 1}}, s.step("read")
}
func (s *store) LockAccount(context.Context, int64) error       { return s.step("lock") }
func (s *store) LockImportedTeams(context.Context, int64) error { return s.step("hold") }
func (s *store) AccountState(context.Context, int64, time.Time) (teammodel.AccountState, error) {
	return s.state, s.step("state")
}
func (s *store) TeamsWithoutPlace(_ context.Context, _ int64, more int) (int, string, error) {
	return min(s.short, more), "Your limit is reached.", s.step("place")
}
func (s *store) AddImportedTeam(_ context.Context, t teammodel.Team, m teammodel.TeamMember, f teammodel.ImportedTeam, a teammodel.TeamManagementActivity) error {
	s.teams, s.first, s.from, s.acts = append(s.teams, t), append(s.first, m), append(s.from, f), append(s.acts, a)
	return s.step("team")
}
func (s *store) AddToTeam(_ context.Context, id, account int64, _ time.Time) error {
	return s.step(fmt.Sprintf("into %d of %d", id, account))
}
func (s *store) AddTeamWorkspace(_ context.Context, w teammodel.TeamWorkspace, a teammodel.TeamManagementActivity) error {
	s.spaces, s.acts = append(s.spaces, w), append(s.acts, a)
	return s.step("workspace")
}
func (s *store) AddShare(_ context.Context, w teammodel.WorkspaceShare, a teammodel.TeamManagementActivity) error {
	s.shares, s.acts = append(s.shares, w), append(s.acts, a)
	return s.step("share")
}
func (s *store) AddDocShare(_ context.Context, d teammodel.PanoDocShare, a teammodel.TeamManagementActivity) error {
	s.docs, s.acts = append(s.docs, d), append(s.acts, a)
	return s.step("doc")
}

// having is a store of an account with the workspaces site and lab, a fork of
// site, and a doc.
func having() *store {
	return &store{state: teammodel.AccountState{
		Workspaces: map[int64]teammodel.OwnWorkspace{100: {ID: 100, Name: "site"}, 101: {ID: 101, Name: "lab"}, 102: {ID: 102, Name: "site-2", ForkOfID: 100}},
		Docs:       map[int64]string{30: "Plan"},
	}}
}

func controller(s *store, most int) *Controller {
	id := int64(1000)
	return New(Params{Reader: s, MaxTeamsPerUser: most, Now: func() time.Time { return now }, NextID: func() int64 { id++; return id }})
}

// core is a team of the file, whose site and lab are 10 and 11 there.
func core() teamentity.AccountTeam {
	return teamentity.AccountTeam{
		ID: 1, Name: " core ", CreatedAt: before, OtherMembers: 2, Invitations: 1,
		Workspaces: []teamentity.AccountTeamWorkspace{
			{ID: 20, Name: "Backend ", Mission: "ship", SelfLearningLoopNote: "learn", CreatedAt: before, Skills: []string{"deploy", "lint"}, GitSync: true},
		},
		Shares: []teamentity.AccountShare{{WorkspaceID: 10, TeamWorkspaceID: 20, CreatedAt: before, Parts: teamentity.SharedParts{Tasks: true}}},
		Docs:   []teamentity.AccountDocShare{{DocID: 30, CreatedAt: before}},
	}
}

func file(teams ...teamentity.AccountTeam) teamentity.AccountDataImport {
	return teamentity.AccountDataImport{AccountID: me, Data: teamentity.AccountData{Teams: teams}, Workspaces: map[int64]int64{10: 100, 11: 101, 12: 102}}
}

func counts(r addon.AccountDataResult) string {
	var out []string
	for _, c := range r.Counts {
		out = append(out, fmt.Sprintf("%s: %d", c.Label, c.N))
	}
	return strings.Join(out, ", ")
}

func says(t *testing.T, r addon.AccountDataResult, want ...string) {
	t.Helper()
	if len(r.Skipped) != len(want) {
		t.Errorf("says %q, want %d of it", r.Skipped, len(want))
		return
	}
	for i, w := range want {
		if !strings.Contains(r.Skipped[i], w) {
			t.Errorf("says %q, want %q", r.Skipped[i], w)
		}
	}
}

func TestExport(t *testing.T) {
	s := having()
	if d, err := controller(s, 0).Export(t.Context(), me); err != nil || len(d.Teams) != 1 || d.Teams[0].Name != "core" || d.Teams[0].OtherMembers != 0 {
		t.Errorf("exported %+v, %v", d, err)
	}
	s.fails = "read"
	if _, err := controller(s, 0).Export(t.Context(), me); !errors.Is(err, errDown) {
		t.Errorf("with no answer: %v", err)
	}
}

// A team comes in with the importer alone, and the check says the same without
// writing.
func TestATeamComesIn(t *testing.T) {
	want := []string{
		`team "core" comes in with you alone: invite again its 2 other members and 1 person with an open invitation`,
		`team "core": its skills are left out, as an export has no skill files: deploy, lint`,
		`team "core": set up Git Sync again for Backend`,
		"if two members of a team both do, there are two teams after it",
	}
	s := having()
	checked, err := controller(s, 0).Check(t.Context(), s, file(core()))
	if err != nil || !slices.Equal(s.done, []string{"hold", "state", "place"}) {
		t.Fatalf("checked with %v: %v", s.done, err)
	}
	s = having()
	r, err := controller(s, 0).Import(t.Context(), s, file(core()))
	if err != nil || !reflect.DeepEqual(r, checked) {
		t.Fatalf("imported %+v, %v, and checked %+v", r, err, checked)
	}
	says(t, r, want...)
	if got := counts(r); got != "Teams: 1, Team workspaces: 1, Workspaces shared with a team: 1, Pano docs shared with a team: 1" {
		t.Error(got)
	}
	if !slices.Equal(s.done, []string{"lock", "hold", "state", "place", "team", "workspace", "share", "doc"}) {
		t.Errorf("did %v", s.done)
	}
	team, member, place, share, doc := s.teams[0], s.first[0], s.spaces[0], s.shares[0], s.docs[0]
	if team.Name != "core" || team.ID == 1 || !team.CreatedAt.Equal(before) || r.IDs[1] != team.ID || s.from[0] != (teammodel.ImportedTeam{UserID: me, FileTeamID: 1, TeamID: team.ID, CreatedAt: now}) {
		t.Errorf("the team is %+v, from %+v", team, s.from[0])
	}
	if member.UserID != me || member.TeamID != team.ID || !member.CreatedAt.Equal(now) {
		t.Errorf("its member is %+v", member)
	}
	if place.Name != "Backend" || place.NameKey != "backend" || place.Mission != "ship" || place.SelfLearningLoopNote != "learn" || place.TeamID != team.ID || place.ID == 20 {
		t.Errorf("its team workspace is %+v", place)
	}
	if share.WorkspaceID != 100 || share.UserID != me || share.TeamID != team.ID || share.TeamWorkspaceID != place.ID || share.HideTasks || !share.HideMemory {
		t.Errorf("the share is %+v", share)
	}
	if doc.DocID != 30 || doc.UserID != me || doc.TeamID != team.ID {
		t.Errorf("the doc's share is %+v", doc)
	}
	if !strings.Contains(s.acts[2].Details, `"workspaceName":"site"`) {
		t.Errorf("the share is recorded as %+v", s.acts[2])
	}
	ids := map[int64]bool{}
	for _, a := range s.acts {
		ids[a.ID] = true
	}
	if len(ids) != 4 {
		t.Errorf("4 records have the ids %v", ids)
	}
}

// What is not the account's here stays out: a workspace or doc it does not
// have, and a fork. The same one twice comes in once.
func TestOnlyTheAccountsOwnIsShared(t *testing.T) {
	c := core()
	c.OtherMembers, c.Invitations, c.Workspaces[0].Skills, c.Workspaces[0].GitSync = 0, 0, nil, false
	c.Shares = append(c.Shares, c.Shares[0], teamentity.AccountShare{WorkspaceID: 12, TeamWorkspaceID: 20}, teamentity.AccountShare{WorkspaceID: 99, TeamWorkspaceID: 20})
	c.Docs = append(c.Docs, c.Docs[0], teamentity.AccountDocShare{DocID: 31})
	s := having()
	r, err := controller(s, 0).Import(t.Context(), s, file(c))
	if err != nil || counts(r) != "Teams: 1, Team workspaces: 1, Workspaces shared with a team: 1, Pano docs shared with a team: 1" || len(s.shares) != 1 || len(s.docs) != 1 {
		t.Errorf("came in as %s, %v", counts(r), err)
	}
	says(t, r, "2 workspaces were shared with it before, and not here", "1 Pano doc was shared with it before, and not here")
}

// Two workspaces of a file may be one here. It is shared once, and with what
// both let the team read.
func TestTwoWorkspacesThatAreOneHere(t *testing.T) {
	c := core()
	c.Shares = []teamentity.AccountShare{
		{WorkspaceID: 10, TeamWorkspaceID: 20, Parts: teamentity.SharedParts{Tasks: true, Memory: true}},
		{WorkspaceID: 13, TeamWorkspaceID: 20, Parts: teamentity.SharedParts{Memory: true}},
		{WorkspaceID: 14, TeamWorkspaceID: 20, Parts: teamentity.SharedParts{Tasks: true}},
	}
	for _, last := range []int{1, 2, 3} {
		in := file(c)
		in.Data.Teams[0].Shares = c.Shares[:last]
		in.Workspaces[13], in.Workspaces[14] = 100, 100
		s := having()
		r, err := controller(s, 0).Import(t.Context(), s, in)
		if err != nil || len(s.shares) != 1 || s.shares[0].WorkspaceID != 100 || s.shares[0].HideTasks != (last > 1) || s.shares[0].HideMemory != (last > 2) || r.Counts[2].N != 1 {
			t.Errorf("%d of them: %+v, %v", last, s.shares, err)
		}
	}
	// One that an earlier file shared is left as it is.
	s := having()
	s.state.Imported, s.state.Shares = map[int64]int64{1: 500}, []teammodel.WorkspaceShare{{TeamID: 500, WorkspaceID: 100}}
	s.state.TeamWorkspaces = []teammodel.TeamWorkspace{{ID: 600, TeamID: 500, NameKey: "backend"}}
	if _, err := controller(s, 0).Import(t.Context(), s, file(c)); err != nil || len(s.shares) != 0 {
		t.Errorf("already shared: %+v, %v", s.shares, err)
	}
}

// The oldest teams take the places there are, and the others are named with
// the reason.
func TestTheLimitsCount(t *testing.T) {
	team := func(id int64, name string, at time.Time) teamentity.AccountTeam {
		return teamentity.AccountTeam{ID: id, Name: name, CreatedAt: at}
	}
	all := file(team(3, "third", since), team(2, "second", before), team(1, "first", before))
	names := func(s *store) (out []string) {
		for _, t := range s.teams {
			out = append(out, t.Name)
		}
		return out
	}
	for name, c := range map[string]struct {
		most, in, short int
		want            []string
		says            []string
	}{
		"room for all":           {4, 1, 0, []string{"first", "second", "third"}, nil},
		"the server's cap":       {3, 1, 0, []string{"first", "second"}, []string{`team "third" is left out, with its projects: a person may be in at most 3 teams`}},
		"past the server's cap":  {3, 9, 0, nil, []string{"first", "second", "third"}},
		"the organization's":     {0, 0, 2, []string{"first"}, []string{`team "second" is left out, with its projects: Your limit is reached.`, `team "third"`}},
		"nothing left of either": {0, 0, 5, nil, []string{"first", "second", "third"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := having()
			s.state.Teams, s.short = c.in, c.short
			r, err := controller(s, c.most).Import(t.Context(), s, all)
			if err != nil || !slices.Equal(names(s), c.want) || len(r.IDs) != len(c.want) {
				t.Errorf("%v came in, want %v: %v", names(s), c.want, err)
			}
			says(t, r, c.says...)
		})
	}
}

// A later file adds what was made since, and leaves the rest as it is.
func TestALaterFile(t *testing.T) {
	was := func() *store {
		s := having()
		s.state.Imported, s.state.Left = map[int64]int64{1: 500, 4: 501}, map[int64]bool{2: true}
		s.state.Names = map[int64]string{500: "core", 501: "ops"}
		s.state.TeamWorkspaces = []teammodel.TeamWorkspace{{ID: 600, TeamID: 500, NameKey: "backend"}, {ID: 601, TeamID: 501, NameKey: "docs"}}
		s.state.Shares = []teammodel.WorkspaceShare{{TeamID: 500, WorkspaceID: 100}, {TeamID: 501, WorkspaceID: 101}}
		s.state.DocShares = []teammodel.PanoDocShare{{TeamID: 500, DocID: 29}, {TeamID: 501, DocID: 30}}
		return s
	}
	in := file(core(), teamentity.AccountTeam{ID: 2, Name: "gone", CreatedAt: before}, teamentity.AccountTeam{ID: 3, Name: "new", CreatedAt: since})
	in.Cutoff = cutoff
	s := was()
	r, err := controller(s, 0).Import(t.Context(), s, in)
	if err != nil || counts(r) != "Teams: 1" || r.Unchanged != 2 || r.IDs[1] != 500 || r.IDs[2] != 0 || !slices.Equal(s.done, []string{"lock", "hold", "state", "place", "team"}) {
		t.Errorf("came in as %+v by %v, %v", r, s.done, err)
	}
	says(t, r, `team "gone" is left out: an earlier file brought it in, and you left or deleted it here`)

	more := core()
	more.Workspaces = append(more.Workspaces, teamentity.AccountTeamWorkspace{ID: 21, Name: "Docs", CreatedAt: since}, teamentity.AccountTeamWorkspace{ID: 22, Name: "Old", CreatedAt: before})
	more.Shares = append(more.Shares, teamentity.AccountShare{WorkspaceID: 11, TeamWorkspaceID: 20, CreatedAt: since}, teamentity.AccountShare{WorkspaceID: 10, TeamWorkspaceID: 21, CreatedAt: since},
		teamentity.AccountShare{WorkspaceID: 11, TeamWorkspaceID: 22, CreatedAt: since})
	more.Docs[0].CreatedAt = since
	in = file(more)
	in.Cutoff = cutoff
	s = was()
	r, err = controller(s, 0).Import(t.Context(), s, in)
	if err != nil || counts(r) != `Team workspaces: 1, Workspaces everybody in the team "core" will see ("lab" with neither tasks nor memory): 1, Pano docs everybody in the team "core" will see ("Plan"): 1` || !slices.Equal(s.done, []string{"lock", "hold", "state", "into 500 of 7", "workspace", "share", "doc"}) {
		t.Errorf("came in as %s by %v, %v", counts(r), s.done, err)
	}
	if s.spaces[0].NameKey != "docs" || s.spaces[0].TeamID != 500 || s.shares[0].TeamWorkspaceID != 600 || s.shares[0].WorkspaceID != 101 {
		t.Errorf("added %+v and %+v", s.spaces, s.shares)
	}
	says(t, r, "1 workspace was shared with it before, and not here")
}

// A file no export wrote is refused with everything that is wrong.
func TestAFileThatIsNone(t *testing.T) {
	bad := func(change func(*teamentity.AccountTeam)) teamentity.AccountTeam {
		c := core()
		change(&c)
		return c
	}
	long := strings.Repeat("ü", 129)
	for want, teams := range map[string][]teamentity.AccountTeam{
		"has no id AgentRQ made":                   {bad(func(c *teamentity.AccountTeam) { c.ID = -1 })},
		"appears twice":                            {core(), core()},
		"a team name is 1 to 128 characters":       {bad(func(c *teamentity.AccountTeam) { c.Name = long })},
		"a team name is one line of text":          {bad(func(c *teamentity.AccountTeam) { c.Name = "a\x00b" })},
		"has no id of its own":                     {bad(func(c *teamentity.AccountTeam) { c.Workspaces[0].ID = 0; c.Shares = nil })},
		"the name of a team workspace is 1 to 128": {bad(func(c *teamentity.AccountTeam) { c.Workspaces[0].Name = long })},
		"holds a NUL character":                    {bad(func(c *teamentity.AccountTeam) { c.Workspaces[0].Mission = "\x00" })},
		`has two team workspaces named "backend"`: {bad(func(c *teamentity.AccountTeam) {
			c.Workspaces = append(c.Workspaces, teamentity.AccountTeamWorkspace{ID: 21, Name: "backend"})
		})},
		"or where it shows there, is not in the file": {bad(func(c *teamentity.AccountTeam) { c.Shares[0].TeamWorkspaceID = 99 })},
		"a Pano doc shared with it has no id":         {bad(func(c *teamentity.AccountTeam) { c.Docs[0].DocID = -1 })},
	} {
		s := having()
		_, err := controller(s, 0).Check(t.Context(), s, file(teams...))
		var refused *addon.Refusal
		if !errors.As(err, &refused) || len(refused.Reasons) != 1 || !strings.Contains(refused.Reasons[0], want) || len(s.done) != 0 {
			t.Errorf("want %q refused: %v", want, err)
		}
	}
}

// Whatever fails ends the import with its error.
func TestAStepThatFails(t *testing.T) {
	for _, step := range []string{"lock", "hold", "state", "place", "team", "workspace", "share", "doc"} {
		s := having()
		s.fails = step
		if _, err := controller(s, 0).Import(t.Context(), s, file(core())); !errors.Is(err, errDown) || s.done[len(s.done)-1] != step {
			t.Errorf("%s: %v after %v", step, err, s.done)
		}
	}
	s := having()
	s.state.Imported, s.fails = map[int64]int64{1: 500}, "into 500 of 7"
	if _, err := controller(s, 0).Import(t.Context(), s, file(core())); !errors.Is(err, errDown) {
		t.Errorf("a team that cannot be held: %v", err)
	}
}

// The server tells nobody of an account that is gone, so nothing else that is
// may read as one: the import runs again.
func TestWhatWentMeanwhileIsNotTheAccount(t *testing.T) {
	for step, account := range map[string]bool{"lock": true, "share": false, "doc": false} {
		s := having()
		s.fails, s.with = step, addon.ErrNotFound
		_, err := controller(s, 0).Import(t.Context(), s, file(core()))
		if errors.Is(err, addon.ErrNotFound) != account || errors.Is(err, ErrMeanwhile) == account {
			t.Errorf("%s gone: %v", step, err)
		}
	}
	if ErrMeanwhile.Error() != "what the import adds to changed meanwhile" {
		t.Errorf("the error reads %q", ErrMeanwhile)
	}
}

// A team no file brought in comes in whole, however old: it had no place
// before, or the account joined it since.
func TestAnOldTeamThatNeverCameIn(t *testing.T) {
	in := file(core())
	in.Cutoff = cutoff
	s := having()
	r, err := controller(s, 0).Import(t.Context(), s, in)
	if err != nil || r.Unchanged != 0 || counts(r) != "Teams: 1, Team workspaces: 1, Workspaces shared with a team: 1, Pano docs shared with a team: 1" {
		t.Errorf("came in as %s, %d unchanged, %v", counts(r), r.Unchanged, err)
	}
}

// A new team workspace alone is something a later file brings.
func TestATeamWorkspaceAloneCounts(t *testing.T) {
	c := core()
	c.Workspaces = append(c.Workspaces, teamentity.AccountTeamWorkspace{ID: 21, Name: "Docs", CreatedAt: since})
	in := file(c)
	in.Cutoff = cutoff
	s := having()
	s.state.Imported = map[int64]int64{1: 500}
	s.state.TeamWorkspaces = []teammodel.TeamWorkspace{{ID: 600, TeamID: 500, NameKey: "backend"}}
	if r, err := controller(s, 0).Import(t.Context(), s, in); err != nil || counts(r) != "Team workspaces: 1" || len(s.spaces) != 1 {
		t.Errorf("came in as %s, %v", counts(r), err)
	}
}

// What everybody in a team that is here sees as soon as it is shared is named,
// by the names here and not the file's, forks and what its agents take from the
// team too. It is also when nobody else is in the team yet.
func TestWhatOthersWillSeeIsNamed(t *testing.T) {
	c := core()
	c.Name = "harmless"
	c.Workspaces[0].CreatedAt = before
	c.Shares = []teamentity.AccountShare{
		{WorkspaceID: 10, TeamWorkspaceID: 20, CreatedAt: since, Parts: teamentity.SharedParts{Tasks: true, Memory: true, TeamMission: true, TeamSelfLearningNote: true, AutoOptInSkills: true}},
		{WorkspaceID: 11, TeamWorkspaceID: 20, CreatedAt: since, Parts: teamentity.SharedParts{Memory: true}},
	}
	c.Docs[0].CreatedAt = since
	in := file(c, teamentity.AccountTeam{ID: 3, Name: "new", CreatedAt: since})
	in.Cutoff = cutoff
	s := having()
	s.state.Imported, s.state.Names = map[int64]int64{1: 500}, map[int64]string{500: "Everybody"}
	s.state.TeamWorkspaces = []teammodel.TeamWorkspace{{ID: 600, TeamID: 500, NameKey: "backend"}}
	want := `Teams: 1, Workspaces everybody in the team "Everybody" will see ("site" with its tasks and memory, its agents taking the team's mission, self-learning note, skills; ` +
		`"site-2", a fork of "site", with its tasks and memory; "lab" with its memory): 3, Pano docs everybody in the team "Everybody" will see ("Plan"): 1`
	checked, err := controller(s, 0).Check(t.Context(), s, in)
	if err != nil || counts(checked) != want {
		t.Errorf("the check says %s, %v", counts(checked), err)
	}
	if r, err := controller(s, 0).Import(t.Context(), s, in); err != nil || counts(r) != want || len(s.shares) != 2 {
		t.Errorf("came in as %s, %v", counts(r), err)
	}
	for want, share := range map[string]teammodel.WorkspaceShare{"its tasks": {HideMemory: true}, "neither tasks nor memory": {HideTasks: true, HideMemory: true}} {
		if got := partsSeen(share); got != want {
			t.Errorf("%+v is seen with %s, want %s", share, got, want)
		}
	}
}

// A fork that comes in is read by the teams its parent is shared with already,
// so it is named, though the file shares nothing.
func TestAForkOfASharedWorkspaceIsNamed(t *testing.T) {
	in := file()
	in.Cutoff = cutoff
	in.Workspaces = map[int64]int64{10: 100, 12: 102, 13: 103}
	s := having()
	s.state.Imported, s.state.Names = map[int64]int64{1: 500}, map[int64]string{500: "Everybody", 501: "Others"}
	s.state.Shares = []teammodel.WorkspaceShare{{TeamID: 500, WorkspaceID: 100, HideMemory: true}}
	for id, at := range map[int64]time.Time{102: since, 103: before, 104: since} { // new, there before, and made here
		s.state.Workspaces[id] = teammodel.OwnWorkspace{ID: id, Name: fmt.Sprint("fork ", id), ForkOfID: 100, CreatedAt: at}
	}
	r, err := controller(s, 0).Check(t.Context(), s, in)
	if want := `Workspaces everybody in the team "Everybody" will see ("fork 102", a fork of "site", with its tasks): 1`; err != nil || counts(r) != want {
		t.Errorf("the check says %s, %v", counts(r), err)
	}
}
