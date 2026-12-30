// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectmapper

import (
	"encoding/json"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
)

// maxTeamRecords is how many objects and list items the part may hold: most
// are lines of history, some 20 for an issue.
const maxTeamRecords = 1_000_000

// Projects' part as the file has it, whose version is Teams'. Its fields only
// grow: a file of an older server has to be read too. The issues are a list of their own, so that it is
// written an issue at a time. A person is their id among the file's people.
type (
	teamData struct {
		IssueKey   string        `json:"issueKey"`
		LastNumber int64         `json:"lastNumber"`
		Projects   []dataProject `json:"projects"`
		Issues     []dataIssue   `json:"issues"`
	}
	// dataMade is who made something, nobody without by.
	dataMade struct {
		By          string    `json:"by,omitempty"`
		WorkspaceID string    `json:"byWorkspaceId,omitempty"`
		At          time.Time `json:"at"`
	}
	dataProject struct {
		ID          string          `json:"id"`
		Name        string          `json:"name"`
		Summary     string          `json:"summary,omitempty"`
		Description string          `json:"description,omitempty"`
		Icon        string          `json:"icon,omitempty"`
		Color       string          `json:"color"`
		Status      string          `json:"status"`
		Priority    string          `json:"priority"`
		Lead        string          `json:"lead,omitempty"`
		StartDate   string          `json:"startDate,omitempty"`
		TargetDate  string          `json:"targetDate,omitempty"`
		SortOrder   float64         `json:"sortOrder"`
		Made        dataMade        `json:"made"`
		UpdatedAt   time.Time       `json:"updatedAt"`
		Milestones  []dataMilestone `json:"milestones,omitempty"`
		Links       []dataLink      `json:"links,omitempty"`
		Workspaces  []dataWorkspace `json:"workspaces,omitempty"`
	}
	dataWorkspace struct {
		ID          string    `json:"id"`
		WorkspaceID string    `json:"workspaceId"`
		Owner       string    `json:"owner"`
		At          time.Time `json:"at"`
	}
	dataMilestone struct {
		ID          string    `json:"id"`
		Name        string    `json:"name"`
		Description string    `json:"description,omitempty"`
		TargetDate  string    `json:"targetDate,omitempty"`
		SortOrder   float64   `json:"sortOrder"`
		CreatedAt   time.Time `json:"createdAt"`
		UpdatedAt   time.Time `json:"updatedAt"`
	}
	dataLink struct {
		ID    string `json:"id"`
		DocID string `json:"docId,omitempty"`
		URL   string `json:"url,omitempty"`
		// Own is a page of the server that wrote the file.
		Own        bool       `json:"own,omitempty"`
		Title      string     `json:"title,omitempty"`
		Auto       bool       `json:"auto,omitempty"`
		FromTaskID string     `json:"fromTaskId,omitempty"`
		SortOrder  float64    `json:"sortOrder,omitempty"`
		Made       dataMade   `json:"made"`
		RemovedAt  *time.Time `json:"removedAt,omitempty"`
	}
	dataIssue struct {
		ID          string         `json:"id"`
		ProjectID   string         `json:"projectId"`
		Number      int64          `json:"number"`
		MilestoneID string         `json:"milestoneId,omitempty"`
		ParentID    string         `json:"parentId,omitempty"`
		Title       string         `json:"title"`
		Description string         `json:"description,omitempty"`
		Status      string         `json:"status"`
		HeldOver    string         `json:"tasksStatus,omitempty"`
		Priority    string         `json:"priority"`
		SortOrder   float64        `json:"sortOrder"`
		DueDate     string         `json:"dueDate,omitempty"`
		StartedAt   *time.Time     `json:"startedAt,omitempty"`
		CompletedAt *time.Time     `json:"completedAt,omitempty"`
		Assignee    string         `json:"assignee,omitempty"`
		Worker      string         `json:"worker,omitempty"`
		Made        dataMade       `json:"made"`
		UpdatedAt   time.Time      `json:"updatedAt"`
		DoneTasks   int64          `json:"expiredDoneTasks,omitempty"`
		Tasks       []dataTask     `json:"tasks,omitempty"`
		Links       []dataLink     `json:"links,omitempty"`
		BlockedBy   []dataBlocker  `json:"blockedBy,omitempty"`
		History     []dataActivity `json:"history,omitempty"`
	}
	dataTask struct {
		ID          string    `json:"id"`
		Owner       string    `json:"owner"`
		WorkspaceID string    `json:"workspaceId"`
		Done        bool      `json:"done,omitempty"`
		CreatedAt   time.Time `json:"createdAt"`
	}
	dataBlocker struct {
		IssueID string   `json:"issueId"`
		Made    dataMade `json:"made"`
	}
	// dataActivity is a line of history: from and to are a status, a
	// priority, a person or another id.
	dataActivity struct {
		Action string `json:"action"`
		dataMade
		From string `json:"from,omitempty"`
		To   string `json:"to,omitempty"`
	}
)

// dataActions are the history's actions by the names a section has.
var dataActions = func() map[string]projectentity.IssueAction {
	out := map[string]projectentity.IssueAction{}
	for a := projectentity.IssueActionCreated; a <= projectentity.IssueActionBlocksRemoved; a++ {
		out[a.String()] = a
	}
	return out
}()

// dataValue is a history line's from or to as a section writes it.
func dataValue(a projectentity.IssueAction, v int64) string {
	switch a {
	case projectentity.IssueActionStatusChanged:
		return projectentity.IssueStatus(v).String()
	case projectentity.IssueActionPriorityChanged:
		return projectentity.IssuePriority(v).String()
	}
	return accountdata.FormatID(v)
}

// fromDataValue reads it back: 0 for what is none.
func fromDataValue(a projectentity.IssueAction, s string) int64 {
	switch a {
	case projectentity.IssueActionStatusChanged:
		return int64(projectentity.ParseIssueStatus(s))
	case projectentity.IssueActionPriorityChanged:
		p, _ := projectentity.ParseIssuePriority(s)
		return int64(p)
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

func toDataMade(m projectentity.DataMade) dataMade {
	return dataMade{By: accountdata.FormatID(m.By), WorkspaceID: accountdata.FormatID(m.WorkspaceID), At: m.At.UTC()}
}

func fromDataMade(m dataMade) projectentity.DataMade {
	return projectentity.DataMade{By: person(m.By), WorkspaceID: accountdata.ParseID(m.WorkspaceID), At: m.At}
}

func toDataLink(l projectentity.DataLink) dataLink {
	return dataLink{
		ID: accountdata.FormatID(l.ID), DocID: accountdata.FormatID(l.DocID), URL: l.URL, Own: l.Own, Title: l.Title, Auto: l.Auto,
		FromTaskID: accountdata.FormatID(l.FromTaskID), SortOrder: l.SortOrder, Made: toDataMade(l.Made), RemovedAt: utc(l.RemovedAt),
	}
}

func fromDataLink(l dataLink) projectentity.DataLink {
	return projectentity.DataLink{
		ID: accountdata.ParseID(l.ID), DocID: accountdata.ParseID(l.DocID), URL: l.URL, Own: l.Own, Title: l.Title, Auto: l.Auto,
		FromTaskID: accountdata.ParseID(l.FromTaskID), SortOrder: l.SortOrder, Made: fromDataMade(l.Made), RemovedAt: l.RemovedAt,
	}
}

// WriteTeamProjects writes what of Projects' part of a team's file is not an
// issue.
func WriteTeamProjects(w addon.DataFileWriter, d projectentity.TeamData) error {
	if err := w.Set("issueKey", d.Key); err != nil {
		return err
	}
	if err := w.Set("lastNumber", d.LastNumber); err != nil {
		return err
	}
	return w.Add("projects", records(d.Projects, toDataProject)...)
}

// WriteTeamIssues writes some of a team's issues, after those written before.
func WriteTeamIssues(w addon.DataFileWriter, issues []projectentity.DataIssue) error {
	return w.Add("issues", records(issues, toDataIssue)...)
}

// records is f of every item of list, as a file's writer takes them.
func records[A, B any](list []A, f func(A) B) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = f(v)
	}
	return out
}

func toDataProject(p projectentity.DataProject) dataProject {
	return dataProject{
		ID: accountdata.FormatID(p.ID), Name: p.Name, Summary: p.Summary, Description: p.Description, Icon: p.Icon, Color: p.Color,
		Status: p.Status, Priority: p.Priority, Lead: accountdata.FormatID(p.Lead), StartDate: p.StartDate, TargetDate: p.TargetDate,
		SortOrder: p.SortOrder, Made: toDataMade(p.Made), UpdatedAt: p.UpdatedAt.UTC(),
		Milestones: each(p.Milestones, func(m projectentity.DataMilestone) dataMilestone {
			return dataMilestone{ID: accountdata.FormatID(m.ID), Name: m.Name, Description: m.Description, TargetDate: m.TargetDate,
				SortOrder: m.SortOrder, CreatedAt: m.CreatedAt.UTC(), UpdatedAt: m.UpdatedAt.UTC()}
		}),
		Links: each(p.Links, toDataLink), Workspaces: each(p.Workspaces, func(w projectentity.DataWorkspace) dataWorkspace {
			return dataWorkspace{ID: accountdata.FormatID(w.ID), WorkspaceID: accountdata.FormatID(w.WorkspaceID), Owner: accountdata.FormatID(w.Owner), At: w.At.UTC()}
		}),
	}
}

func toDataIssue(i projectentity.DataIssue) dataIssue {
	return dataIssue{
		ID: accountdata.FormatID(i.ID), ProjectID: accountdata.FormatID(i.ProjectID), Number: i.Number, MilestoneID: accountdata.FormatID(i.MilestoneID), ParentID: accountdata.FormatID(i.ParentID),
		Title: i.Title, Description: i.Description, Status: i.Status, HeldOver: i.HeldOver, Priority: i.Priority, SortOrder: i.SortOrder,
		DueDate: i.DueDate, StartedAt: utc(i.StartedAt), CompletedAt: utc(i.CompletedAt), Assignee: accountdata.FormatID(i.Assignee), Worker: accountdata.FormatID(i.Worker),
		Made: toDataMade(i.Made), UpdatedAt: i.UpdatedAt.UTC(), DoneTasks: i.DoneTasks,
		Tasks: each(i.Tasks, func(t projectentity.DataTask) dataTask {
			return dataTask{ID: accountdata.FormatID(t.ID), Owner: accountdata.FormatID(t.Owner), WorkspaceID: accountdata.FormatID(t.WorkspaceID), Done: t.Done, CreatedAt: t.CreatedAt.UTC()}
		}),
		Links: each(i.Links, toDataLink),
		BlockedBy: each(i.BlockedBy, func(b projectentity.DataBlocker) dataBlocker {
			return dataBlocker{IssueID: accountdata.FormatID(b.IssueID), Made: toDataMade(b.Made)}
		}),
		History: each(i.History, func(a projectentity.DataActivity) dataActivity {
			return dataActivity{Action: a.Action.String(), dataMade: toDataMade(a.Made), From: dataValue(a.Action, a.From), To: dataValue(a.Action, a.To)}
		}),
	}
}

// person is somebody by the id a file gives them, nobody for one that is none.
func person(id string) int64 { return max(accountdata.ParseID(id), 0) }

// ReadTeamData reads Projects' part of a team's file, an *addon.Refusal when
// it is not one. An id that is none reads as -1, a person who is none as
// nobody, and a line of history of an unknown kind as one of none.
func ReadTeamData(data json.RawMessage) (projectentity.TeamData, error) {
	var s teamData
	if err := accountdata.Read("projects", data, maxTeamRecords, &s); err != nil {
		return projectentity.TeamData{}, err
	}
	out := projectentity.TeamData{Key: s.IssueKey, LastNumber: s.LastNumber, Projects: each(s.Projects, fromDataProject)}
	at := make(map[int64]*projectentity.DataProject, len(out.Projects))
	for i := range out.Projects {
		at[out.Projects[i].ID] = &out.Projects[i]
	}
	var problems accountdata.Problems
	for _, i := range s.Issues {
		p := at[accountdata.ParseID(i.ProjectID)]
		if p == nil {
			problems.Add("issue %.60q is on no project of the file", i.Title)
			continue
		}
		p.Issues = append(p.Issues, fromDataIssue(i))
	}
	return out, problems.Err()
}

// FromTeamDataPartImportToEntity is what Projects brings into a team, of a file
// Teams reads: an *addon.Refusal when it is not one.
func FromTeamDataPartImportToEntity(in teamentity.TeamDataPartImport) (projectentity.TeamDataImport, error) {
	d, err := ReadTeamData(in.File)
	if err != nil {
		return projectentity.TeamDataImport{}, err
	}
	d.People = in.People
	return projectentity.TeamDataImport{
		AccountID: in.AccountID, TeamID: in.TeamID, FileTeamID: in.FileTeamID, Me: in.Me, Linked: in.Linked, Data: d,
		Workspaces: in.Workspaces, SharedWorkspaces: in.SharedWorkspaces, SharedDocs: in.SharedDocs,
	}, nil
}

func fromDataProject(p dataProject) projectentity.DataProject {
	return projectentity.DataProject{
		ID: accountdata.ParseID(p.ID), Name: p.Name, Summary: p.Summary, Description: p.Description, Icon: p.Icon, Color: p.Color,
		Status: p.Status, Priority: p.Priority, Lead: person(p.Lead), StartDate: p.StartDate, TargetDate: p.TargetDate,
		SortOrder: p.SortOrder, Made: fromDataMade(p.Made), UpdatedAt: p.UpdatedAt,
		Milestones: each(p.Milestones, func(m dataMilestone) projectentity.DataMilestone {
			return projectentity.DataMilestone{ID: accountdata.ParseID(m.ID), Name: m.Name, Description: m.Description, TargetDate: m.TargetDate,
				SortOrder: m.SortOrder, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt}
		}),
		Links: each(p.Links, fromDataLink), Workspaces: each(p.Workspaces, func(w dataWorkspace) projectentity.DataWorkspace {
			return projectentity.DataWorkspace{ID: accountdata.ParseID(w.ID), WorkspaceID: accountdata.ParseID(w.WorkspaceID), Owner: person(w.Owner), At: w.At}
		}),
	}
}

func fromDataIssue(i dataIssue) projectentity.DataIssue {
	return projectentity.DataIssue{
		ID: accountdata.ParseID(i.ID), ProjectID: accountdata.ParseID(i.ProjectID), Number: i.Number, MilestoneID: accountdata.ParseID(i.MilestoneID), ParentID: accountdata.ParseID(i.ParentID),
		Title: i.Title, Description: i.Description, Status: i.Status, HeldOver: i.HeldOver, Priority: i.Priority, SortOrder: i.SortOrder,
		DueDate: i.DueDate, StartedAt: i.StartedAt, CompletedAt: i.CompletedAt, Assignee: person(i.Assignee), Worker: person(i.Worker),
		Made: fromDataMade(i.Made), UpdatedAt: i.UpdatedAt, DoneTasks: i.DoneTasks,
		Tasks: each(i.Tasks, func(t dataTask) projectentity.DataTask {
			return projectentity.DataTask{ID: accountdata.ParseID(t.ID), Owner: person(t.Owner), WorkspaceID: accountdata.ParseID(t.WorkspaceID), Done: t.Done, CreatedAt: t.CreatedAt}
		}),
		Links: each(i.Links, fromDataLink),
		BlockedBy: each(i.BlockedBy, func(b dataBlocker) projectentity.DataBlocker {
			return projectentity.DataBlocker{IssueID: accountdata.ParseID(b.IssueID), Made: fromDataMade(b.Made)}
		}),
		History: each(i.History, func(a dataActivity) projectentity.DataActivity {
			action := dataActions[a.Action]
			return projectentity.DataActivity{Action: action, Made: fromDataMade(a.dataMade), From: fromDataValue(action, a.From), To: fromDataValue(action, a.To)}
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

// TeamNames are the Names, by id, of the accounts and people a file names, ""
// for one without, and whether a URL is a page of this server.
type TeamNames struct {
	Names map[int64]string
	// Accounts are those who came with an import and joined since, by the id
	// rows have for them: a file has one id for a person.
	Accounts map[int64]int64
	OwnPage  func(url string) bool
	// Named gets the names of those that were named.
	Named map[int64]string
}

// who is the person id, nobody for one who is gone: a deleted account leaves
// no id either.
func (n *TeamNames) who(id int64) int64 {
	name, there := n.Names[id]
	if !there {
		return 0
	}
	if account := n.Accounts[id]; account != 0 {
		id = account
	}
	n.Named[id] = name
	return id
}

func (n *TeamNames) made(by, workspace int64, at time.Time) projectentity.DataMade {
	return projectentity.DataMade{By: n.who(by), WorkspaceID: workspace, At: at}
}

// linked is the doc id and the URL of a link: a doc's has no URL.
func (n *TeamNames) linked(kind projectmodel.LinkKind, target int64, url string) (int64, string, bool) {
	if kind == projectmodel.LinkKindPano {
		return target, "", false
	}
	return 0, url, n.OwnPage(url)
}

// TeamPeople are the accounts the rows name.
func TeamPeople(rows projectmodel.TeamRows) []int64 {
	var ids []int64
	for _, p := range rows.Projects {
		ids = append(ids, p.LeadUserID, p.CreatedByUserID)
	}
	for _, l := range rows.Links {
		ids = append(ids, l.UserID)
	}
	for _, w := range rows.Workspaces {
		ids = append(ids, w.UserID)
	}
	for _, i := range rows.Issues {
		ids = append(ids, i.CreatorUserID, i.AssigneeUserID, i.WorkerUserID)
	}
	for _, t := range rows.Tasks {
		ids = append(ids, t.UserID)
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

// FromTeamRowsModelToEntity puts the rows of a team's projects into each other.
func FromTeamRowsModelToEntity(rows projectmodel.TeamRows, n *TeamNames) projectentity.TeamData {
	out := projectentity.TeamData{Projects: n.projects(rows)}
	for _, k := range rows.Keys {
		out.Key, out.LastNumber = k.IssueKey, k.LastNumber
	}
	return out
}

// FromIssueRowsModelToEntity puts the rows of some issues into each other.
func FromIssueRowsModelToEntity(rows projectmodel.TeamRows, n *TeamNames) []projectentity.DataIssue {
	out := make([]projectentity.DataIssue, len(rows.Issues))
	issues := make(map[int64]*projectentity.DataIssue, len(rows.Issues))
	for at, i := range rows.Issues {
		out[at] = projectentity.DataIssue{
			ID: i.ID, ProjectID: i.ProjectID, Number: i.Number, MilestoneID: i.MilestoneID, ParentID: i.ParentID, Title: i.Title, Description: i.Description,
			Status: FromIssueStatusModelToEntity(i.Status).String(), Priority: FromIssuePriorityModelToEntity(i.Priority).String(), SortOrder: i.SortOrder,
			DueDate: FromDayModelToEntity(i.DueDate), StartedAt: i.StartedAt, CompletedAt: i.CompletedAt, Assignee: n.who(i.AssigneeUserID), Worker: n.who(i.WorkerUserID),
			Made: n.made(i.CreatorUserID, i.CreatedByWorkspaceID, i.CreatedAt), UpdatedAt: i.UpdatedAt, DoneTasks: i.ExpiredTasks,
		}
		if i.HeldOverStatus != projectmodel.IssueStatusUnknown {
			out[at].HeldOver = FromIssueStatusModelToEntity(i.HeldOverStatus).String()
		}
		issues[i.ID] = &out[at]
	}
	for _, t := range rows.Tasks {
		if i := issues[t.IssueID]; i != nil {
			i.Tasks = append(i.Tasks, projectentity.DataTask{ID: t.TaskID, Owner: n.who(t.UserID), WorkspaceID: t.WorkspaceID,
				Done: projectmodel.IssueStatusOfTask(t.Status) == projectmodel.IssueStatusCompleted, CreatedAt: t.CreatedAt})
		}
	}
	for _, l := range rows.IssueLinks {
		if i := issues[l.IssueID]; i != nil {
			e := projectentity.DataLink{ID: l.ID, Title: l.Title, Auto: l.Source == projectmodel.IssueLinkSourceAuto, FromTaskID: l.FromTaskID,
				Made: n.made(l.AddedByUserID, l.ByWorkspaceID, l.CreatedAt), RemovedAt: l.RemovedAt}
			e.DocID, e.URL, e.Own = n.linked(l.Kind, l.TargetID, l.URL)
			i.Links = append(i.Links, e)
		}
	}
	for _, b := range rows.Blockers {
		if i := issues[b.IssueID]; i != nil {
			i.BlockedBy = append(i.BlockedBy, projectentity.DataBlocker{IssueID: b.BlockerID, Made: n.made(b.CreatedByUserID, b.CreatedByWorkspaceID, b.CreatedAt)})
		}
	}
	for _, a := range rows.Activities {
		if i := issues[a.IssueID]; i != nil {
			e := projectentity.DataActivity{Action: FromIssueActionModelToEntity(a.Action), Made: n.made(a.ActorUserID, a.ByWorkspaceID, a.CreatedAt), From: a.FromValue, To: a.ToValue}
			switch a.Action {
			case projectmodel.IssueActionStatusChanged:
				e.From, e.To = int64(FromIssueStatusModelToEntity(projectmodel.IssueStatus(a.FromValue))), int64(FromIssueStatusModelToEntity(projectmodel.IssueStatus(a.ToValue)))
			case projectmodel.IssueActionPriorityChanged:
				e.From, e.To = int64(FromIssuePriorityModelToEntity(projectmodel.IssuePriority(a.FromValue))), int64(FromIssuePriorityModelToEntity(projectmodel.IssuePriority(a.ToValue)))
			case projectmodel.IssueActionAssigneeChanged:
				e.From, e.To = n.who(a.FromValue), n.who(a.ToValue)
			}
			i.History = append(i.History, e)
		}
	}
	return out
}

func (n *TeamNames) projects(rows projectmodel.TeamRows) []projectentity.DataProject {
	milestones, links := map[int64][]projectentity.DataMilestone{}, map[int64][]projectentity.DataLink{}
	workspaces := map[int64][]projectentity.DataWorkspace{}
	for _, m := range rows.Milestones {
		milestones[m.ProjectID] = append(milestones[m.ProjectID], projectentity.DataMilestone{ID: m.ID, Name: m.Name, Description: m.Description,
			TargetDate: FromDayModelToEntity(m.TargetDate), SortOrder: m.SortOrder, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt})
	}
	for _, l := range rows.Links {
		e := projectentity.DataLink{ID: l.ID, Title: l.Title, SortOrder: l.SortOrder, Made: n.made(l.UserID, l.ByWorkspaceID, l.CreatedAt)}
		e.DocID, e.URL, e.Own = n.linked(l.Kind, l.TargetID, l.URL)
		links[l.ProjectID] = append(links[l.ProjectID], e)
	}
	for _, w := range rows.Workspaces {
		workspaces[w.ProjectID] = append(workspaces[w.ProjectID], projectentity.DataWorkspace{ID: w.ID, WorkspaceID: w.WorkspaceID, Owner: n.who(w.UserID), At: w.CreatedAt})
	}
	return each(rows.Projects, func(p projectmodel.Project) projectentity.DataProject {
		return projectentity.DataProject{
			ID: p.ID, Name: p.Name, Summary: p.Summary, Description: p.Description, Icon: p.Icon, Color: FromProjectColorModelToEntity(p.Color).String(),
			Status: FromProjectStatusModelToEntity(p.Status).String(), Priority: FromIssuePriorityModelToEntity(p.Priority).String(), Lead: n.who(p.LeadUserID),
			StartDate: FromDayModelToEntity(p.StartDate), TargetDate: FromDayModelToEntity(p.TargetDate), SortOrder: p.SortOrder,
			Made: n.made(p.CreatedByUserID, p.CreatedByWorkspaceID, p.CreatedAt), UpdatedAt: p.UpdatedAt,
			Milestones: milestones[p.ID], Links: links[p.ID], Workspaces: workspaces[p.ID],
		}
	})
}

// FromTeamDataImportedToPart is what an import of a team's projects did, as
// Teams reads it.
func FromTeamDataImportedToPart(result addon.DataFileResult, did projectentity.TeamDataImported) teamentity.TeamDataPartImported {
	out := teamentity.TeamDataPartImported{Result: result, Projects: did.Projects, Issues: did.Issues, Work: make(map[int64]teamentity.ImportedWork, len(did.Work))}
	for id, w := range did.Work {
		out.Work[id] = teamentity.ImportedWork(w)
	}
	return out
}
