// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// AccountDataVersion is the shape of the section below. Raise it when a field
// changes its meaning or goes, not when one is added.
const AccountDataVersion = 1

// maxAccountRecords is how many objects and list items a section may hold:
// most are lines of history, some 20 for an issue.
const maxAccountRecords = 1_000_000

// The section as the file has it. Its fields only grow: a file of an older
// server has to be read too.
type (
	accountSection struct {
		People   []string         `json:"people,omitempty"`
		Teams    []accountTeam    `json:"teams,omitempty"`
		Triggers []accountTrigger `json:"triggers,omitempty"`
	}
	accountTeam struct {
		ID         string           `json:"id"`
		IssueKey   string           `json:"issueKey"`
		LastNumber int64            `json:"lastNumber"`
		Projects   []accountProject `json:"projects,omitempty"`
	}
	// accountMade is who made something: "by" is 0 for nobody, -1 for the
	// account the file is of, and from 1 one of the section's people.
	accountMade struct {
		By          int       `json:"by,omitempty"`
		WorkspaceID string    `json:"byWorkspaceId,omitempty"`
		At          time.Time `json:"at"`
	}
	accountProject struct {
		ID              string             `json:"id"`
		Name            string             `json:"name"`
		Summary         string             `json:"summary,omitempty"`
		Description     string             `json:"description,omitempty"`
		Icon            string             `json:"icon,omitempty"`
		Color           string             `json:"color"`
		Status          string             `json:"status"`
		Priority        string             `json:"priority"`
		Lead            int                `json:"lead,omitempty"`
		StartDate       string             `json:"startDate,omitempty"`
		TargetDate      string             `json:"targetDate,omitempty"`
		SortOrder       float64            `json:"sortOrder"`
		Made            accountMade        `json:"made"`
		UpdatedAt       time.Time          `json:"updatedAt"`
		Milestones      []accountMilestone `json:"milestones,omitempty"`
		Links           []accountLink      `json:"links,omitempty"`
		Workspaces      []accountWorkspace `json:"workspaces,omitempty"`
		OtherWorkspaces int                `json:"otherWorkspaces,omitempty"`
		Issues          []accountIssue     `json:"issues,omitempty"`
	}
	accountWorkspace struct {
		ID string    `json:"id"`
		At time.Time `json:"at"`
	}
	accountMilestone struct {
		ID          string    `json:"id"`
		Name        string    `json:"name"`
		Description string    `json:"description,omitempty"`
		TargetDate  string    `json:"targetDate,omitempty"`
		SortOrder   float64   `json:"sortOrder"`
		CreatedAt   time.Time `json:"createdAt"`
		UpdatedAt   time.Time `json:"updatedAt"`
	}
	accountLink struct {
		ID    string `json:"id"`
		DocID string `json:"docId,omitempty"`
		URL   string `json:"url,omitempty"`
		// Own is a page of the server that wrote the file.
		Own        bool        `json:"own,omitempty"`
		Title      string      `json:"title,omitempty"`
		Auto       bool        `json:"auto,omitempty"`
		FromTaskID string      `json:"fromTaskId,omitempty"`
		SortOrder  float64     `json:"sortOrder,omitempty"`
		Made       accountMade `json:"made"`
		RemovedAt  *time.Time  `json:"removedAt,omitempty"`
	}
	accountIssue struct {
		ID          string             `json:"id"`
		Number      int64              `json:"number"`
		MilestoneID string             `json:"milestoneId,omitempty"`
		ParentID    string             `json:"parentId,omitempty"`
		Title       string             `json:"title"`
		Description string             `json:"description,omitempty"`
		Status      string             `json:"status"`
		HeldOver    string             `json:"tasksStatus,omitempty"`
		Priority    string             `json:"priority"`
		SortOrder   float64            `json:"sortOrder"`
		DueDate     string             `json:"dueDate,omitempty"`
		StartedAt   *time.Time         `json:"startedAt,omitempty"`
		CompletedAt *time.Time         `json:"completedAt,omitempty"`
		Assignee    int                `json:"assignee,omitempty"`
		Worker      int                `json:"worker,omitempty"`
		Made        accountMade        `json:"made"`
		UpdatedAt   time.Time          `json:"updatedAt"`
		DoneTasks   int64              `json:"otherDoneTasks,omitempty"`
		Tasks       []accountIssueTask `json:"tasks,omitempty"`
		Links       []accountLink      `json:"links,omitempty"`
		BlockedBy   []accountBlocker   `json:"blockedBy,omitempty"`
		History     []accountActivity  `json:"history,omitempty"`
	}
	accountIssueTask struct {
		ID          string    `json:"id"`
		WorkspaceID string    `json:"workspaceId"`
		Done        bool      `json:"done,omitempty"`
		CreatedAt   time.Time `json:"createdAt"`
	}
	accountBlocker struct {
		IssueID string      `json:"issueId"`
		Made    accountMade `json:"made"`
	}
	// accountActivity is a line of history: from and to are a status, a
	// priority, a person as in accountMade, or an id.
	accountActivity struct {
		Action string `json:"action"`
		accountMade
		From string `json:"from,omitempty"`
		To   string `json:"to,omitempty"`
	}
	accountTrigger struct {
		ID        string    `json:"id"`
		EventID   string    `json:"eventId"`
		ProjectID string    `json:"projectId"`
		Title     string    `json:"title"`
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"createdAt"`
	}
)

// accountActions are the history's actions by the names a section has.
var accountActions = func() map[string]projectentity.IssueAction {
	out := map[string]projectentity.IssueAction{}
	for a := projectentity.IssueActionCreated; a <= projectentity.IssueActionBlocksRemoved; a++ {
		out[a.String()] = a
	}
	return out
}()

// accountValue is a history line's from or to as a section writes it.
func accountValue(a projectentity.IssueAction, v int64) string {
	switch a {
	case projectentity.IssueActionStatusChanged:
		return projectentity.IssueStatus(v).String()
	case projectentity.IssueActionPriorityChanged:
		return projectentity.IssuePriority(v).String()
	case projectentity.IssueActionAssigneeChanged:
		if v == 0 {
			return ""
		}
		return strconv.FormatInt(v, 10)
	}
	return accountdata.FormatID(v)
}

// fromAccountValue reads it back: 0 for what is none.
func fromAccountValue(a projectentity.IssueAction, s string) int64 {
	switch a {
	case projectentity.IssueActionStatusChanged:
		return int64(projectentity.ParseIssueStatus(s))
	case projectentity.IssueActionPriorityChanged:
		p, _ := projectentity.ParseIssuePriority(s)
		return int64(p)
	case projectentity.IssueActionAssigneeChanged:
		n, _ := strconv.ParseInt(s, 10, 32)
		return n
	}
	return max(accountdata.ParseID(s), 0)
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// each is f of every item of list, nil for none.
func each[A, B any](list []A, f func(A) B) []B {
	if len(list) == 0 {
		return nil
	}
	out := make([]B, len(list))
	for i, v := range list {
		out[i] = f(v)
	}
	return out
}

func toAccountMade(m projectentity.AccountMade) accountMade {
	return accountMade{By: int(m.By), WorkspaceID: accountdata.FormatID(m.WorkspaceID), At: m.At.UTC()}
}

func fromAccountMade(m accountMade) projectentity.AccountMade {
	return projectentity.AccountMade{By: projectentity.PersonRef(m.By), WorkspaceID: accountdata.ParseID(m.WorkspaceID), At: m.At}
}

func toAccountLink(l projectentity.AccountLink) accountLink {
	return accountLink{
		ID: accountdata.FormatID(l.ID), DocID: accountdata.FormatID(l.DocID), URL: l.URL, Own: l.Own, Title: l.Title, Auto: l.Auto,
		FromTaskID: accountdata.FormatID(l.FromTaskID), SortOrder: l.SortOrder, Made: toAccountMade(l.Made), RemovedAt: utc(l.RemovedAt),
	}
}

func fromAccountLink(l accountLink) projectentity.AccountLink {
	return projectentity.AccountLink{
		ID: accountdata.ParseID(l.ID), DocID: accountdata.ParseID(l.DocID), URL: l.URL, Own: l.Own, Title: l.Title, Auto: l.Auto,
		FromTaskID: accountdata.ParseID(l.FromTaskID), SortOrder: l.SortOrder, Made: fromAccountMade(l.Made), RemovedAt: l.RemovedAt,
	}
}

// FromAccountDataEntityToSection is the account's section, nil when its teams
// have no project and no key.
func FromAccountDataEntityToSection(d projectentity.AccountData) json.RawMessage {
	if len(d.Teams) == 0 {
		return nil
	}
	out := accountSection{People: d.People, Teams: each(d.Teams, func(t projectentity.AccountTeam) accountTeam {
		return accountTeam{ID: accountdata.FormatID(t.ID), IssueKey: t.Key, LastNumber: t.LastNumber, Projects: each(t.Projects, toAccountProject)}
	}), Triggers: each(d.Triggers, func(t projectentity.AccountTrigger) accountTrigger {
		return accountTrigger{ID: accountdata.FormatID(t.ID), EventID: accountdata.FormatID(t.EventID), ProjectID: accountdata.FormatID(t.ProjectID), Title: t.Title, Body: t.Body, CreatedAt: t.CreatedAt.UTC()}
	})}
	b, _ := json.Marshal(out) // texts, numbers and times of rows: it cannot fail
	return b
}

func toAccountProject(p projectentity.AccountProject) accountProject {
	return accountProject{
		ID: accountdata.FormatID(p.ID), Name: p.Name, Summary: p.Summary, Description: p.Description, Icon: p.Icon, Color: p.Color,
		Status: p.Status, Priority: p.Priority, Lead: int(p.Lead), StartDate: p.StartDate, TargetDate: p.TargetDate,
		SortOrder: p.SortOrder, Made: toAccountMade(p.Made), UpdatedAt: p.UpdatedAt.UTC(),
		Milestones: each(p.Milestones, func(m projectentity.AccountMilestone) accountMilestone {
			return accountMilestone{ID: accountdata.FormatID(m.ID), Name: m.Name, Description: m.Description, TargetDate: m.TargetDate,
				SortOrder: m.SortOrder, CreatedAt: m.CreatedAt.UTC(), UpdatedAt: m.UpdatedAt.UTC()}
		}),
		Links: each(p.Links, toAccountLink), Workspaces: each(p.Workspaces, func(w projectentity.AccountWorkspace) accountWorkspace {
			return accountWorkspace{ID: accountdata.FormatID(w.ID), At: w.At.UTC()}
		}), OtherWorkspaces: p.OtherWorkspaces,
		Issues: each(p.Issues, toAccountIssue),
	}
}

func toAccountIssue(i projectentity.AccountIssue) accountIssue {
	return accountIssue{
		ID: accountdata.FormatID(i.ID), Number: i.Number, MilestoneID: accountdata.FormatID(i.MilestoneID), ParentID: accountdata.FormatID(i.ParentID),
		Title: i.Title, Description: i.Description, Status: i.Status, HeldOver: i.HeldOver, Priority: i.Priority, SortOrder: i.SortOrder,
		DueDate: i.DueDate, StartedAt: utc(i.StartedAt), CompletedAt: utc(i.CompletedAt), Assignee: int(i.Assignee), Worker: int(i.Worker),
		Made: toAccountMade(i.Made), UpdatedAt: i.UpdatedAt.UTC(), DoneTasks: i.DoneTasks,
		Tasks: each(i.Tasks, func(t projectentity.AccountIssueTask) accountIssueTask {
			return accountIssueTask{ID: accountdata.FormatID(t.ID), WorkspaceID: accountdata.FormatID(t.WorkspaceID), Done: t.Done, CreatedAt: t.CreatedAt.UTC()}
		}),
		Links: each(i.Links, toAccountLink),
		BlockedBy: each(i.BlockedBy, func(b projectentity.AccountBlocker) accountBlocker {
			return accountBlocker{IssueID: accountdata.FormatID(b.IssueID), Made: toAccountMade(b.Made)}
		}),
		History: each(i.History, func(a projectentity.AccountActivity) accountActivity {
			return accountActivity{Action: a.Action.String(), accountMade: toAccountMade(a.Made), From: accountValue(a.Action, a.From), To: accountValue(a.Action, a.To)}
		}),
	}
}

// FromSectionToAccountDataImportEntity reads a section being imported, an
// *addon.Refusal when it is not one. An id that is none reads as -1, and a
// line of history of an unknown kind as one of none.
func FromSectionToAccountDataImportEntity(in addon.AccountDataImport) (projectentity.AccountDataImport, error) {
	var s accountSection
	if err := accountdata.Read("projects", in.Data, maxAccountRecords, &s); err != nil {
		return projectentity.AccountDataImport{}, err
	}
	return projectentity.AccountDataImport{
		AccountID: in.AccountID, Cutoff: in.Cutoff, Workspaces: in.Workspaces, HasTask: in.HasTask,
		Team: func(id int64) (int64, bool) { return in.NewID("teams", id) },
		Data: projectentity.AccountData{People: s.People, Teams: each(s.Teams, func(t accountTeam) projectentity.AccountTeam {
			return projectentity.AccountTeam{ID: accountdata.ParseID(t.ID), Key: t.IssueKey, LastNumber: t.LastNumber, Projects: each(t.Projects, fromAccountProject)}
		}), Triggers: each(s.Triggers, func(t accountTrigger) projectentity.AccountTrigger {
			return projectentity.AccountTrigger{ID: accountdata.ParseID(t.ID), EventID: accountdata.ParseID(t.EventID), ProjectID: accountdata.ParseID(t.ProjectID), Title: t.Title, Body: t.Body, CreatedAt: t.CreatedAt}
		})},
	}, nil
}

func fromAccountProject(p accountProject) projectentity.AccountProject {
	return projectentity.AccountProject{
		ID: accountdata.ParseID(p.ID), Name: p.Name, Summary: p.Summary, Description: p.Description, Icon: p.Icon, Color: p.Color,
		Status: p.Status, Priority: p.Priority, Lead: projectentity.PersonRef(p.Lead), StartDate: p.StartDate, TargetDate: p.TargetDate,
		SortOrder: p.SortOrder, Made: fromAccountMade(p.Made), UpdatedAt: p.UpdatedAt,
		Milestones: each(p.Milestones, func(m accountMilestone) projectentity.AccountMilestone {
			return projectentity.AccountMilestone{ID: accountdata.ParseID(m.ID), Name: m.Name, Description: m.Description, TargetDate: m.TargetDate,
				SortOrder: m.SortOrder, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
		}),
		Links: each(p.Links, fromAccountLink), Workspaces: each(p.Workspaces, func(w accountWorkspace) projectentity.AccountWorkspace {
			return projectentity.AccountWorkspace{ID: accountdata.ParseID(w.ID), At: w.At}
		}), OtherWorkspaces: p.OtherWorkspaces,
		Issues: each(p.Issues, fromAccountIssue),
	}
}

func fromAccountIssue(i accountIssue) projectentity.AccountIssue {
	return projectentity.AccountIssue{
		ID: accountdata.ParseID(i.ID), Number: i.Number, MilestoneID: accountdata.ParseID(i.MilestoneID), ParentID: accountdata.ParseID(i.ParentID),
		Title: i.Title, Description: i.Description, Status: i.Status, HeldOver: i.HeldOver, Priority: i.Priority, SortOrder: i.SortOrder,
		DueDate: i.DueDate, StartedAt: i.StartedAt, CompletedAt: i.CompletedAt, Assignee: projectentity.PersonRef(i.Assignee), Worker: projectentity.PersonRef(i.Worker),
		Made: fromAccountMade(i.Made), UpdatedAt: i.UpdatedAt, DoneTasks: i.DoneTasks,
		Tasks: each(i.Tasks, func(t accountIssueTask) projectentity.AccountIssueTask {
			return projectentity.AccountIssueTask{ID: accountdata.ParseID(t.ID), WorkspaceID: accountdata.ParseID(t.WorkspaceID), Done: t.Done, CreatedAt: t.CreatedAt}
		}),
		Links: each(i.Links, fromAccountLink),
		BlockedBy: each(i.BlockedBy, func(b accountBlocker) projectentity.AccountBlocker {
			return projectentity.AccountBlocker{IssueID: accountdata.ParseID(b.IssueID), Made: fromAccountMade(b.Made)}
		}),
		History: each(i.History, func(a accountActivity) projectentity.AccountActivity {
			action := accountActions[a.Action]
			return projectentity.AccountActivity{Action: action, Made: fromAccountMade(a.accountMade), From: fromAccountValue(action, a.From), To: fromAccountValue(action, a.To)}
		}),
	}
}

// FromIssueActionEntityToModel is a history action as stored.
func FromIssueActionEntityToModel(a projectentity.IssueAction) projectmodel.IssueAction {
	for m := projectmodel.IssueActionCreated; m <= projectmodel.IssueActionBlocksRemoved; m++ {
		if FromIssueActionModelToEntity(m) == a {
			return m
		}
	}
	return projectmodel.IssueActionUnknown
}

// AccountNames are who an export names: Account by RefAccount, and the others
// by Names. Workspaces are the account's own, and OwnPage is whether a URL is
// of this server.
type AccountNames struct {
	Account    int64
	Names      map[int64]string
	Workspaces map[int64]bool
	OwnPage    func(url string) bool

	refs   map[string]projectentity.PersonRef
	people []string
}

// ref is the person id, nobody for one without a name.
func (n *AccountNames) ref(id int64) projectentity.PersonRef {
	if id == n.Account && id != 0 {
		return projectentity.RefAccount
	}
	name := n.Names[id]
	if name == "" {
		return projectentity.RefNobody
	}
	r, has := n.refs[name]
	if !has {
		n.people = append(n.people, name)
		r = projectentity.PersonRef(len(n.people))
		n.refs[name] = r
	}
	return r
}

func (n *AccountNames) made(by, workspace int64, at time.Time) projectentity.AccountMade {
	if !n.Workspaces[workspace] {
		workspace = 0
	}
	return projectentity.AccountMade{By: n.ref(by), WorkspaceID: workspace, At: at}
}

// linked is the doc id and the URL of a link: a doc's has no URL.
func (n *AccountNames) linked(kind projectmodel.LinkKind, target int64, url string) (int64, string, bool) {
	if kind == projectmodel.LinkKindPano {
		return target, "", false
	}
	return 0, url, n.OwnPage(url)
}

// AccountPeople are the accounts the rows name.
func AccountPeople(rows projectmodel.AccountRows) []int64 {
	var ids []int64
	for _, p := range rows.Projects {
		ids = append(ids, p.LeadUserID, p.CreatedByUserID)
	}
	for _, l := range rows.Links {
		ids = append(ids, l.UserID)
	}
	for _, i := range rows.Issues {
		ids = append(ids, i.CreatorUserID, i.AssigneeUserID, i.WorkerUserID)
	}
	for _, l := range rows.IssueLinks {
		ids = append(ids, l.AddedByUserID)
	}
	for _, b := range rows.Blockers {
		ids = append(ids, b.CreatedByUserID)
	}
	for _, a := range rows.Activities {
		ids = append(ids, a.ActorUserID)
		if a.Action == projectmodel.IssueActionAssigneeChanged {
			ids = append(ids, a.FromValue, a.ToValue)
		}
	}
	return ids
}

// FromAccountRowsModelToEntity puts the rows of an export into each other. One
// whose project or issue was made after that was read is left out.
func FromAccountRowsModelToEntity(rows projectmodel.AccountRows, n AccountNames) projectentity.AccountData {
	n.refs = map[string]projectentity.PersonRef{}
	issues := make(map[int64]*projectentity.AccountIssue, len(rows.Issues))
	inProject := map[int64][]*projectentity.AccountIssue{}
	for _, i := range rows.Issues {
		e := &projectentity.AccountIssue{
			ID: i.ID, Number: i.Number, MilestoneID: i.MilestoneID, ParentID: i.ParentID, Title: i.Title, Description: i.Description,
			Status: FromIssueStatusModelToEntity(i.Status).String(), Priority: FromIssuePriorityModelToEntity(i.Priority).String(), SortOrder: i.SortOrder,
			DueDate: FromDayModelToEntity(i.DueDate), StartedAt: i.StartedAt, CompletedAt: i.CompletedAt, Assignee: n.ref(i.AssigneeUserID), Worker: n.ref(i.WorkerUserID),
			Made: n.made(i.CreatorUserID, i.CreatedByWorkspaceID, i.CreatedAt), UpdatedAt: i.UpdatedAt, DoneTasks: i.ExpiredTasks,
		}
		if i.HeldOverStatus != projectmodel.IssueStatusUnknown {
			e.HeldOver = FromIssueStatusModelToEntity(i.HeldOverStatus).String()
		}
		issues[i.ID] = e
		inProject[i.ProjectID] = append(inProject[i.ProjectID], e)
	}
	for _, t := range rows.Tasks {
		i := issues[t.IssueID]
		done := projectmodel.IssueStatusOfTask(t.Status) == projectmodel.IssueStatusCompleted
		switch {
		case i == nil:
		case t.UserID == n.Account:
			i.Tasks = append(i.Tasks, projectentity.AccountIssueTask{ID: t.TaskID, WorkspaceID: t.WorkspaceID, Done: done, CreatedAt: t.CreatedAt})
		case done:
			i.DoneTasks++
		}
	}
	for _, l := range rows.IssueLinks {
		if i := issues[l.IssueID]; i != nil {
			e := projectentity.AccountLink{ID: l.ID, Title: l.Title, Auto: l.Source == projectmodel.IssueLinkSourceAuto, FromTaskID: l.FromTaskID,
				Made: n.made(l.AddedByUserID, l.ByWorkspaceID, l.CreatedAt), RemovedAt: l.RemovedAt}
			e.DocID, e.URL, e.Own = n.linked(l.Kind, l.TargetID, l.URL)
			i.Links = append(i.Links, e)
		}
	}
	for _, b := range rows.Blockers {
		if i := issues[b.IssueID]; i != nil {
			i.BlockedBy = append(i.BlockedBy, projectentity.AccountBlocker{IssueID: b.BlockerID, Made: n.made(b.CreatedByUserID, b.CreatedByWorkspaceID, b.CreatedAt)})
		}
	}
	for _, a := range rows.Activities {
		if i := issues[a.IssueID]; i != nil {
			e := projectentity.AccountActivity{Action: FromIssueActionModelToEntity(a.Action), Made: n.made(a.ActorUserID, a.ByWorkspaceID, a.CreatedAt), From: a.FromValue, To: a.ToValue}
			switch a.Action {
			case projectmodel.IssueActionStatusChanged:
				e.From, e.To = int64(FromIssueStatusModelToEntity(projectmodel.IssueStatus(a.FromValue))), int64(FromIssueStatusModelToEntity(projectmodel.IssueStatus(a.ToValue)))
			case projectmodel.IssueActionPriorityChanged:
				e.From, e.To = int64(FromIssuePriorityModelToEntity(projectmodel.IssuePriority(a.FromValue))), int64(FromIssuePriorityModelToEntity(projectmodel.IssuePriority(a.ToValue)))
			case projectmodel.IssueActionAssigneeChanged:
				e.From, e.To = int64(n.ref(a.FromValue)), int64(n.ref(a.ToValue))
			}
			i.History = append(i.History, e)
		}
	}
	return projectentity.AccountData{Teams: n.teams(rows, inProject), Triggers: each(rows.Triggers, func(t projectmodel.AccountTrigger) projectentity.AccountTrigger {
		return projectentity.AccountTrigger(t)
	}), People: n.people}
}

func (n *AccountNames) teams(rows projectmodel.AccountRows, issues map[int64][]*projectentity.AccountIssue) []projectentity.AccountTeam {
	milestones, links := map[int64][]projectentity.AccountMilestone{}, map[int64][]projectentity.AccountLink{}
	workspaces, others := map[int64][]projectentity.AccountWorkspace{}, map[int64]int{}
	for _, m := range rows.Milestones {
		milestones[m.ProjectID] = append(milestones[m.ProjectID], projectentity.AccountMilestone{ID: m.ID, Name: m.Name, Description: m.Description,
			TargetDate: FromDayModelToEntity(m.TargetDate), SortOrder: m.SortOrder, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt})
	}
	for _, l := range rows.Links {
		e := projectentity.AccountLink{ID: l.ID, Title: l.Title, SortOrder: l.SortOrder, Made: n.made(l.UserID, l.ByWorkspaceID, l.CreatedAt)}
		e.DocID, e.URL, e.Own = n.linked(l.Kind, l.TargetID, l.URL)
		links[l.ProjectID] = append(links[l.ProjectID], e)
	}
	for _, w := range rows.Workspaces {
		if w.UserID == n.Account {
			workspaces[w.ProjectID] = append(workspaces[w.ProjectID], projectentity.AccountWorkspace{ID: w.WorkspaceID, At: w.CreatedAt})
		} else {
			others[w.ProjectID]++
		}
	}
	projects := map[int64][]projectentity.AccountProject{}
	for _, p := range rows.Projects {
		e := projectentity.AccountProject{
			ID: p.ID, Name: p.Name, Summary: p.Summary, Description: p.Description, Icon: p.Icon, Color: FromProjectColorModelToEntity(p.Color).String(),
			Status: FromProjectStatusModelToEntity(p.Status).String(), Priority: FromIssuePriorityModelToEntity(p.Priority).String(), Lead: n.ref(p.LeadUserID),
			StartDate: FromDayModelToEntity(p.StartDate), TargetDate: FromDayModelToEntity(p.TargetDate), SortOrder: p.SortOrder,
			Made: n.made(p.CreatedByUserID, p.CreatedByWorkspaceID, p.CreatedAt), UpdatedAt: p.UpdatedAt,
			Milestones: milestones[p.ID], Links: links[p.ID], Workspaces: workspaces[p.ID], OtherWorkspaces: others[p.ID],
		}
		for _, i := range issues[p.ID] {
			e.Issues = append(e.Issues, *i)
		}
		projects[p.TeamID] = append(projects[p.TeamID], e)
	}
	return each(rows.Keys, func(k projectmodel.TeamKey) projectentity.AccountTeam {
		return projectentity.AccountTeam{ID: k.TeamID, Key: k.IssueKey, LastNumber: k.LastNumber, Projects: projects[k.TeamID]}
	})
}
