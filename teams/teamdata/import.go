// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamdata

import (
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

const (
	// maxWorkspaceName is the longest name of a team workspace, in characters.
	maxWorkspaceName = 128
	// maxSkillFiles is how many files of skills a team's file may have: each may
	// be a request to a bucket.
	maxSkillFiles = 10_000
	// toAsk is how many colleagues somebody is told to ask.
	toAsk = 5
)

// accountFirst tells whoever imports a team before their account.
const accountFirst = "It is best to import your account's data first, and then the team. If you bring the team in now, import this same file once more after your account: it adds only what is missing, such as your workspaces, your Pano docs and your tasks on issues."

// ErrMeanwhile is something the import goes by that went after it was read.
// Running the import again answers it.
var ErrMeanwhile = errors.New("changed while the import ran")

type (
	// StoredSkills are the files of the skills an import brings in, as they were
	// put in the store, by the skill's id in the file.
	StoredSkills map[int64][]teammodel.TeamSkillFile

	// skillPlan is a skill that comes into a team workspace.
	skillPlan struct {
		row    teammodel.TeamSkill
		fileID int64
		files  map[string]string
	}

	// importPlan is a team's import being worked out.
	importPlan struct {
		c     *Controller
		in    teamentity.TeamDataImport
		now   time.Time
		org   int64
		state teammodel.ImportState
		id    int64
		// name is the team's here, and isNew that it is made.
		name  string
		isNew bool
		// me is who the account is in the file, 0 for nobody.
		me int64
		// mine are the account's workspaces here by their ids in the file, and
		// seen and docs those of its workspaces, whose tasks, and its Pano docs,
		// that the team sees after the import.
		mine       map[int64]int64
		seen, docs map[int64]bool

		workspaces []teammodel.TeamWorkspace
		skills     []skillPlan
		rows       []teammodel.ImportedRow
		shares     []teammodel.WorkspaceShare
		docShares  []teammodel.PanoDocShare
		// addresses are whose each is, of those in the team and in the
		// organization; linked are the accounts of the file's members who joined
		// with theirs, and work what came in of the others.
		addresses map[string]address
		linked    map[int64]int64
		work      map[int64]teamentity.ImportedWork
		// invitees are those the team may invite afterwards, and matched how many
		// of them are of the organization.
		invitees []teammodel.ImportedMember
		matched  int
		result   addon.DataFileResult
	}
)

// CheckTeam is what ImportTeam would bring in. It writes nothing.
func (c *Controller) CheckTeam(ctx context.Context, r ImportRepository, in teamentity.TeamDataImport) (addon.DataFileResult, error) {
	p, err := c.plan(ctx, r, in, true)
	if err != nil {
		return addon.DataFileResult{}, err
	}
	if _, err = c.parts(ctx, p, false); err != nil {
		return p.result, err
	}
	p.invite()
	return p.result, nil
}

// ImportTeam brings a team's file in, on r, the import's transaction.
func (c *Controller) ImportTeam(ctx context.Context, r ImportRepository, in teamentity.TeamDataImport, stored StoredSkills) (addon.DataFileResult, teamentity.TeamDataImported, error) {
	none := teamentity.TeamDataImported{}
	// Held first: a team it joins meanwhile counts too.
	if err := r.LockAccount(ctx, in.AccountID); err != nil {
		return addon.DataFileResult{}, none, err
	}
	p, err := c.plan(ctx, r, in, true)
	if err != nil {
		return addon.DataFileResult{}, none, err
	}
	if err := p.write(ctx, r, stored); err != nil {
		return addon.DataFileResult{}, none, meanwhile(err)
	}
	out, err := c.parts(ctx, p, true)
	if err != nil {
		return addon.DataFileResult{}, none, meanwhile(err)
	}
	p.invite()
	out.Matched = p.matched
	if err := r.SaveImportedMembers(ctx, p.invitees); err != nil {
		return addon.DataFileResult{}, none, err
	}
	return p.result, out, r.RecordImport(ctx, teammapper.ToTeamImportedActivityModel(c.p.NextID(), p.now, in.AccountID, out))
}

// meanwhile is err, as something that went meanwhile where it is not there: the
// import is then run again.
func meanwhile(err error) error {
	if errors.Is(err, addon.ErrNotFound) {
		return fmt.Errorf("%w: %v", ErrMeanwhile, err)
	}
	return err
}

// StoreSkills puts the files of the skills that would come in into the store.
// What it answers is stored, however it ends: DropSkills deletes it.
func (c *Controller) StoreSkills(ctx context.Context, r ImportRepository, in teamentity.TeamDataImport) (StoredSkills, error) {
	stored := StoredSkills{}
	p, err := c.plan(ctx, r, in, false)
	if err != nil {
		return stored, err
	}
	for _, s := range p.skills {
		files, err := c.p.StoreSkill(ctx, s.files)
		stored[s.fileID] = files
		if err != nil {
			return stored, err
		}
	}
	return stored, nil
}

// DropSkills deletes what StoreSkills stored.
func (c *Controller) DropSkills(stored StoredSkills) {
	var keys []string
	for _, files := range stored {
		for _, f := range files {
			keys = append(keys, f.StorageID)
		}
	}
	c.p.DropFiles(keys)
}

// plan works out what of the file comes in: an *addon.Refusal when it is not
// one an export wrote, or may not come in. With hold it holds the team and
// counts the places there are, as only the import's transaction may.
func (c *Controller) plan(ctx context.Context, r ImportRepository, in teamentity.TeamDataImport, hold bool) (*importPlan, error) {
	if err := checkTeam(in.Data); err != nil {
		return nil, err
	}
	p := &importPlan{c: c, in: in, now: c.p.Now().UTC(), seen: map[int64]bool{}, docs: map[int64]bool{}, linked: map[int64]int64{}, work: map[int64]teamentity.ImportedWork{}}
	if err := p.find(ctx, r); err != nil {
		return nil, err
	}
	if hold && !p.isNew {
		if err := r.HoldTeam(ctx, p.id); err != nil {
			return nil, meanwhile(err)
		}
	}
	var err error
	if p.state, err = r.ImportState(ctx, in.AccountID, p.id, p.now); err != nil {
		return nil, err
	}
	if err := p.who(ctx); err != nil {
		return nil, err
	}
	if hold && p.isNew {
		if err := p.place(ctx, r); err != nil {
			return nil, err
		}
	}
	p.mine = map[int64]int64{}
	for id := range p.state.Workspaces {
		p.mine[id] = id // a file of this very server
	}
	maps.Copy(p.mine, p.state.Files)
	p.say()
	places := p.places()
	p.share(places)
	p.shareDocs()
	p.count()
	return p, nil
}

// checkTeam holds the file's team to the rules a person's own is.
func checkTeam(d teamentity.TeamData) error {
	var problems accountdata.Problems
	if d.ID <= 0 {
		problems.Add("the team has no id AgentRQ made")
	}
	if _, err := team.CleanName(d.Name); err != nil {
		problems.Add("the team: %v", err)
	}
	members := map[int64]bool{}
	for _, m := range d.Members {
		if m.ID != 0 && members[m.ID] {
			problems.Add("two members of the team have one id")
		}
		members[m.ID] = true
	}
	places, keys := map[int64]bool{}, map[string]bool{}
	for _, w := range d.Workspaces {
		key := teamview.WorkspaceKey(w.Name)
		switch {
		case w.ID <= 0 || places[w.ID]:
			problems.Add("the team workspace %.60q has no id of its own", w.Name)
		case key == "" || utf8.RuneCountInString(strings.TrimSpace(w.Name)) > maxWorkspaceName || utf8.RuneCountInString(key) > maxWorkspaceName:
			problems.Add("the name of a team workspace is 1 to %d characters", maxWorkspaceName)
		case accountdata.HasNUL(w.Name, w.Mission, w.SelfLearningLoopNote):
			problems.Add("the team workspace %.60q holds a NUL character", w.Name)
		case keys[key]:
			problems.Add("two team workspaces are named %.60q", w.Name)
		}
		places[w.ID], keys[key] = true, true
	}
	for _, s := range d.Shares {
		if s.WorkspaceID <= 0 || !places[s.TeamWorkspaceID] {
			problems.Add("a workspace shared with the team, or where it shows there, is not in the file")
		}
	}
	for _, s := range d.Docs {
		if s.DocID <= 0 {
			problems.Add("a Pano doc shared with the team has no id AgentRQ made")
		}
	}
	files, skills := 0, maps.Clone(places) // an id is of one thing
	for _, s := range d.Skills {
		if s.ID <= 0 || skills[s.ID] || !places[s.TeamWorkspaceID] {
			problems.Add("the skill %.60q has no id, or no team workspace, of its own", s.Name)
		}
		skills[s.ID] = true
		files += len(s.Files)
	}
	if files > maxSkillFiles {
		problems.Add("its skills have %d files, and an import takes at most %d", files, maxSkillFiles)
	}
	return problems.Err()
}

// find is which team here the file's is: the one it became for the account's
// organization, or a new one. Somebody who is not in that team is refused, and
// told whom to ask, when colleagues are in it; when nobody is, or it is gone,
// the file makes a new one. Of a team another organization made of the file
// nothing is said.
func (p *importPlan) find(ctx context.Context, r ImportRepository) error {
	was, err := r.TeamOfFile(ctx, p.in.AccountID, p.in.Data.ID)
	if err != nil {
		return err
	}
	p.org = was.OrganizationID
	if was.Member {
		p.id, p.name = was.TeamID, was.Name
		return nil
	}
	if len(was.Colleagues) > 0 {
		names, err := p.c.names(ctx, was.Colleagues[:min(len(was.Colleagues), toAsk)])
		if err != nil {
			return err
		}
		var problems accountdata.Problems
		problems.Add("somebody of your organization has imported this team already; ask to be invited to it: %s", strings.Join(names, ", "))
		return problems.Err()
	}
	// Checked: it is a name.
	p.name, _ = team.CleanName(p.in.Data.Name)
	p.id, p.isNew = p.c.p.NextID(), true
	return nil
}

// names are those of accounts, or their address where they have none.
func (c *Controller) names(ctx context.Context, ids []int64) ([]string, error) {
	found, err := c.p.Users(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		if u := found[id]; u.Name != "" || u.Email != "" {
			name := u.Name
			if name == "" {
				name = u.Email
			}
			out = append(out, name)
		}
	}
	return out, nil
}

// place refuses a new team there is no place for.
func (p *importPlan) place(ctx context.Context, r ImportRepository) error {
	var problems accountdata.Problems
	if most := p.c.p.MaxTeamsPerUser; most > 0 && p.state.Teams >= most {
		problems.Add("a person may be in at most %d teams on this server; leave one first", most)
		return problems.Err()
	}
	short, why, err := r.TeamsWithoutPlace(ctx, p.in.AccountID, 1)
	if err != nil {
		return err
	}
	if short > 0 {
		problems.Add("there is no place for one more team: %s", why)
	}
	return problems.Err()
}

func (p *importPlan) skip(format string, args ...any) {
	p.result.Skipped = append(p.result.Skipped, fmt.Sprintf(format, args...))
}

func (p *importPlan) show(label string, items ...string) {
	if len(items) > 0 {
		p.result.Shown = append(p.result.Shown, addon.DataList{Label: label, Items: items})
	}
}

// say is which team the file goes into, who the account is in it, and who is
// not in the team here.
func (p *importPlan) say() {
	if p.isNew {
		p.show("Team", fmt.Sprintf("%q, a new team with you alone in it", p.name))
	} else {
		p.show("Team", fmt.Sprintf("%q, which is here already with %s: they see at once what comes in", p.name, accountdata.Some(len(p.state.MemberIDs), "member", "members")))
	}
	others := 0
	for _, m := range p.in.Data.Members {
		if m.ID == p.me && p.me != 0 {
			p.show("You in this file", fmt.Sprintf("%q: what they made is yours here, and so is what they lead or are to do", m.Name))
			continue
		}
		others++
	}
	if p.me == 0 {
		p.result.Notes = append(p.result.Notes, addon.DataNote{Text: "Nobody in this file has the address you sign in with. What is in it stays under the names it has, and nothing in it is yours."})
	}
	if p.isNew && others > 0 {
		p.skip("%s: nobody comes in with a file, so invite them to the team: its members page lists them for 30 days", accountdata.Some(others, "other member", "other members"))
	}
	if n := p.in.Data.Invitations; p.isNew && n > 0 {
		p.skip("%s: the file does not say to whom", accountdata.Some(n, "open invitation", "open invitations"))
	}
}

// places plans the team workspaces with their skills, and answers what each is
// here. One that an earlier file brought in, or of that name in the team, stays
// as it is, and one that was deleted here stays out, which is 0.
func (p *importPlan) places() map[int64]int64 {
	there, taken, skills := map[string]int64{}, map[int64]map[string]int64{}, map[int64]int{}
	still := map[int64]bool{}
	for _, w := range p.state.TeamWorkspaces {
		there[w.NameKey], still[w.ID] = w.ID, true
	}
	came := func(fileID, id int64) {
		p.rows = append(p.rows, teammodel.ImportedRow{TeamID: p.id, FileID: fileID, RowID: id})
	}
	have := func(place int64, name string, id int64) {
		if taken[place] == nil {
			taken[place] = map[string]int64{}
		}
		taken[place][name] = id
		skills[place]++
	}
	for _, s := range p.state.Skills {
		have(s.TeamWorkspaceID, s.Name, s.ID)
	}
	places, called := map[int64]int64{}, map[int64]string{}
	for _, w := range p.in.Data.Workspaces {
		key, name := teamview.WorkspaceKey(w.Name), strings.TrimSpace(w.Name)
		called[w.ID] = name
		if id, was := p.state.Rows[w.ID]; was {
			p.result.Unchanged++
			if still[id] {
				places[w.ID] = id
			} else {
				p.skip("the team workspace %q is left out: an earlier file brought it in, and it was deleted here", name)
			}
			continue
		}
		if id, has := there[key]; has {
			places[w.ID] = id
			came(w.ID, id)
			p.result.Unchanged++
			continue
		}
		id := p.c.p.NextID()
		places[w.ID] = id
		came(w.ID, id)
		p.workspaces = append(p.workspaces, teammodel.TeamWorkspace{
			ID: id, TeamID: p.id, Name: name, NameKey: key, Version: 1,
			Mission: w.Mission, SelfLearningLoopNote: w.SelfLearningLoopNote, CreatedAt: accountdata.At(w.CreatedAt, p.now), UpdatedAt: p.now,
		})
		p.text("Mission of a team workspace", name, w.Mission)
		p.text("Self-learning note of a team workspace", name, w.SelfLearningLoopNote)
		if w.GitSync {
			p.skip("Git Sync of the team workspace %q: set it up again", name)
		}
	}
	names := make([]string, len(p.workspaces))
	for i, w := range p.workspaces {
		names[i] = strconv.Quote(w.Name)
	}
	p.show("Team workspaces that come in", names...)
	for _, s := range p.in.Data.Skills {
		place := places[s.TeamWorkspaceID]
		if _, was := p.state.Rows[s.ID]; was || place == 0 {
			p.result.Unchanged++
			continue
		}
		name, description, err := p.c.p.CheckSkill(s.Name, s.Files)
		switch most := p.c.p.MaxSkills(); {
		case err != nil:
			p.skip("the skill %.60q of %q: %v", s.Name, called[s.TeamWorkspaceID], err)
			continue
		case taken[place][name] != 0:
			came(s.ID, taken[place][name])
			p.result.Unchanged++
			continue
		case most > 0 && skills[place] >= most:
			p.skip("the skill %q of %q: a team workspace may have at most %d", name, called[s.TeamWorkspaceID], most)
			continue
		}
		id := p.c.p.NextID()
		have(place, name, id)
		came(s.ID, id)
		p.skills = append(p.skills, skillPlan{fileID: s.ID, files: s.Files, row: teammodel.TeamSkill{
			ID: id, CreatedAt: accountdata.At(s.CreatedAt, p.now), UpdatedAt: p.now, TeamWorkspaceID: place, Name: name, Description: description, SourceType: "manual",
		}})
		for _, path := range slices.Sorted(maps.Keys(s.Files)) {
			p.text("Skill of a team workspace", fmt.Sprintf("%s/%s in %q", name, path, called[s.TeamWorkspaceID]), s.Files[path])
		}
	}
	return places
}

// text shows a text that the team's agents may read by themselves.
func (p *importPlan) text(label, title, text string) {
	if text != "" {
		p.result.Texts = append(p.result.Texts, addon.DataText{Label: label, Title: title, Text: text})
	}
}

// share plans the shares of the account's own workspaces, and of nobody else's.
func (p *importPlan) share(places map[int64]int64) {
	shared := map[int64]bool{}
	for _, s := range p.state.Shares {
		shared[s.WorkspaceID] = true
		if s.UserID == p.in.AccountID && !s.HideTasks {
			p.seen[s.WorkspaceID] = true
		}
	}
	away, others, nowhere, coming := 0, 0, 0, map[int64]int{}
	for _, s := range p.in.Data.Shares {
		// No fork: one is never shared by itself.
		own, here := p.state.Workspaces[p.mine[s.WorkspaceID]]
		switch {
		case !here && (p.me == 0 || s.Owner != p.me):
			others++
		case !here || own.ForkOfID != 0:
			away++
		case !shared[own.ID] && places[s.TeamWorkspaceID] == 0:
			nowhere++
		case !shared[own.ID]:
			shared[own.ID] = true
			coming[own.ID] = len(p.shares)
			p.shares = append(p.shares, teammapper.ToWorkspaceShareModel(p.c.p.NextID(), p.in.AccountID, p.id, places[s.TeamWorkspaceID], own.ID, s.Parts, accountdata.At(s.CreatedAt, p.now), p.now))
		default:
			// Two workspaces of the file that are one here, a fork of the
			// supervisor and it: what either kept back stays back.
			if at, is := coming[own.ID]; is {
				p.shares[at].HideTasks = p.shares[at].HideTasks || !s.Parts.Tasks
				p.shares[at].HideMemory = p.shares[at].HideMemory || !s.Parts.Memory
			}
		}
	}
	var seen []string
	for _, s := range p.shares {
		if !s.HideTasks {
			p.seen[s.WorkspaceID] = true
		}
		seen = append(seen, fmt.Sprintf("%q with %s%s", p.state.Workspaces[s.WorkspaceID].Name, partsSeen(s), taken(s)))
		seen = append(seen, p.forksSeen(s)...)
	}
	p.show("Your workspaces that everybody in the team will see", seen...)
	if away > 0 {
		p.skip("%s of yours shared with the team and not here yet", accountdata.Some(away, "workspace", "workspaces"))
		p.result.Notes = append(p.result.Notes, addon.DataNote{Text: accountFirst})
	}
	if nowhere > 0 {
		p.skip("%s of yours in a team workspace that was deleted here: share it with the team by hand", accountdata.Some(nowhere, "workspace", "workspaces"))
	}
	if others > 0 {
		p.skip("%s of others: each of them connects theirs by importing this file again, once they are in the team and their account's data is here", accountdata.Some(others, "shared workspace", "shared workspaces"))
	}
}

// shareDocs plans the shares of the account's own Pano docs, which keep their
// ids.
func (p *importPlan) shareDocs() {
	shared := map[int64]bool{}
	for _, s := range p.state.DocShares {
		shared[s.DocID] = true
		if s.UserID == p.in.AccountID {
			p.docs[s.DocID] = true
		}
	}
	away := 0
	var titles []string
	for _, s := range p.in.Data.Docs {
		title, mine := p.state.Docs[s.DocID]
		switch {
		case shared[s.DocID]:
		case !mine:
			away++
		default:
			shared[s.DocID], p.docs[s.DocID] = true, true
			titles = append(titles, strconv.Quote(title))
			p.docShares = append(p.docShares, teammodel.PanoDocShare{ID: p.c.p.NextID(), TeamID: p.id, DocID: s.DocID, UserID: p.in.AccountID, CreatedAt: accountdata.At(s.CreatedAt, p.now)})
		}
	}
	p.show("Your Pano docs that everybody in the team will see", titles...)
	if away > 0 {
		p.skip("%s that you do not have here: whoever has one can share it, or import this file again", accountdata.Some(away, "shared Pano doc", "shared Pano docs"))
	}
}

// count is how much comes in.
func (p *importPlan) count() {
	teams := 0
	if p.isNew {
		teams = 1
	} else {
		p.result.Unchanged++
	}
	for _, n := range []addon.AccountDataCount{{Label: "Teams", N: teams}, {Label: "Team workspaces", N: len(p.workspaces)}, {Label: "Team skills", N: len(p.skills)},
		{Label: "Workspaces of yours shared with the team", N: len(p.shares)}, {Label: "Pano docs of yours shared with the team", N: len(p.docShares)}} {
		if n.N > 0 {
			p.result.Counts = append(p.result.Counts, n)
		}
	}
}

// parts has the other add-ons bring their parts in, or say what they would.
func (c *Controller) parts(ctx context.Context, p *importPlan, write bool) (teamentity.TeamDataImported, error) {
	out := teamentity.TeamDataImported{TeamID: p.id, New: p.isNew}
	named := map[int64]string{}
	for _, m := range p.in.Data.Members {
		named[m.ID] = m.Name
	}
	for _, o := range p.in.Data.People {
		named[o.ID] = o.Name
	}
	all, err := c.p.ImportParts(ctx, teamentity.TeamDataPartImport{
		AccountID: p.in.AccountID, TeamID: p.id, FileTeamID: p.in.Data.ID, Me: p.me, People: named, Workspaces: p.mine,
		Linked: p.linked, SharedWorkspaces: p.seen, SharedDocs: p.docs, File: p.in.File,
	}, write)
	for _, part := range all {
		out.Projects += part.Projects
		out.Issues += part.Issues
		for id, did := range part.Work {
			p.work[id] = p.work[id].Add(did)
		}
		p.result.Counts = append(p.result.Counts, part.Result.Counts...)
		p.result.Unchanged += part.Result.Unchanged
		p.result.Skipped = append(p.result.Skipped, part.Result.Skipped...)
		p.result.Shown = append(p.result.Shown, part.Result.Shown...)
		p.result.Texts = append(p.result.Texts, part.Result.Texts...)
		p.result.Notes = append(p.result.Notes, part.Result.Notes...)
	}
	return out, err
}

// write stores Teams' own part.
func (p *importPlan) write(ctx context.Context, r ImportRepository, stored StoredSkills) error {
	account := p.in.AccountID
	if p.isNew {
		if err := r.AddImportedTeam(ctx,
			teammodel.Team{ID: p.id, Name: p.name, CreatedAt: accountdata.At(p.in.Data.CreatedAt, p.now), UpdatedAt: p.now},
			teammodel.TeamMember{ID: p.c.p.NextID(), TeamID: p.id, UserID: account, CreatedAt: p.now, UpdatedAt: p.now},
			teammodel.OrganizationTeam{OrganizationID: p.org, FileTeamID: p.in.Data.ID, TeamID: p.id, CreatedAt: p.now},
			teammodel.TeamManagementActivity{ID: p.c.p.NextID(), CreatedAt: p.now}); err != nil {
			return err
		}
	} else if err := r.AddToTeam(ctx, p.id, account, p.now); err != nil {
		return err
	}
	if err := r.AddTeamWorkspaces(ctx, p.workspaces); err != nil {
		return err
	}
	if err := r.AddImportedRows(ctx, p.rows); err != nil {
		return err
	}
	for _, s := range p.skills {
		files, has := stored[s.fileID]
		if !has {
			return fmt.Errorf("%w: a skill comes in that did not when its files were stored", ErrMeanwhile)
		}
		if err := r.AddTeamSkill(ctx, s.row, files); err != nil {
			return err
		}
	}
	for _, s := range p.shares {
		if err := r.AddShare(ctx, s, teammapper.ToWorkspaceSharedActivityModel(p.c.p.NextID(), p.now, p.state.Workspaces[s.WorkspaceID].Name, s)); err != nil {
			return err
		}
	}
	for _, s := range p.docShares {
		if err := r.AddDocShare(ctx, s, teammodel.TeamManagementActivity{ID: p.c.p.NextID(), CreatedAt: p.now}); err != nil {
			return err
		}
	}
	return nil
}

// forksSeen names the forks of a shared workspace, which are read with it
// though nobody shares them.
func (p *importPlan) forksSeen(s teammodel.WorkspaceShare) (out []string) {
	for _, id := range slices.Sorted(maps.Keys(p.state.Workspaces)) {
		if w := p.state.Workspaces[id]; w.ForkOfID == s.WorkspaceID {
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
