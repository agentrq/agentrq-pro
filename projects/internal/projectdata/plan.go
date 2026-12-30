// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectdata

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/projects/internal/issue"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

type (
	// teamPlan is a team of the file and what it is here.
	teamPlan struct {
		id       int64
		file     projectentity.TeamData
		key      string
		last     int64
		used     map[int64]bool // the numbers its issues have
		projects []*projectPlan
		// known are its issues that are here already.
		known   []knownIssue
		renamed []string
	}

	// knownIssue is an issue of the file that is here already, on the project
	// it has there.
	knownIssue struct {
		id   int64
		on   *projectPlan
		file *projectentity.DataIssue
	}

	// projectPlan is a project of the file that comes in, or is here already.
	projectPlan struct {
		id int64
		// name is the one it has here.
		name  string
		file  projectentity.DataProject
		isNew bool
		// links are the keys of its links, workspaces those that work on it,
		// and milestones the ids of its own.
		links      map[int64]bool
		workspaces map[int64]bool
		milestones map[int64]bool
		issues     int
		coming     []*issuePlan
	}

	// issuePlan is an issue of the file that comes in, or, without file, one
	// that is here already.
	issuePlan struct {
		id, number int64
		team       *teamPlan
		project    int64
		file       *projectentity.DataIssue
		// top is one that is no sub-issue.
		top bool
	}

	// plan is an import being worked out.
	plan struct {
		c     *Controller
		in    projectentity.TeamDataImport
		now   time.Time
		state projectmodel.ImportState
		// tasksHere are those of the account's own tasks that the file names.
		tasksHere map[int64]projectmodel.TaskOnIssue
		team      *teamPlan
		// ids are what the file's projects and milestones became, issues its
		// issues and links its links.
		ids        map[int64]int64
		issues     map[int64]*issuePlan
		byNumber   map[int64]*issuePlan
		links      map[int64]int64
		linked     map[int64]map[int64]bool // the keys of what issues here link to
		linkedDocs int                      // links to docs that issues here get
		people     map[int64]int64          // by their id in the file
		// theirs is how much came in of each of them, by the same.
		theirs map[int64]teamentity.ImportedWork
		rows   projectmodel.TeamRows
		result addon.DataFileResult
		// What does not come along, to be said once for all projects.
		led, assigned, tasks, docs, others, away, capped int
		// working are the account's workspaces that go on on a project, both by
		// name.
		working []string
	}
)

func (p *plan) skip(format string, args ...any) {
	p.result.Skipped = append(p.result.Skipped, fmt.Sprintf(format, args...))
}

// plan works out what comes in: an *addon.Refusal of the file when it is not
// one an export wrote.
func (c *Controller) plan(ctx context.Context, r Repository, in projectentity.TeamDataImport, hold bool) (*plan, error) {
	if err := check(in.Data); err != nil {
		return nil, err
	}
	p := &plan{
		c: c, in: in, now: c.p.Now().UTC(), ids: map[int64]int64{}, issues: map[int64]*issuePlan{},
		byNumber: map[int64]*issuePlan{}, links: map[int64]int64{}, people: map[int64]int64{}, theirs: map[int64]teamentity.ImportedWork{},
		team: &teamPlan{id: in.TeamID, file: in.Data, used: map[int64]bool{}},
	}
	if err := p.read(ctx, r, hold); err != nil {
		return nil, err
	}
	if err := p.choose(ctx, r); err != nil {
		return nil, err
	}
	t := p.team
	p.number(t)
	// Before any issue: its history names those of other projects too.
	for _, pr := range t.projects {
		p.fillMilestones(t, pr)
	}
	for _, pr := range t.projects {
		p.fill(t, pr)
	}
	for _, k := range t.known {
		p.connect(k)
	}
	if p.circle(t) {
		var problems accountdata.Problems
		problems.Add("issues of the team %s wait on each other in a circle", t.key)
		return nil, problems.Err()
	}
	p.say()
	return p, nil
}

// read holds what the import adds to, and reads it: with hold the account's
// tasks too, so that what an issue has of them is true as it is written.
func (p *plan) read(ctx context.Context, r Repository, hold bool) (err error) {
	if err := r.LockImportTeam(ctx, p.in.TeamID); err != nil {
		return err
	}
	if p.state, err = r.ImportState(ctx, p.in.AccountID, p.in.TeamID); err != nil {
		return err
	}
	for _, o := range p.state.People {
		p.people[o.FileID] = o.ID
	}
	p.linked = map[int64]map[int64]bool{}
	for _, l := range p.state.IssueLinks {
		if p.linked[l.IssueID] == nil {
			p.linked[l.IssueID] = map[int64]bool{}
		}
		p.linked[l.IssueID][l.KeyHash] = true
	}
	p.tasksHere, err = r.OwnTasks(ctx, p.in.AccountID, tasksNamed(p.in.Data), hold)
	return err
}

// tasksNamed are the tasks a file names, on an issue, in its history and by a
// link.
func tasksNamed(d projectentity.TeamData) []int64 {
	named := map[int64]bool{}
	links := func(all []projectentity.DataLink) {
		for _, l := range all {
			named[l.FromTaskID] = true
			if found, _ := linkclass.Classify(l.URL, "", originOf(l.URL)); found.Kind == linkclass.KindTask {
				named[accountdata.ParseID(found.ID)] = true
			}
		}
	}
	for _, pr := range d.Projects {
		links(pr.Links)
		for _, i := range pr.Issues {
			links(i.Links)
			for _, t := range i.Tasks {
				named[t.ID] = true
			}
			for _, a := range i.History {
				if a.Action == projectentity.IssueActionTaskLinked || a.Action == projectentity.IssueActionTaskUnlinked {
					named[a.From], named[a.To] = true, true
				}
			}
		}
	}
	out := slices.Sorted(maps.Keys(named))
	return slices.DeleteFunc(out, func(id int64) bool { return id <= 0 })
}

// hasTask is whether the account has the task here.
func (p *plan) hasTask(id int64) bool { return p.tasksHere[id].ID != 0 }

// choose settles which projects come in: the oldest first, as many as the
// server's caps and the organization's limit have places for.
func (p *plan) choose(ctx context.Context, r Repository) error {
	t, here := p.team, map[int64]*projectPlan{}
	all, active := 0, 0
	for _, row := range p.state.Projects {
		here[row.ID] = newProjectPlan(row.ID, row.Name)
		all++
		if slices.Contains(projectmodel.ActiveProjectStatuses, row.Status) {
			active++
		}
	}
	for _, l := range p.state.Links {
		if pr := here[l.ProjectID]; pr != nil {
			pr.links[l.KeyHash] = true
		}
	}
	for _, w := range p.state.Workspaces {
		if pr := here[w.ProjectID]; pr != nil {
			pr.workspaces[w.WorkspaceID] = true
		}
	}
	for _, i := range p.state.Issues {
		if pr := here[i.ProjectID]; pr != nil {
			pr.issues++
		}
	}
	for _, m := range p.state.Milestones {
		if pr := here[m.ProjectID]; pr != nil {
			pr.milestones[m.ID] = true
		}
	}
	places := 0 // how many of the coming ones count
	files := slices.Clone(t.file.Projects)
	slices.SortStableFunc(files, func(a, b projectentity.DataProject) int {
		return cmp.Or(a.Made.At.Compare(b.Made.At), cmp.Compare(a.ID, b.ID))
	})
	for _, f := range files {
		if id, was := p.state.Rows[f.ID]; was {
			p.result.Unchanged++
			pr := here[id]
			if pr == nil {
				p.skip("project %q is left out: an earlier file brought it in, and it was deleted here", f.Name)
				continue
			}
			pr.file = f
			t.projects = append(t.projects, pr)
			continue
		}
		status := projectmapper.FromProjectStatusEntityToModel(projectentity.ParseProjectStatus(f.Status))
		working := slices.Contains(projectmodel.ActiveProjectStatuses, status)
		caps := p.c.p.Caps
		switch {
		case caps.MaxProjectsPerTeam > 0 && all >= caps.MaxProjectsPerTeam:
			p.skip("project %q is left out: a team may have at most %d projects on this server", f.Name, caps.MaxProjectsPerTeam)
			continue
		case working && caps.MaxActiveProjectsPerTeam > 0 && active >= caps.MaxActiveProjectsPerTeam:
			p.skip("project %q is left out: a team may have at most %d active projects on this server", f.Name, caps.MaxActiveProjectsPerTeam)
			continue
		}
		all++
		if working {
			active++
		}
		if status != projectmodel.ProjectStatusArchived {
			places++
		}
		pr := newProjectPlan(p.c.p.NextID(), strings.TrimSpace(f.Name))
		pr.file, pr.isNew = f, true
		t.projects = append(t.projects, pr)
	}
	if places > 0 {
		short, why, err := r.ProjectsWithoutPlace(ctx, p.in.AccountID, p.in.TeamID, places)
		if err != nil {
			return err
		}
		p.leave(short, why)
	}
	for _, pr := range t.projects {
		p.ids[pr.file.ID] = pr.id
	}
	return nil
}

func newProjectPlan(id int64, name string) *projectPlan {
	return &projectPlan{id: id, name: name, links: map[int64]bool{}, workspaces: map[int64]bool{}, milestones: map[int64]bool{}}
}

// leave takes out short of the coming projects that need a place in the
// organization, the newest first.
func (p *plan) leave(short int, why string) {
	var counted []*projectPlan
	for _, pr := range p.team.projects {
		if pr.isNew && projectentity.ParseProjectStatus(pr.file.Status) != projectentity.ProjectStatusArchived {
			counted = append(counted, pr)
		}
	}
	slices.SortStableFunc(counted, func(a, b *projectPlan) int { return a.file.Made.At.Compare(b.file.Made.At) })
	out := map[*projectPlan]bool{}
	for _, pr := range counted[max(len(counted)-short, 0):] {
		out[pr] = true
		p.skip("project %q is left out: %s", pr.file.Name, why)
	}
	p.team.projects = slices.DeleteFunc(p.team.projects, func(pr *projectPlan) bool { return out[pr] })
}

// number gives the team's coming issues their ids and numbers: its number in
// the file while no other issue has it here, the next free one otherwise.
func (p *plan) number(t *teamPlan) {
	key := p.state.Key
	if t.key, t.last = key.IssueKey, max(key.LastNumber, t.file.LastNumber); t.key == "" {
		t.key = t.file.Key
	} else if t.file.Key != "" && t.file.Key != t.key {
		p.skip("the issues of the team %s are %s here: a team keeps the issue key it has", t.file.Key, t.key)
	}
	here := map[int64]projectmodel.Issue{}
	for _, i := range p.state.Issues {
		here[i.ID], t.used[i.Number], t.last = i, true, max(t.last, i.Number)
	}
	var taken []*issuePlan
	for _, pr := range t.projects {
		files := make([]*projectentity.DataIssue, len(pr.file.Issues))
		for n := range files {
			files[n] = &pr.file.Issues[n]
		}
		slices.SortFunc(files, func(a, b *projectentity.DataIssue) int { return cmp.Compare(a.Number, b.Number) })
		for _, f := range files {
			if id, was := p.state.Rows[f.ID]; was {
				p.result.Unchanged++
				if i, there := here[id]; there {
					if i.ProjectID == pr.id {
						t.known = append(t.known, knownIssue{id: id, on: pr, file: f})
					}
					known := &issuePlan{id: id, number: i.Number, team: t, project: i.ProjectID, top: i.ParentID == 0}
					p.issues[f.ID], p.byNumber[f.Number] = known, known
				}
				continue
			}
			if most := p.c.p.Caps.MaxIssuesPerProject; most > 0 && pr.issues >= most {
				p.capped++
				continue
			}
			pr.issues++
			i := &issuePlan{id: p.c.p.NextID(), number: f.Number, team: t, project: pr.id, file: f, top: f.ParentID == 0}
			pr.coming = append(pr.coming, i)
			p.issues[f.ID], p.byNumber[f.Number] = i, i
			if t.used[f.Number] {
				taken = append(taken, i)
				continue
			}
			t.used[f.Number], t.last = true, max(t.last, f.Number)
		}
	}
	for _, i := range taken {
		t.last++
		i.number = t.last
		t.renamed = append(t.renamed, fmt.Sprintf("%s is now %s", projectmapper.IssueIdentifier(t.file.Key, i.file.Number), projectmapper.IssueIdentifier(t.key, i.number)))
	}
	if t.key != key.IssueKey || t.last != key.LastNumber {
		p.rows.Keys = append(p.rows.Keys, projectmodel.TeamKey{TeamID: t.id, IssueKey: t.key, LastNumber: t.last})
	}
}

// by is who made something of the file in a team: the account, somebody by
// their name alone, or nobody.
func (p *plan) by(t *teamPlan, id int64) int64 {
	if id == 0 {
		return 0
	}
	if id == p.in.Me {
		return p.in.AccountID
	}
	if here, has := p.people[id]; has {
		return here
	}
	name := issue.OneLine(p.in.Data.People[id])
	if name == "" {
		return 0
	}
	here := p.c.p.NextID()
	p.people[id] = here
	p.rows.People = append(p.rows.People, projectmodel.ImportedPerson{ID: here, TeamID: t.id, FileID: id, Name: name, UserID: p.in.Linked[id]})
	return here
}

// member is id where only a member can be, on the project or the issue rowID:
// the account, somebody who is linked and in the team, or nobody, which counts
// in left. It waits for whoever joins with their address.
func (p *plan) member(id, rowID int64, left *int) int64 {
	switch id {
	case 0:
		return 0
	case p.in.Me:
		return p.in.AccountID
	}
	did := p.theirs[id]
	did.Chosen++
	p.theirs[id] = did
	if here := p.in.Linked[id]; here != 0 && p.state.Members[here] {
		return here
	}
	*left++
	p.rows.Choices = append(p.rows.Choices, projectmodel.ImportedChoice{RowID: rowID, TeamID: p.team.id, FileID: id})
	return 0
}

// did counts an issue or a line of history of the file as id's, and is who that
// is here.
func (p *plan) did(t *teamPlan, id int64, what teamentity.ImportedWork) int64 {
	if id != 0 && id != p.in.Me {
		p.theirs[id] = p.theirs[id].Add(what)
	}
	return p.by(t, id)
}

// mine is whether id is the account.
func (p *plan) mine(id int64) bool { return id != 0 && id == p.in.Me }

func (p *plan) at(t time.Time) time.Time { return accountdata.At(t, p.now) }

func (p *plan) atPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	at := p.at(*t)
	return &at
}

// came notes what a row of the file became, the first time: a task may be on
// another issue in a later file.
func (p *plan) came(t *teamPlan, fileID, id int64) {
	if _, was := p.state.Rows[fileID]; was {
		return
	}
	p.rows.Imported = append(p.rows.Imported, projectmodel.ImportedRow{TeamID: t.id, FileID: fileID, RowID: id})
}

// room is whether one more fits under a cap, 0 for none; it counts one that
// does not.
func (p *plan) room(have, most int) bool {
	if most > 0 && have >= most {
		p.capped++
		return false
	}
	return true
}

// fillMilestones plans a project's milestones. One an earlier file brought in
// that was deleted here is none.
func (p *plan) fillMilestones(t *teamPlan, pr *projectPlan) {
	for _, m := range pr.file.Milestones {
		if id, was := p.state.Rows[m.ID]; was {
			if pr.milestones[id] {
				p.ids[m.ID] = id
			}
			continue
		}
		if !p.room(len(pr.milestones), p.c.p.Caps.MaxMilestonesPerProject) {
			continue
		}
		id := p.c.p.NextID()
		p.ids[m.ID], pr.milestones[id] = id, true
		p.rows.Milestones = append(p.rows.Milestones, projectmodel.ProjectMilestone{ID: id, TeamID: t.id, ProjectID: pr.id, Name: strings.TrimSpace(m.Name), Description: m.Description,
			TargetDate: projectmapper.FromDayEntityToModel(m.TargetDate), SortOrder: m.SortOrder, Version: 1, CreatedAt: p.at(m.CreatedAt), UpdatedAt: p.at(m.UpdatedAt)})
		p.came(t, m.ID, id)
	}
}

// fill plans a project with what is in it: only what is not there yet, for one
// that is here.
func (p *plan) fill(t *teamPlan, pr *projectPlan) {
	f, caps := pr.file, p.c.p.Caps
	if pr.isNew {
		color, _ := projectentity.ParseProjectColor(f.Color)
		priority, _ := projectentity.ParseIssuePriority(f.Priority)
		p.rows.Projects = append(p.rows.Projects, projectmodel.Project{
			ID: pr.id, TeamID: t.id, Name: pr.name, NameKey: strings.ToLower(pr.name), Summary: strings.TrimSpace(f.Summary), Description: f.Description,
			Icon: strings.TrimSpace(f.Icon), Color: projectmapper.FromProjectColorEntityToModel(color),
			Status:   projectmapper.FromProjectStatusEntityToModel(projectentity.ParseProjectStatus(f.Status)),
			Priority: projectmapper.FromIssuePriorityEntityToModel(priority), LeadUserID: p.member(f.Lead, pr.id, &p.led),
			StartDate: projectmapper.FromDayEntityToModel(f.StartDate), TargetDate: projectmapper.FromDayEntityToModel(f.TargetDate), SortOrder: f.SortOrder,
			CreatedByUserID: p.by(t, f.Made.By), CreatedByWorkspaceID: p.in.Workspaces[f.Made.WorkspaceID], Version: 1, CreatedAt: p.at(f.Made.At), UpdatedAt: p.at(f.UpdatedAt),
		})
		p.came(t, f.ID, pr.id)
		if slices.ContainsFunc(f.Workspaces, func(w projectentity.DataWorkspace) bool { return !p.mine(w.Owner) }) {
			p.others++
		}
	}
	for _, w := range f.Workspaces {
		if _, was := p.state.Rows[w.ID]; was || !p.mine(w.Owner) {
			continue
		}
		// A fork works for its parent, and two of the file may be one here.
		id := p.state.Parents[p.in.Workspaces[w.WorkspaceID]]
		switch {
		case !p.in.SharedWorkspaces[id]:
			p.away++
			continue
		case pr.workspaces[id] || !p.room(len(pr.workspaces), caps.MaxWorkspacesPerProject):
			continue
		}
		pr.workspaces[id] = true
		p.rows.Workspaces = append(p.rows.Workspaces, projectmodel.ProjectWorkspace{ID: p.c.p.NextID(), TeamID: t.id, ProjectID: pr.id, WorkspaceID: id, UserID: p.in.AccountID, CreatedAt: p.at(w.At)})
		p.came(t, w.ID, id)
		p.working = append(p.working, fmt.Sprintf("%q on %q", p.state.Names[id], pr.name))
	}
	for _, l := range f.Links {
		if _, was := p.state.Rows[l.ID]; was {
			continue
		}
		to, ok := p.linkTo(t, l)
		if !ok || pr.links[to.KeyHash] || !p.room(len(pr.links), caps.MaxLinksPerProject) {
			continue
		}
		pr.links[to.KeyHash] = true
		p.rows.Links = append(p.rows.Links, projectmodel.ProjectLink{ID: p.c.p.NextID(), TeamID: t.id, ProjectID: pr.id, Kind: to.Kind, Provider: to.Provider, URL: to.URL, TargetID: to.TargetID,
			KeyHash: to.KeyHash, Title: to.Title, UserID: p.by(t, l.Made.By), ByWorkspaceID: p.in.Workspaces[l.Made.WorkspaceID], SortOrder: l.SortOrder, CreatedAt: p.at(l.Made.At)})
		p.came(t, l.ID, p.rows.Links[len(p.rows.Links)-1].ID)
	}
	for _, i := range pr.coming {
		p.fillIssue(t, pr, i)
	}
}

// fillIssue plans an issue with its tasks, links, blockers and history.
func (p *plan) fillIssue(t *teamPlan, pr *projectPlan, i *issuePlan) {
	f, caps := i.file, p.c.p.Caps
	title := strings.TrimSpace(f.Title)
	priority, _ := projectentity.ParseIssuePriority(f.Priority)
	row := projectmodel.Issue{
		ID: i.id, TeamID: t.id, Number: i.number, ProjectID: pr.id, MilestoneID: p.milestone(pr, f.MilestoneID), Title: title, TitleKey: strings.ToLower(title), Description: f.Description,
		Status:         projectmapper.FromIssueStatusEntityToModel(projectentity.ParseIssueStatus(f.Status)),
		HeldOverStatus: projectmapper.FromIssueStatusEntityToModel(projectentity.ParseIssueStatus(f.HeldOver)),
		ExpiredTasks:   f.DoneTasks, Priority: projectmapper.FromIssuePriorityEntityToModel(priority), SortOrder: f.SortOrder,
		CreatorUserID: p.did(t, f.Made.By, teamentity.ImportedWork{Issues: 1}), CreatedByWorkspaceID: p.in.Workspaces[f.Made.WorkspaceID], AssigneeUserID: p.member(f.Assignee, i.id, &p.assigned), WorkerUserID: p.by(t, f.Worker),
		DueDate: projectmapper.FromDayEntityToModel(f.DueDate), StartedAt: p.atPtr(f.StartedAt), CompletedAt: p.atPtr(f.CompletedAt),
		Version: 1, CreatedAt: p.at(f.Made.At), UpdatedAt: p.at(f.UpdatedAt),
	}
	// A sub-issue is one level deep, in its parent's project.
	if parent := p.issues[f.ParentID]; parent != nil && parent != i && parent.top && parent.project == pr.id {
		row.ParentID = parent.id
	}
	var tasks []projectmodel.TaskOnIssue
	for _, task := range f.Tasks {
		if !p.works(pr, task) {
			if task.Done {
				row.ExpiredTasks++
			} else if p.mine(task.Owner) {
				p.tasks++
			}
			continue
		}
		p.work(i.id, task)
		tasks = append(tasks, p.tasksHere[task.ID])
	}
	follow(&row, tasks)
	p.rows.Issues = append(p.rows.Issues, row)
	p.came(t, f.ID, i.id)

	keys := map[int64]bool{}
	for _, l := range f.Links {
		to, ok := p.linkTo(t, l)
		if !ok || keys[to.KeyHash] || !p.room(len(keys), caps.MaxLinksPerIssue) {
			continue
		}
		keys[to.KeyHash] = true
		p.link(t, i.id, l, to)
	}
	waits := map[int64]bool{i.id: true}
	for _, b := range f.BlockedBy {
		on := p.issues[b.IssueID]
		if on == nil || on.team != t || waits[on.id] || !p.room(len(waits)-1, caps.MaxBlockersPerIssue) {
			continue
		}
		waits[on.id] = true
		p.rows.Blockers = append(p.rows.Blockers, projectmodel.IssueBlocker{IssueID: i.id, BlockerID: on.id, TeamID: t.id, CreatedByUserID: p.by(t, b.Made.By),
			CreatedByWorkspaceID: p.in.Workspaces[b.Made.WorkspaceID], CreatedAt: p.at(b.Made.At)})
	}
	for _, a := range f.History {
		if a.Action == projectentity.IssueActionUnknown {
			continue
		}
		p.rows.Activities = append(p.rows.Activities, projectmodel.IssueActivity{TeamID: t.id, IssueID: i.id, ActorUserID: p.did(t, a.Made.By, teamentity.ImportedWork{Entries: 1}), ByWorkspaceID: p.in.Workspaces[a.Made.WorkspaceID],
			Action: projectmapper.FromIssueActionEntityToModel(a.Action), FromValue: p.value(t, a.Action, a.From), ToValue: p.value(t, a.Action, a.To), CreatedAt: p.at(a.Made.At)})
	}
}

// link plans a link of the file on an issue, which goes to to.
func (p *plan) link(t *teamPlan, issueID int64, l projectentity.DataLink, to projectmodel.IssueLink) {
	to.ID, to.TeamID, to.IssueID = p.c.p.NextID(), t.id, issueID
	to.Source = projectmodel.IssueLinkSourceManual
	if l.Auto {
		to.Source = projectmodel.IssueLinkSourceAuto
	}
	if l.FromTaskID > 0 && p.hasTask(l.FromTaskID) {
		to.FromTaskID = l.FromTaskID
	}
	to.AddedByUserID, to.ByWorkspaceID, to.RemovedAt, to.CreatedAt = p.by(t, l.Made.By), p.in.Workspaces[l.Made.WorkspaceID], p.atPtr(l.RemovedAt), p.at(l.Made.At)
	p.links[l.ID] = to.ID
	p.rows.IssueLinks = append(p.rows.IssueLinks, to)
	p.came(t, l.ID, to.ID)
}

// connect puts the account's tasks, and the links to its Pano docs, that were
// not here, or not in the team, when their issue came in on it. One that was, and
// was taken off it here, stays off, and nothing else of an issue that is here
// changes.
func (p *plan) connect(k knownIssue) {
	keys := p.linked[k.id]
	for _, l := range k.file.Links {
		if _, was := p.state.Rows[l.ID]; was || l.DocID == 0 {
			continue
		}
		if to, ok := p.linkTo(p.team, l); ok && !keys[to.KeyHash] && p.room(len(keys), p.c.p.Caps.MaxLinksPerIssue) {
			if keys == nil {
				keys = map[int64]bool{}
			}
			keys[to.KeyHash] = true
			p.link(p.team, k.id, l, to)
			p.linkedDocs++
		}
	}
	for _, task := range k.file.Tasks {
		_, was := p.state.Rows[task.ID]
		switch {
		case was || p.state.Worked[task.ID]:
		case p.works(k.on, task):
			p.work(k.id, task)
			if p.rows.Connected == nil {
				p.rows.Connected = map[int64]int64{}
			}
			gone := p.rows.Connected[k.id]
			if task.Done {
				gone++ // it was counted as one that is gone
			}
			p.rows.Connected[k.id] = gone
		case !task.Done && p.mine(task.Owner):
			p.tasks++
		}
	}
}

// work puts the account's task on an issue.
func (p *plan) work(issueID int64, task projectentity.DataTask) {
	p.state.Worked[task.ID] = true
	p.rows.IssueTasks = append(p.rows.IssueTasks, projectmodel.IssueTask{TaskID: task.ID, IssueID: issueID, CreatedAt: p.at(task.CreatedAt)})
	p.came(p.team, task.ID, issueID)
}

// follow sets what the issue has of the tasks that came along with it, as they
// are here: one that was open came in blocked, and another's is not here. The
// file's status stands where it was set by hand, or where the tasks left are
// done and the issue is not.
func follow(row *projectmodel.Issue, tasks []projectmodel.TaskOnIssue) {
	over := row.HeldOverStatus
	row.HeldOverStatus = projectmodel.IssueStatusUnknown
	cur, ok := projectmodel.CurrentTask(tasks)
	if !ok {
		return
	}
	row.TaskID, row.WorkerUserID = cur.ID, cur.UserID
	own := row.StatusOfTasks(tasks)
	switch {
	case own == projectmodel.IssueStatusUnknown || own == row.Status:
	case over != projectmodel.IssueStatusUnknown || own == projectmodel.IssueStatusCompleted || own == projectmodel.IssueStatusRejected:
		row.HeldOverStatus = own
	default:
		row.Status, row.CompletedAt = own, nil
	}
}

// milestone is what a milestone of the file is here, 0 for one that is not on
// the project.
func (p *plan) milestone(pr *projectPlan, id int64) int64 {
	for _, m := range pr.file.Milestones {
		if m.ID == id {
			return p.ids[id]
		}
	}
	return 0
}

// works is whether the account's task goes on working on the project's issue:
// it is here, on no issue, and in a workspace that works on the project.
func (p *plan) works(pr *projectPlan, t projectentity.DataTask) bool {
	return p.hasTask(t.ID) && !p.state.Worked[t.ID] && pr.workspaces[p.state.Parents[p.tasksHere[t.ID].WorkspaceID]]
}

// value is a history line's from or to here, 0 for what did not come along.
func (p *plan) value(t *teamPlan, a projectentity.IssueAction, v int64) int64 {
	switch a {
	case projectentity.IssueActionStatusChanged:
		return int64(projectmapper.FromIssueStatusEntityToModel(projectentity.IssueStatus(v)))
	case projectentity.IssueActionPriorityChanged:
		return int64(projectmapper.FromIssuePriorityEntityToModel(projectentity.IssuePriority(v)))
	case projectentity.IssueActionAssigneeChanged:
		return p.by(t, v)
	case projectentity.IssueActionTaskLinked, projectentity.IssueActionTaskUnlinked:
		if p.hasTask(v) {
			return v
		}
		return 0
	case projectentity.IssueActionLinkAdded, projectentity.IssueActionLinkRemoved:
		return p.links[v]
	case projectentity.IssueActionProjectChanged, projectentity.IssueActionMilestoneChanged:
		return p.ids[v]
	}
	if i := p.issues[v]; i != nil && i.team == t {
		return i.id
	}
	return 0
}

// linkTo is where a link of the file goes here, without who added it; false
// for a doc that is not the account's here, or that the team is not shown.
func (p *plan) linkTo(t *teamPlan, l projectentity.DataLink) (projectmodel.IssueLink, bool) {
	title := issue.OneLine(l.Title)
	if l.DocID != 0 {
		if !p.in.SharedDocs[l.DocID] {
			p.docs++
			return projectmodel.IssueLink{}, false
		}
		return projectmodel.IssueLink{Kind: projectmodel.LinkKindPano, Provider: projectmodel.LinkProviderAgentRQ, TargetID: l.DocID,
			KeyHash: linkclass.KeyHash(monoflake.ID(l.DocID).String()), Title: title}, true
	}
	u := l.URL
	if l.Own {
		if u = p.moved(u); u != l.URL {
			// Its title may be what the page was called there, an issue's key.
			if was, _ := linkclass.Classify(l.URL, "", originOf(l.URL)); title == issue.OneLine(was.Label) {
				title = ""
			}
		}
	}
	found, _ := linkclass.Classify(u, title, p.c.origins...)
	if found.Kind == linkclass.KindPano {
		// An export has a doc by its id: this is a page of another account's.
		p.docs++
		return projectmodel.IssueLink{}, false
	}
	out := projectmodel.IssueLink{Kind: projectmapper.FromLinkClassKindToLinkKindModel(found.Kind), Provider: projectmapper.FromLinkClassProviderToLinkProviderModel(found.Provider),
		URL: u, KeyHash: linkclass.KeyHash(found.Key), Title: title}
	if out.Title == "" {
		out.Title = issue.OneLine(found.Label)
	}
	if id := max(accountdata.ParseID(found.ID), 0); found.Kind == linkclass.KindTask && p.hasTask(id) {
		out.TargetID = id
	}
	return out, true
}

// moved is a page of the server that wrote the file on this one, or as it was
// when what it shows did not come along.
func (p *plan) moved(u string) string {
	found, ok := linkclass.Classify(u, "", originOf(u))
	if !ok || found.Provider != linkclass.ProviderAgentRQ || p.c.origin == "" {
		return u
	}
	place, _, _ := strings.Cut(found.Key, "/")
	in := accountdata.ParseID(place)
	switch found.Kind {
	case linkclass.KindTask:
		task := accountdata.ParseID(found.ID)
		if ws := p.in.Workspaces[in]; ws != 0 && task > 0 && p.hasTask(task) {
			return p.c.origin + "/workspaces/" + monoflake.ID(ws).String() + "/tasks/" + found.ID
		}
	case linkclass.KindIssue:
		_, digits, _ := strings.Cut(found.ID, "-")
		number, _ := strconv.ParseInt(digits, 10, 64) // no issue has the 0 of an error
		if i := p.byNumber[number]; i != nil && in == p.in.FileTeamID {
			return p.c.origin + "/teams/" + monoflake.ID(i.team.id).String() + "/issues/" + projectmapper.IssueIdentifier(i.team.key, i.number)
		}
	}
	return u
}

// circle is whether issues that come in wait on each other in one. Only they
// wait on more than before, so none goes through an issue that was here.
func (p *plan) circle(t *teamPlan) bool {
	waits, holds := map[int64]int{}, map[int64][]int64{}
	for _, b := range p.rows.Blockers {
		if b.TeamID == t.id {
			waits[b.IssueID]++
			holds[b.BlockerID] = append(holds[b.BlockerID], b.IssueID)
		}
	}
	var free []int64
	for id := range holds {
		if waits[id] == 0 {
			free = append(free, id)
		}
	}
	for len(free) > 0 {
		id := free[len(free)-1]
		free = free[:len(free)-1]
		for _, w := range holds[id] {
			if waits[w]--; waits[w] == 0 {
				delete(waits, w)
				free = append(free, w)
			}
		}
	}
	return len(waits) > 0
}

// say is what the person approves, and what does not come along.
func (p *plan) say() {
	if len(p.team.renamed) > 0 {
		p.skip("some issue numbers are taken here: %s", accountdata.Names(p.team.renamed))
	}
	p.count()
	for _, s := range []struct {
		n    int
		text string
	}{
		{p.led, accountdata.Some(p.led, "project was", "projects were") + " led by somebody else, who leads again once they join with their address in the file, unless you choose another"},
		{p.assigned, accountdata.Some(p.assigned, "issue was", "issues were") + " assigned to somebody else, who has them again once they join with their address in the file, unless you choose another"},
		{p.others, "on " + accountdata.Some(p.others, "project", "projects") + " workspaces of others worked too, which only they can connect"},
		{p.away, accountdata.Some(p.away, "workspace", "workspaces") + " of yours on a project, not here yet or not shared with the team"},
		{p.tasks, accountdata.Some(p.tasks, "open task", "open tasks") + " of yours on an issue, not here yet or in a workspace that is not on its project"},
		{p.docs, accountdata.Some(p.docs, "link", "links") + " to a Pano doc that is not yours here, or not shared with the team, stay out"},
		{p.capped, accountdata.Some(p.capped, "issue, milestone, link or workspace is", "issues, milestones, links and workspaces are") + " over what this server allows on one project or issue, and stay out"},
	} {
		if s.n > 0 {
			p.skip("%s", s.text)
		}
	}
}

// count is what comes in.
func (p *plan) count() {
	for _, n := range []addon.AccountDataCount{
		{Label: "Projects", N: len(p.rows.Projects)}, {Label: "Milestones", N: len(p.rows.Milestones)}, {Label: "Issues", N: len(p.rows.Issues)},
		{Label: "Links on projects", N: len(p.rows.Links)}, {Label: "Workspaces of yours on projects", N: len(p.rows.Workspaces)}, {Label: "Tasks of yours on issues", N: len(p.rows.IssueTasks)},
		{Label: "Links to your Pano docs on issues that are here", N: p.linkedDocs},
	} {
		if n.N > 0 {
			p.result.Counts = append(p.result.Counts, n)
		}
	}
	names := make([]string, len(p.rows.Projects))
	for i, pr := range p.rows.Projects {
		names[i] = strconv.Quote(pr.Name)
	}
	var people []string
	for _, o := range p.rows.People {
		if o.UserID == 0 {
			people = append(people, o.Name)
		}
	}
	var linked []string
	for _, id := range slices.Sorted(maps.Keys(p.in.Linked)) {
		if did, some := p.theirs[id]; some {
			linked = append(linked, fmt.Sprintf("%q: %s", issue.OneLine(p.in.Data.People[id]), did))
		}
	}
	for _, l := range []addon.DataList{{Label: "Projects that come in", Items: names}, {Label: "Names that come in, of whoever made something", Items: people}, {Label: "Joined before with their address, so what is new of theirs is theirs here", Items: linked}, {Label: "Your workspaces that work on a project again", Items: p.working}} {
		if len(l.Items) > 0 {
			p.result.Shown = append(p.result.Shown, l)
		}
	}
}
