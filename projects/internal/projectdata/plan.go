// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectdata

import (
	"cmp"
	"context"
	"fmt"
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
)

type (
	// teamPlan is a team of the file and what it is here.
	teamPlan struct {
		id       int64
		file     projectentity.AccountTeam
		key      string
		last     int64
		used     map[int64]bool // the numbers its issues have
		projects []*projectPlan
		renamed  []string
	}

	// projectPlan is a project of the file that comes in, or is here already.
	projectPlan struct {
		id int64
		// name is the one it has here.
		name  string
		file  projectentity.AccountProject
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
		file       *projectentity.AccountIssue
		// top is one that is no sub-issue.
		top bool
	}

	// person is somebody of the file in a team.
	person struct {
		team int64
		name string
	}

	// numbered is an issue by its number in a team of the file.
	numbered struct{ team, number int64 }

	// plan is an import being worked out.
	plan struct {
		c       *Controller
		in      projectentity.AccountDataImport
		now     time.Time
		writing bool
		state   projectmodel.AccountState
		// tasksHere are the account's tasks on the issues, once writing.
		tasksHere map[int64]projectmodel.TaskOnIssue
		teamIDs   []int64
		teams     []*teamPlan
		// ids are what the file's projects and milestones became, issues its
		// issues and links its links.
		ids      map[int64]int64
		issues   map[int64]*issuePlan
		byNumber map[numbered]*issuePlan
		links    map[int64]int64
		people   map[person]int64
		rows     projectmodel.AccountRows
		result   addon.AccountDataResult
		// What does not come along, to be said once for all projects.
		led, assigned, tasks, docs, others, capped int
		// unshared are workspaces and docs a team that is here is not shown yet.
		unshared int
	}
)

func (p *plan) skip(format string, args ...any) {
	p.result.Skipped = append(p.result.Skipped, fmt.Sprintf(format, args...))
}

// plan works out what comes in: an *addon.Refusal of the file when it is not
// one an export wrote.
func (c *Controller) plan(ctx context.Context, r Repository, in projectentity.AccountDataImport, writing bool) (*plan, error) {
	if err := check(in.Data); err != nil {
		return nil, err
	}
	p := &plan{
		c: c, in: in, now: c.p.Now().UTC(), writing: writing, ids: map[int64]int64{}, issues: map[int64]*issuePlan{},
		byNumber: map[numbered]*issuePlan{}, links: map[int64]int64{}, people: map[person]int64{},
	}
	// Teams says which of the file's teams stay out, with their projects.
	for _, t := range in.Data.Teams {
		if here, ok := in.Team(t.ID); ok {
			p.teams = append(p.teams, &teamPlan{id: here, file: t, used: map[int64]bool{}})
			p.teamIDs = append(p.teamIDs, here)
		}
	}
	if len(p.teams) == 0 {
		return p, nil
	}
	slices.Sort(p.teamIDs)
	if err := p.read(ctx, r); err != nil {
		return nil, err
	}
	if err := p.choose(ctx, r); err != nil {
		return nil, err
	}
	for _, t := range p.teams {
		p.number(t)
	}
	// Before any issue: its history names those of other projects too.
	for _, t := range p.teams {
		for _, pr := range t.projects {
			p.fillMilestones(t, pr)
		}
	}
	var problems accountdata.Problems
	for _, t := range p.teams {
		for _, pr := range t.projects {
			p.fill(t, pr)
		}
		if p.circle(t) {
			problems.Add("issues of the team %s wait on each other in a circle", t.key)
		}
	}
	if err := problems.Err(); err != nil {
		return nil, err
	}
	p.aim()
	p.say()
	return p, nil
}

// read holds what the import adds to, and reads it.
func (p *plan) read(ctx context.Context, r Repository) (err error) {
	if err := r.LockImportTeams(ctx, p.teamIDs); err != nil {
		return err
	}
	if p.state, err = r.AccountState(ctx, p.in.AccountID, p.teamIDs, p.now); err != nil {
		return err
	}
	for _, o := range p.state.People {
		p.people[person{o.TeamID, o.Name}] = o.ID
	}
	if !p.writing {
		return nil
	}
	var tasks []int64
	for _, t := range p.teams {
		for _, pr := range t.file.Projects {
			for _, i := range pr.Issues {
				for _, task := range i.Tasks {
					tasks = append(tasks, task.ID)
				}
			}
		}
	}
	p.tasksHere, err = r.OwnTasks(ctx, p.in.AccountID, tasks)
	return err
}

// choose settles which projects come in: the oldest first, as many as the
// server's caps and the organization's limit have places for.
func (p *plan) choose(ctx context.Context, r Repository) error {
	here := map[int64]*projectPlan{}
	all, active := map[int64]int{}, map[int64]int{}
	for _, row := range p.state.Projects {
		here[row.ID] = newProjectPlan(row.ID, row.Name)
		all[row.TeamID]++
		if slices.Contains(projectmodel.ActiveProjectStatuses, row.Status) {
			active[row.TeamID]++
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
	for _, t := range p.teams {
		files := slices.Clone(t.file.Projects)
		slices.SortStableFunc(files, func(a, b projectentity.AccountProject) int {
			return cmp.Or(a.Made.At.Compare(b.Made.At), cmp.Compare(a.ID, b.ID))
		})
		for _, f := range files {
			if id, was := p.state.Rows[projectmodel.TeamPlace{TeamID: t.id, ID: f.ID}]; was {
				p.result.Unchanged++
				pr := here[id]
				if pr == nil {
					p.skip("project %q is left out: an earlier file brought it in, and it was deleted here", f.Name)
					continue
				}
				pr.file = f
				t.projects = append(t.projects, pr)
				p.ids[f.ID] = id
				continue
			}
			status := projectmapper.FromProjectStatusEntityToModel(projectentity.ParseProjectStatus(f.Status))
			working := slices.Contains(projectmodel.ActiveProjectStatuses, status)
			caps := p.c.p.Caps
			switch {
			case caps.MaxProjectsPerTeam > 0 && all[t.id] >= caps.MaxProjectsPerTeam:
				p.skip("project %q is left out: a team may have at most %d projects on this server", f.Name, caps.MaxProjectsPerTeam)
				continue
			case working && caps.MaxActiveProjectsPerTeam > 0 && active[t.id] >= caps.MaxActiveProjectsPerTeam:
				p.skip("project %q is left out: a team may have at most %d active projects on this server", f.Name, caps.MaxActiveProjectsPerTeam)
				continue
			}
			all[t.id]++
			if working {
				active[t.id]++
			}
			if status != projectmodel.ProjectStatusArchived {
				places++
			}
			pr := newProjectPlan(p.c.p.NextID(), strings.TrimSpace(f.Name))
			pr.file, pr.isNew = f, true
			t.projects = append(t.projects, pr)
		}
	}
	if places > 0 {
		short, why, err := r.ProjectsWithoutPlace(ctx, p.in.AccountID, slices.Clone(p.teamIDs), places)
		if err != nil {
			return err
		}
		p.leave(short, why)
	}
	for _, t := range p.teams {
		for _, pr := range t.projects {
			p.ids[pr.file.ID] = pr.id
		}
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
	for _, t := range p.teams {
		for _, pr := range t.projects {
			if pr.isNew && projectentity.ParseProjectStatus(pr.file.Status) != projectentity.ProjectStatusArchived {
				counted = append(counted, pr)
			}
		}
	}
	slices.SortStableFunc(counted, func(a, b *projectPlan) int { return a.file.Made.At.Compare(b.file.Made.At) })
	out := map[*projectPlan]bool{}
	for _, pr := range counted[max(len(counted)-short, 0):] {
		out[pr] = true
		p.skip("project %q is left out: %s", pr.file.Name, why)
	}
	for _, t := range p.teams {
		t.projects = slices.DeleteFunc(t.projects, func(pr *projectPlan) bool { return out[pr] })
	}
}

// aim says which project here each trigger of the file makes its issues in. The
// server shows and writes them, and says that the others are left out. One into
// an archived project comes too: archiving keeps a trigger.
func (p *plan) aim() {
	projects := map[int64]*projectPlan{}
	for _, t := range p.teams {
		for _, pr := range t.projects {
			projects[pr.file.ID] = pr
		}
	}
	p.result.Triggers = map[int64]addon.AccountDataTarget{}
	for id, project := range p.in.Triggers {
		if pr := projects[project]; pr != nil {
			p.result.Triggers[id] = addon.AccountDataTarget{ID: pr.id, Name: pr.name}
		}
	}
}

// number gives the team's coming issues their ids and numbers: its number in
// the file while no other issue has it here, the next free one otherwise.
func (p *plan) number(t *teamPlan) {
	key := p.state.Keys[t.id]
	if t.key, t.last = key.IssueKey, max(key.LastNumber, t.file.LastNumber); t.key == "" {
		t.key = t.file.Key
	} else if t.file.Key != "" && t.file.Key != t.key {
		p.skip("the issues of the team %s are %s here: a team keeps the issue key it has", t.file.Key, t.key)
	}
	here := map[int64]projectmodel.Issue{}
	for _, i := range p.state.Issues {
		if i.TeamID == t.id {
			here[i.ID], t.used[i.Number], t.last = i, true, max(t.last, i.Number)
		}
	}
	var taken []*issuePlan
	for _, pr := range t.projects {
		files := make([]*projectentity.AccountIssue, len(pr.file.Issues))
		for n := range files {
			files[n] = &pr.file.Issues[n]
		}
		slices.SortFunc(files, func(a, b *projectentity.AccountIssue) int { return cmp.Compare(a.Number, b.Number) })
		for _, f := range files {
			if id, was := p.state.Rows[projectmodel.TeamPlace{TeamID: t.id, ID: f.ID}]; was {
				p.result.Unchanged++
				if i, there := here[id]; there {
					known := &issuePlan{id: id, number: i.Number, team: t, project: i.ProjectID, top: i.ParentID == 0}
					p.issues[f.ID], p.byNumber[numbered{t.file.ID, f.Number}] = known, known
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
			p.issues[f.ID], p.byNumber[numbered{t.file.ID, f.Number}] = i, i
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
func (p *plan) by(t *teamPlan, ref projectentity.PersonRef) int64 {
	if ref == projectentity.RefAccount {
		return p.in.AccountID
	}
	if ref <= projectentity.RefNobody || int(ref) > len(p.in.Data.People) {
		return 0
	}
	who := person{t.id, issue.OneLine(p.in.Data.People[ref-1])}
	if who.name == "" {
		return 0
	}
	id, has := p.people[who]
	if !has {
		id = p.c.p.NextID()
		p.people[who] = id
		p.rows.People = append(p.rows.People, projectmodel.ImportedPerson{ID: id, TeamID: t.id, Name: who.name})
	}
	return id
}

// member is ref where only a member can be: the account, or nobody, which
// counts in left.
func (p *plan) member(ref projectentity.PersonRef, left *int) int64 {
	if ref == projectentity.RefAccount {
		return p.in.AccountID
	}
	if ref != projectentity.RefNobody {
		*left++
	}
	return 0
}

func (p *plan) at(t time.Time) time.Time { return accountdata.At(t, p.now) }

func (p *plan) atPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	at := p.at(*t)
	return &at
}

// came notes what a row of the file became.
func (p *plan) came(t *teamPlan, fileID, id int64) {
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
		if id, was := p.state.Rows[projectmodel.TeamPlace{TeamID: t.id, ID: m.ID}]; was {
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

// shown is whether the team is shown something of the account's, among those
// it is shown now. Only once writing is that so for sure: Teams' part of the
// import may share it, so the check has it come in, and says so where the
// team is here and is not shown it.
func (p *plan) shown(t *teamPlan, among map[projectmodel.TeamPlace]bool, id int64) bool {
	if among[projectmodel.TeamPlace{TeamID: t.id, ID: id}] {
		return true
	}
	if _, here := p.state.Teams[t.id]; here && !p.writing {
		p.unshared++
	}
	return !p.writing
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
			Priority: projectmapper.FromIssuePriorityEntityToModel(priority), LeadUserID: p.member(f.Lead, &p.led),
			StartDate: projectmapper.FromDayEntityToModel(f.StartDate), TargetDate: projectmapper.FromDayEntityToModel(f.TargetDate), SortOrder: f.SortOrder,
			CreatedByUserID: p.by(t, f.Made.By), CreatedByWorkspaceID: p.in.Workspaces[f.Made.WorkspaceID], Version: 1, CreatedAt: p.at(f.Made.At), UpdatedAt: p.at(f.UpdatedAt),
		})
		p.came(t, f.ID, pr.id)
		if f.OtherWorkspaces > 0 {
			p.others++
		}
	}
	for _, w := range f.Workspaces {
		if !pr.isNew && accountdata.Old(w.At, p.in.Cutoff) {
			continue
		}
		// A fork works for its parent, and two of the file may be one here.
		id := p.state.Parents[p.in.Workspaces[w.ID]]
		if id == 0 || pr.workspaces[id] || !p.shown(t, p.state.SharedWorkspaces, id) || !p.room(len(pr.workspaces), caps.MaxWorkspacesPerProject) {
			continue
		}
		pr.workspaces[id] = true
		p.rows.Workspaces = append(p.rows.Workspaces, projectmodel.ProjectWorkspace{ID: p.c.p.NextID(), TeamID: t.id, ProjectID: pr.id, WorkspaceID: id, UserID: p.in.AccountID, CreatedAt: p.at(w.At)})
	}
	for _, l := range f.Links {
		if !pr.isNew && accountdata.Old(l.Made.At, p.in.Cutoff) {
			continue
		}
		to, ok := p.linkTo(t, l)
		if !ok || pr.links[to.KeyHash] || !p.room(len(pr.links), caps.MaxLinksPerProject) {
			continue
		}
		pr.links[to.KeyHash] = true
		p.rows.Links = append(p.rows.Links, projectmodel.ProjectLink{ID: p.c.p.NextID(), TeamID: t.id, ProjectID: pr.id, Kind: to.Kind, Provider: to.Provider, URL: to.URL, TargetID: to.TargetID,
			KeyHash: to.KeyHash, Title: to.Title, UserID: p.by(t, l.Made.By), ByWorkspaceID: p.in.Workspaces[l.Made.WorkspaceID], SortOrder: l.SortOrder, CreatedAt: p.at(l.Made.At)})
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
		CreatorUserID: p.by(t, f.Made.By), CreatedByWorkspaceID: p.in.Workspaces[f.Made.WorkspaceID], AssigneeUserID: p.member(f.Assignee, &p.assigned), WorkerUserID: p.by(t, f.Worker),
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
			} else {
				p.tasks++
			}
			continue
		}
		p.state.Worked[task.ID] = true
		p.rows.IssueTasks = append(p.rows.IssueTasks, projectmodel.IssueTask{TaskID: task.ID, IssueID: i.id, CreatedAt: p.at(task.CreatedAt)})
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
		to.ID, to.TeamID, to.IssueID = p.c.p.NextID(), t.id, i.id
		to.Source = projectmodel.IssueLinkSourceManual
		if l.Auto {
			to.Source = projectmodel.IssueLinkSourceAuto
		}
		if l.FromTaskID > 0 && p.in.HasTask(l.FromTaskID) {
			to.FromTaskID = l.FromTaskID
		}
		to.AddedByUserID, to.ByWorkspaceID, to.RemovedAt, to.CreatedAt = p.by(t, l.Made.By), p.in.Workspaces[l.Made.WorkspaceID], p.atPtr(l.RemovedAt), p.at(l.Made.At)
		p.links[l.ID] = to.ID
		p.rows.IssueLinks = append(p.rows.IssueLinks, to)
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
		p.rows.Activities = append(p.rows.Activities, projectmodel.IssueActivity{TeamID: t.id, IssueID: i.id, ActorUserID: p.by(t, a.Made.By), ByWorkspaceID: p.in.Workspaces[a.Made.WorkspaceID],
			Action: projectmapper.FromIssueActionEntityToModel(a.Action), FromValue: p.value(t, a.Action, a.From), ToValue: p.value(t, a.Action, a.To), CreatedAt: p.at(a.Made.At)})
	}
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
func (p *plan) works(pr *projectPlan, t projectentity.AccountIssueTask) bool {
	if !p.in.HasTask(t.ID) || p.state.Worked[t.ID] {
		return false
	}
	in := p.in.Workspaces[t.WorkspaceID]
	if p.writing {
		in = p.tasksHere[t.ID].WorkspaceID
	}
	return pr.workspaces[p.state.Parents[in]]
}

// value is a history line's from or to here, 0 for what did not come along.
func (p *plan) value(t *teamPlan, a projectentity.IssueAction, v int64) int64 {
	switch a {
	case projectentity.IssueActionStatusChanged:
		return int64(projectmapper.FromIssueStatusEntityToModel(projectentity.IssueStatus(v)))
	case projectentity.IssueActionPriorityChanged:
		return int64(projectmapper.FromIssuePriorityEntityToModel(projectentity.IssuePriority(v)))
	case projectentity.IssueActionAssigneeChanged:
		return p.by(t, projectentity.PersonRef(v))
	case projectentity.IssueActionTaskLinked, projectentity.IssueActionTaskUnlinked:
		if p.in.HasTask(v) {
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
func (p *plan) linkTo(t *teamPlan, l projectentity.AccountLink) (projectmodel.IssueLink, bool) {
	title := issue.OneLine(l.Title)
	if l.DocID != 0 {
		if !p.state.Docs[l.DocID] || !p.shown(t, p.state.SharedDocs, l.DocID) {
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
	if id := max(accountdata.ParseID(found.ID), 0); found.Kind == linkclass.KindTask && p.in.HasTask(id) {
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
		if ws := p.in.Workspaces[in]; ws != 0 && task > 0 && p.in.HasTask(task) {
			return p.c.origin + "/workspaces/" + monoflake.ID(ws).String() + "/tasks/" + found.ID
		}
	case linkclass.KindIssue:
		_, digits, _ := strings.Cut(found.ID, "-")
		number, _ := strconv.ParseInt(digits, 10, 64) // no issue has the 0 of an error
		if i := p.byNumber[numbered{in, number}]; i != nil {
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
	p.result.IDs = map[int64]int64{}
	var late []string
	for _, t := range p.teams {
		for _, pr := range t.projects {
			p.result.IDs[pr.file.ID] = pr.id
			if pr.isNew && accountdata.Old(pr.file.Made.At, p.in.Cutoff) {
				late = append(late, strconv.Quote(pr.name))
			}
		}
		if len(t.renamed) > 0 {
			p.skip("some issue numbers are taken here: %s", accountdata.Names(t.renamed))
		}
	}
	if len(late) > 0 {
		// The server gives no trigger from before the last file.
		p.skip("older than your last import, and in only now: %s. Triggers of that time that create issues there do not come along: make them again here", accountdata.Names(late))
	}
	p.count()
	for _, s := range []struct {
		n    int
		text string
	}{
		{p.led, accountdata.Some(p.led, "project was", "projects were") + " led by somebody else: choose who leads once they are in the team"},
		{p.assigned, accountdata.Some(p.assigned, "issue was", "issues were") + " assigned to somebody else: assign again once they are in the team"},
		{p.others, "on " + accountdata.Some(p.others, "project", "projects") + " workspaces of others worked too: they add theirs again once they are in the team"},
		{p.tasks, accountdata.Some(p.tasks, "open task", "open tasks") + " of yours no longer work on an issue, as the task or its workspace is not there"},
		{p.unshared, accountdata.Some(p.unshared, "workspace or Pano doc is", "workspaces and Pano docs are") + " not shared with the team here: on its projects and issues they come in, with the tasks in them, only if this import shares them too"},
		{p.docs, accountdata.Some(p.docs, "link", "links") + " to a Pano doc that is not yours here, or not shared with the team, stay out"},
		{p.capped, accountdata.Some(p.capped, "issue, milestone, link or workspace is", "issues, milestones, links and workspaces are") + " over what this server allows on one project or issue, and stay out"},
	} {
		if s.n > 0 {
			p.skip("%s", s.text)
		}
	}
}

// count is what comes in. What a team with other people gets is apart, with
// its name here, as they see it at once: a count is always shown, and only so
// many sentences are.
func (p *plan) count() {
	add := func(of func(teamID int64) bool, after string, names bool) {
		var projects, workspaces []string
		var milestones, issues, links int
		for _, r := range p.rows.Projects {
			if of(r.TeamID) {
				projects = append(projects, strconv.Quote(r.Name))
			}
		}
		for _, r := range p.rows.Milestones {
			if of(r.TeamID) {
				milestones++
			}
		}
		for _, r := range p.rows.Issues {
			if of(r.TeamID) {
				issues++
			}
		}
		for _, r := range p.rows.Links {
			if of(r.TeamID) {
				links++
			}
		}
		for _, r := range p.rows.Workspaces {
			if of(r.TeamID) {
				workspaces = append(workspaces, strconv.Quote(p.state.Names[r.WorkspaceID]))
			}
		}
		named := func(list []string) string {
			if !names {
				return after
			}
			slices.Sort(list)
			return after + " (" + strings.Join(slices.Compact(list), ", ") + ")"
		}
		for _, n := range []addon.AccountDataCount{
			{Label: "Projects" + named(projects), N: len(projects)}, {Label: "Milestones" + after, N: milestones}, {Label: "Issues" + after, N: issues},
			{Label: "Links on projects" + after, N: links}, {Label: "Workspaces on projects" + named(workspaces), N: len(workspaces)},
		} {
			if n.N > 0 {
				p.result.Counts = append(p.result.Counts, n)
			}
		}
	}
	add(func(id int64) bool { return !p.state.Peopled[id] }, "", false)
	for _, t := range p.teams {
		if p.state.Peopled[t.id] {
			add(func(id int64) bool { return id == t.id }, fmt.Sprintf(" everybody in the team %q will see", p.state.Teams[t.id]), true)
		}
	}
}
