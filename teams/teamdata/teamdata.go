// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teamdata is Teams' section of an account's data export, and its part
// in importing one. The rules:
//
//   - A section holds the teams the account is in, and of what is in them what
//     any member sees: their team workspaces. Of the workspaces and Pano docs
//     shared with them it holds the account's own alone, and of the others in
//     the team only how many they are.
//   - Nobody comes in with a file: whoever imports is a team's only member.
//   - Check and Import make the same plan, so what a person approves is what
//     comes in. Check writes nothing.
//   - A file is whatever somebody uploaded. What it names is looked for among
//     the account's own things, and is left out where it is not there.
package teamdata

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/teams/team"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamview"
)

// maxWorkspaceName is the longest a team workspace's name is, in characters: a
// workspace's.
const maxWorkspaceName = 128

type err string

func (e err) Error() string { return string(e) }

// ErrMeanwhile is an import that found something gone which its plan had
// just read. It is not addon.ErrNotFound, which tells the server that the
// account itself is gone: the import runs again.
const ErrMeanwhile err = "what the import adds to changed meanwhile"

type (
	// Reader is what an export reads.
	Reader interface {
		AccountTeams(ctx context.Context, accountID int64, now time.Time) (teammodel.AccountTeams, error)
	}

	// Repository is what an import reads and writes, in the import's
	// transaction.
	Repository interface {
		LockAccount(ctx context.Context, accountID int64) error
		LockImportedTeams(ctx context.Context, accountID int64) error
		AccountState(ctx context.Context, accountID int64, now time.Time) (teammodel.AccountState, error)
		TeamsWithoutPlace(ctx context.Context, accountID int64, more int) (short int, why string, err error)
		AddImportedTeam(ctx context.Context, team teammodel.Team, first teammodel.TeamMember, from teammodel.ImportedTeam, act teammodel.TeamManagementActivity) error
		AddToTeam(ctx context.Context, teamID, accountID int64, at time.Time) error
		AddTeamWorkspace(ctx context.Context, w teammodel.TeamWorkspace, act teammodel.TeamManagementActivity) error
		AddShare(ctx context.Context, s teammodel.WorkspaceShare, act teammodel.TeamManagementActivity) error
		AddDocShare(ctx context.Context, s teammodel.PanoDocShare, act teammodel.TeamManagementActivity) error
	}

	// Params are what a Controller is made of.
	Params struct {
		Reader Reader
		NextID func() int64
		// MaxTeamsPerUser is how many teams an account may be in; 0 is no cap.
		MaxTeamsPerUser int
		Now             func() time.Time
	}

	// Controller exports and imports an account's teams.
	Controller struct{ p Params }
)

// New is a Controller of p.
func New(p Params) *Controller { return &Controller{p} }

// Export is what the account's file has of its teams.
func (c *Controller) Export(ctx context.Context, accountID int64) (teamentity.AccountData, error) {
	rows, err := c.p.Reader.AccountTeams(ctx, accountID, c.p.Now().UTC())
	if err != nil {
		return teamentity.AccountData{}, err
	}
	return teammapper.FromAccountTeamsModelToEntity(rows), nil
}

// Check is what Import would bring in. It writes nothing.
func (c *Controller) Check(ctx context.Context, r Repository, in teamentity.AccountDataImport) (addon.AccountDataResult, error) {
	p, err := c.plan(ctx, r, in)
	if err != nil {
		return addon.AccountDataResult{}, err
	}
	return p.result, nil
}

// Import brings the section into the account, on r, the import's transaction.
func (c *Controller) Import(ctx context.Context, r Repository, in teamentity.AccountDataImport) (addon.AccountDataResult, error) {
	// Held first: a team it joins meanwhile counts too.
	if err := r.LockAccount(ctx, in.AccountID); err != nil {
		return addon.AccountDataResult{}, err
	}
	p, err := c.plan(ctx, r, in)
	if err != nil {
		return addon.AccountDataResult{}, err
	}
	for _, t := range p.teams {
		err := c.write(ctx, r, p, t)
		if errors.Is(err, addon.ErrNotFound) {
			err = fmt.Errorf("%w: team %d", ErrMeanwhile, t.id)
		}
		if err != nil {
			return addon.AccountDataResult{}, err
		}
	}
	return p.result, nil
}

// write stores what comes into one team.
func (c *Controller) write(ctx context.Context, r Repository, p *plan, t *teamPlan) error {
	account := p.in.AccountID
	act := func() teammodel.TeamManagementActivity {
		return teammodel.TeamManagementActivity{ID: c.p.NextID(), CreatedAt: p.now}
	}
	if t.isNew {
		if err := r.AddImportedTeam(ctx,
			teammodel.Team{ID: t.id, Name: t.name, CreatedAt: t.created, UpdatedAt: p.now},
			teammodel.TeamMember{ID: c.p.NextID(), TeamID: t.id, UserID: account, CreatedAt: p.now, UpdatedAt: p.now},
			teammodel.ImportedTeam{UserID: account, FileTeamID: t.fileID, TeamID: t.id, CreatedAt: p.now}, act()); err != nil {
			return err
		}
	} else if err := r.AddToTeam(ctx, t.id, account, p.now); err != nil {
		return err
	}
	for _, w := range t.workspaces {
		if err := r.AddTeamWorkspace(ctx, w, teammapper.ToTeamWorkspaceCreatedActivityModel(p.now, account, w)); err != nil {
			return err
		}
	}
	for _, s := range t.shares {
		if err := r.AddShare(ctx, s, teammapper.ToWorkspaceSharedActivityModel(c.p.NextID(), p.now, p.state.Workspaces[s.WorkspaceID].Name, s)); err != nil {
			return err
		}
	}
	for _, s := range t.docs {
		if err := r.AddDocShare(ctx, s, act()); err != nil {
			return err
		}
	}
	return nil
}

type (
	// teamPlan is what comes into one team.
	teamPlan struct {
		id, fileID int64
		name       string
		created    time.Time
		isNew      bool
		workspaces []teammodel.TeamWorkspace
		shares     []teammodel.WorkspaceShare
		docs       []teammodel.PanoDocShare
	}

	// plan is an import being worked out.
	plan struct {
		c        *Controller
		in       teamentity.AccountDataImport
		now      time.Time
		state    teammodel.AccountState
		problems accountdata.Problems
		teams    []*teamPlan
		result   addon.AccountDataResult
	}
)

func (p *plan) skip(format string, args ...any) {
	p.result.Skipped = append(p.result.Skipped, fmt.Sprintf(format, args...))
}

// plan works out what comes in: an *addon.Refusal of the file when it is not
// one an export wrote.
func (c *Controller) plan(ctx context.Context, r Repository, in teamentity.AccountDataImport) (*plan, error) {
	p := &plan{c: c, in: in, now: c.p.Now().UTC()}
	p.check(in.Data.Teams)
	if err := p.problems.Err(); err != nil {
		return nil, err
	}
	// Before the organization's row, which counting its places holds, and so
	// that nobody leaves or deletes one the plan adds to. Check goes first in
	// the import's transaction, so it holds them too.
	err := r.LockImportedTeams(ctx, in.AccountID)
	if err != nil {
		return nil, err
	}
	if p.state, err = r.AccountState(ctx, in.AccountID, p.now); err != nil {
		return nil, err
	}
	// The oldest teams first: they come in where there is not room for all.
	all := slices.Clone(in.Data.Teams)
	slices.SortStableFunc(all, func(a, b teamentity.AccountTeam) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	var coming []teamentity.AccountTeam
	for _, t := range all {
		here, imported := p.state.Imported[t.ID]
		switch {
		case imported:
			p.addTo(here, t)
		case p.state.Left[t.ID]:
			p.result.Unchanged++
			p.skip("team %q is left out: an earlier file brought it in, and you left or deleted it here", t.Name)
		default:
			// However old: it may have had no place before, or the account
			// joined it since.
			coming = append(coming, t)
		}
	}
	if coming, err = p.withPlace(ctx, r, coming); err != nil {
		return nil, err
	}
	p.make(coming)
	p.count()
	return p, nil
}

// check holds the file's teams to the rules a person's own are.
func (p *plan) check(teams []teamentity.AccountTeam) {
	seen := map[int64]bool{}
	for _, t := range teams {
		label := fmt.Sprintf("team %q", t.Name)
		if t.ID <= 0 {
			p.problems.Add("%s has no id AgentRQ made", label)
			continue
		}
		if seen[t.ID] {
			p.problems.Add("%s appears twice", label)
		}
		seen[t.ID] = true
		if _, err := team.CleanName(t.Name); err != nil {
			p.problems.Add("%s: %v", label, err)
		}
		places, keys := map[int64]bool{}, map[string]bool{}
		for _, w := range t.Workspaces {
			key := teamview.WorkspaceKey(w.Name)
			switch {
			case w.ID <= 0 || places[w.ID]:
				p.problems.Add("%s: its team workspace %q has no id of its own", label, w.Name)
			case key == "" || utf8.RuneCountInString(strings.TrimSpace(w.Name)) > maxWorkspaceName || utf8.RuneCountInString(key) > maxWorkspaceName:
				p.problems.Add("%s: the name of a team workspace is 1 to %d characters", label, maxWorkspaceName)
			case accountdata.HasNUL(w.Name, w.Mission, w.SelfLearningLoopNote):
				p.problems.Add("%s: its team workspace %q holds a NUL character", label, w.Name)
			case keys[key]:
				p.problems.Add("%s has two team workspaces named %q", label, w.Name)
			}
			places[w.ID], keys[key] = true, true
		}
		for _, s := range t.Shares {
			if s.WorkspaceID <= 0 || !places[s.TeamWorkspaceID] {
				p.problems.Add("%s: a workspace shared with it, or where it shows there, is not in the file", label)
			}
		}
		for _, s := range t.Docs {
			if s.DocID <= 0 {
				p.problems.Add("%s: a Pano doc shared with it has no id AgentRQ made", label)
			}
		}
	}
}

// withPlace is those of teams there is room for, by the server's cap and by
// the organization's limit, and says why the others stay out.
func (p *plan) withPlace(ctx context.Context, r Repository, teams []teamentity.AccountTeam) ([]teamentity.AccountTeam, error) {
	leave := func(room int, why string) {
		if room >= len(teams) {
			return
		}
		for _, t := range teams[max(room, 0):] {
			p.skip("team %q is left out, with its projects: %s", t.Name, why)
		}
		teams = teams[:max(room, 0)]
	}
	if most := p.c.p.MaxTeamsPerUser; most > 0 {
		leave(most-p.state.Teams, fmt.Sprintf("a person may be in at most %d teams on this server.", most))
	}
	if len(teams) == 0 {
		return nil, nil
	}
	short, why, err := r.TeamsWithoutPlace(ctx, p.in.AccountID, len(teams))
	if err != nil {
		return nil, err
	}
	leave(len(teams)-short, why)
	return teams, nil
}

// make plans the teams that come in new, and says what of each does not.
func (p *plan) make(teams []teamentity.AccountTeam) {
	others := false
	for _, t := range teams {
		// Checked: it is a name.
		name, _ := team.CleanName(t.Name)
		tp := &teamPlan{id: p.c.p.NextID(), fileID: t.ID, name: name, created: accountdata.At(t.CreatedAt, p.now), isNew: true}
		p.fill(tp, t, map[string]int64{}, map[int64]bool{}, map[int64]bool{})
		p.teams = append(p.teams, tp)
		p.link(t.ID, tp.id)

		var invite, skills, synced []string
		if t.OtherMembers > 0 {
			others = true
			invite = append(invite, accountdata.Some(t.OtherMembers, "other member", "other members"))
		}
		if t.Invitations > 0 {
			invite = append(invite, accountdata.Some(t.Invitations, "person with an open invitation", "people with an open invitation"))
		}
		for _, w := range t.Workspaces {
			skills = append(skills, w.Skills...)
			if w.GitSync {
				synced = append(synced, w.Name)
			}
		}
		if len(invite) > 0 {
			p.skip("team %q comes in with you alone: invite again its %s", name, strings.Join(invite, " and "))
		}
		if len(skills) > 0 {
			p.skip("team %q: its skills are left out, as an export has no skill files: %s", name, accountdata.Names(skills))
		}
		if len(synced) > 0 {
			p.skip("team %q: set up Git Sync again for %s", name, accountdata.Names(synced))
		}
	}
	if others {
		p.skip("each person who imports gets teams of their own: if two members of a team both do, there are two teams after it. Let one of you bring it in, and invite the others")
	}
}

// addTo plans what the file has for a team that came in with an earlier one:
// what was made since, and is not there yet.
func (p *plan) addTo(id int64, t teamentity.AccountTeam) {
	p.result.Unchanged++
	there, shared, docs := map[string]int64{}, map[int64]bool{}, map[int64]bool{}
	for _, w := range p.state.TeamWorkspaces {
		if w.TeamID == id {
			there[w.NameKey] = w.ID
		}
	}
	for _, s := range p.state.Shares {
		if s.TeamID == id {
			shared[s.WorkspaceID] = true
		}
	}
	for _, s := range p.state.DocShares {
		if s.TeamID == id {
			docs[s.DocID] = true
		}
	}
	tp := &teamPlan{id: id, fileID: t.ID, name: t.Name}
	p.fill(tp, t, there, shared, docs)
	if len(tp.workspaces)+len(tp.shares)+len(tp.docs) > 0 {
		p.teams = append(p.teams, tp)
	}
	p.link(t.ID, id)
}

// link tells the sections after this one what a team of the file is here.
func (p *plan) link(fileID, id int64) {
	if p.result.IDs == nil {
		p.result.IDs = map[int64]int64{}
	}
	p.result.IDs[fileID] = id
}

// fill plans the team workspaces and shares of t. there are the team
// workspaces the team has, by their name's key, and shared and docs what is
// shared with it.
func (p *plan) fill(tp *teamPlan, t teamentity.AccountTeam, there map[string]int64, shared, docs map[int64]bool) {
	// All of a new team comes in.
	old := func(at time.Time) bool { return !tp.isNew && accountdata.Old(at, p.in.Cutoff) }
	places := map[int64]int64{}
	for _, w := range t.Workspaces {
		key := teamview.WorkspaceKey(w.Name)
		id, has := there[key]
		if !has {
			if old(w.CreatedAt) {
				continue
			}
			id = p.c.p.NextID()
			tp.workspaces = append(tp.workspaces, teammodel.TeamWorkspace{
				ID: id, TeamID: tp.id, Name: strings.TrimSpace(w.Name), NameKey: key, Version: 1,
				Mission: w.Mission, SelfLearningLoopNote: w.SelfLearningLoopNote, CreatedAt: accountdata.At(w.CreatedAt, p.now), UpdatedAt: p.now,
			})
		}
		places[w.ID] = id
	}
	away, awayDocs := 0, 0
	here := map[int64]int{}
	for _, s := range t.Shares {
		if old(s.CreatedAt) {
			continue
		}
		// The account's own, and no fork: one is never shared by itself.
		own, mine := p.state.Workspaces[p.in.Workspaces[s.WorkspaceID]]
		place, placed := places[s.TeamWorkspaceID]
		switch {
		case !mine || own.ForkOfID != 0 || !placed:
			away++
		case !shared[own.ID]:
			shared[own.ID] = true
			here[own.ID] = len(tp.shares)
			tp.shares = append(tp.shares, teammapper.ToWorkspaceShareModel(p.c.p.NextID(), p.in.AccountID, tp.id, place, own.ID, s.Parts, accountdata.At(s.CreatedAt, p.now), p.now))
		default:
			// Two workspaces of the file that are one here, a fork of the
			// supervisor and it: what either kept back stays back.
			if at, coming := here[own.ID]; coming {
				tp.shares[at].HideTasks = tp.shares[at].HideTasks || !s.Parts.Tasks
				tp.shares[at].HideMemory = tp.shares[at].HideMemory || !s.Parts.Memory
			}
		}
	}
	for _, s := range t.Docs {
		_, mine := p.state.Docs[s.DocID]
		switch {
		case old(s.CreatedAt) || docs[s.DocID]:
		case !mine:
			awayDocs++
		default:
			docs[s.DocID] = true
			tp.docs = append(tp.docs, teammodel.PanoDocShare{ID: p.c.p.NextID(), TeamID: tp.id, DocID: s.DocID, UserID: p.in.AccountID, CreatedAt: accountdata.At(s.CreatedAt, p.now)})
		}
	}
	if away > 0 {
		p.skip("team %q: %s shared with it before, and not here: share again what you need", tp.name, accountdata.Some(away, "workspace was", "workspaces were"))
	}
	if awayDocs > 0 {
		p.skip("team %q: %s shared with it before, and not here: share again what you need", tp.name, accountdata.Some(awayDocs, "Pano doc was", "Pano docs were"))
	}
}

// count is what the person approves. Of a team that is here already, it names
// what everybody in it reads as soon as it is shared, and the team, by their
// names here, as the file may say others. Not only where somebody else is in
// the team now: they may join before the import runs. It is in a count, as the
// server shows all of those, and only so many sentences.
func (p *plan) count() {
	var teams, workspaces, shares, docs int
	seen, titles := map[int64][]string{}, map[int64][]string{}
	for _, t := range p.teams {
		workspaces += len(t.workspaces)
		if t.isNew {
			teams++
			shares += len(t.shares)
			docs += len(t.docs)
			continue
		}
		for _, s := range t.shares {
			seen[t.id] = append(seen[t.id], fmt.Sprintf("%q with %s%s", p.state.Workspaces[s.WorkspaceID].Name, partsSeen(s), taken(s)))
			seen[t.id] = append(seen[t.id], p.forksSeen(s, func(teammodel.OwnWorkspace) bool { return true })...)
		}
		for _, d := range t.docs {
			titles[t.id] = append(titles[t.id], strconv.Quote(p.state.Docs[d.DocID]))
		}
	}
	// A fork is read where its parent is shared, though nobody shares it.
	came := map[int64]bool{}
	for _, id := range p.in.Workspaces {
		came[id] = true
	}
	for _, s := range p.state.Shares {
		seen[s.TeamID] = append(seen[s.TeamID], p.forksSeen(s, func(w teammodel.OwnWorkspace) bool {
			return came[w.ID] && !accountdata.Old(w.CreatedAt, p.in.Cutoff)
		})...)
	}
	all := []addon.AccountDataCount{{Label: "Teams", N: teams}, {Label: "Team workspaces", N: workspaces}, {Label: "Workspaces shared with a team", N: shares}, {Label: "Pano docs shared with a team", N: docs}}
	here := slices.AppendSeq(slices.Collect(maps.Keys(seen)), maps.Keys(titles))
	slices.Sort(here)
	for _, id := range slices.Compact(here) {
		all = append(all,
			addon.AccountDataCount{Label: fmt.Sprintf("Workspaces everybody in the team %q will see (%s)", p.state.Names[id], strings.Join(seen[id], "; ")), N: len(seen[id])},
			addon.AccountDataCount{Label: fmt.Sprintf("Pano docs everybody in the team %q will see (%s)", p.state.Names[id], strings.Join(titles[id], "; ")), N: len(titles[id])})
	}
	for _, n := range all {
		if n.N > 0 {
			p.result.Counts = append(p.result.Counts, n)
		}
	}
}

// forksSeen names those of the forks of a shared workspace that are which.
func (p *plan) forksSeen(s teammodel.WorkspaceShare, which func(teammodel.OwnWorkspace) bool) (out []string) {
	for _, id := range slices.Sorted(maps.Keys(p.state.Workspaces)) {
		if w := p.state.Workspaces[id]; w.ForkOfID == s.WorkspaceID && which(w) {
			out = append(out, fmt.Sprintf("%q, a fork of %q, with %s", w.Name, p.state.Workspaces[s.WorkspaceID].Name, partsSeen(s)))
		}
	}
	return out
}

// taken is what a shared workspace's agents take from the team, whose other
// members write it; "" for nothing.
func taken(s teammodel.WorkspaceShare) string {
	var from []string
	for _, part := range []struct {
		own  bool
		what string
	}{{s.OwnMission, "mission"}, {s.OwnSelfLearningNote, "self-learning note"}, {s.ManualTeamSkills, "skills"}} {
		if !part.own {
			from = append(from, part.what)
		}
	}
	if len(from) == 0 {
		return ""
	}
	return ", its agents taking the team's " + strings.Join(from, ", ")
}

// partsSeen is what a team reads of a workspace shared with it.
func partsSeen(s teammodel.WorkspaceShare) string {
	switch {
	case !s.HideTasks && !s.HideMemory:
		return "its tasks and memory"
	case !s.HideTasks:
		return "its tasks"
	case !s.HideMemory:
		return "its memory"
	}
	return "neither tasks nor memory"
}
