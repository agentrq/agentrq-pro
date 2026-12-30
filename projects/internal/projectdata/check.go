// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectdata

import (
	"fmt"
	"regexp"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/projects/internal/issue"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/project"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
)

// maxNumber is the highest number an issue of a file may have: far more than a
// team can have issues, and far from where counting on would overflow.
const maxNumber = 1_000_000_000

var issueKey = regexp.MustCompile(`^[A-Z]{3}$`)

// checker holds a file to the rules a person's own projects are, before
// anything is read for it. What it names and does not have is not refused: a
// file is written while its teams work on.
type checker struct {
	problems accountdata.Problems
	// ids are of its projects, milestones and issues, links of its links and
	// tasks of the tasks on its issues: each is there once.
	ids, links, tasks map[int64]bool
}

func (c *checker) id(seen map[int64]bool, id int64, label string) {
	switch {
	case id <= 0:
		c.problems.Add("%s has no id AgentRQ made", label)
	case seen[id]:
		c.problems.Add("%s appears twice", label)
	}
	seen[id] = true
}

func (c *checker) err(label string, err error) {
	if err != nil {
		c.problems.Add("%s: %v", label, err)
	}
}

func (c *checker) team(t projectentity.AccountTeam, seen map[int64]bool) {
	label := "a team"
	if t.Key != "" {
		label = fmt.Sprintf("the team of the issue key %.8q", t.Key)
	}
	c.id(seen, t.ID, label)
	switch {
	case t.Key == "" && len(t.Projects) > 0, t.Key != "" && !issueKey.MatchString(t.Key):
		c.problems.Add("%s: an issue key is 3 capital letters", label)
	case t.LastNumber < 0 || t.LastNumber > maxNumber:
		c.problems.Add("%s has no number for its next issue", label)
	}
	numbers := map[int64]bool{}
	for _, p := range t.Projects {
		c.project(p)
		for _, i := range p.Issues {
			if i.Number <= 0 || i.Number > maxNumber || numbers[i.Number] {
				c.problems.Add("issue %.60q has no number of its own", i.Title)
			}
			numbers[i.Number] = true
		}
	}
}

func (c *checker) project(p projectentity.AccountProject) {
	label := fmt.Sprintf("project %.60q", p.Name)
	c.id(c.ids, p.ID, label)
	c.err(label, project.Check(projectentity.ProjectFields{Name: &p.Name, Summary: &p.Summary, Description: &p.Description, Icon: &p.Icon,
		Color: &p.Color, Status: &p.Status, Priority: &p.Priority, StartDate: &p.StartDate, TargetDate: &p.TargetDate}))
	for _, m := range p.Milestones {
		label := fmt.Sprintf("milestone %.60q", m.Name)
		c.id(c.ids, m.ID, label)
		c.err(label, project.CheckMilestone(projectentity.MilestoneFields{Name: &m.Name, Description: &m.Description, TargetDate: &m.TargetDate}))
	}
	for _, l := range p.Links {
		c.link(label, l)
	}
	for _, i := range p.Issues {
		label := fmt.Sprintf("issue %.60q", i.Title)
		c.id(c.ids, i.ID, label)
		c.err(label, issue.Check(projectentity.IssueFields{Title: &i.Title, Description: &i.Description, Status: &i.Status, Priority: &i.Priority, DueDate: &i.DueDate}))
		if accountdata.HasNUL(i.Description) {
			c.problems.Add("%s holds a NUL character", label)
		}
		if i.HeldOver != "" && projectentity.ParseIssueStatus(i.HeldOver) == projectentity.IssueStatusUnknown {
			c.problems.Add("%s: its tasks have no status AgentRQ knows", label)
		}
		if i.DoneTasks < 0 || i.DoneTasks > maxNumber {
			c.problems.Add("%s: how many tasks were completed is no number", label)
		}
		for _, l := range i.Links {
			c.link(label, l)
		}
		for _, t := range i.Tasks {
			c.id(c.tasks, t.ID, "a task on "+label)
		}
	}
}

func (c *checker) link(of string, l projectentity.AccountLink) {
	c.id(c.links, l.ID, "a link on "+of)
	if l.DocID < 0 || l.DocID == 0 && (!linkclass.Valid(l.URL) || accountdata.HasNUL(l.URL)) || l.DocID > 0 && l.URL != "" {
		c.problems.Add("%s: a link is a Pano doc or an http or https URL of at most %d characters", of, linkclass.MaxURL)
	}
}

// check is the refusal of a file no export wrote.
func check(d projectentity.AccountData) error {
	c := checker{ids: map[int64]bool{}, links: map[int64]bool{}, tasks: map[int64]bool{}}
	teams := map[int64]bool{}
	for _, t := range d.Teams {
		c.team(t, teams)
	}
	return c.problems.Err()
}
