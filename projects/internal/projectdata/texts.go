// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectdata

import (
	"fmt"
	"strings"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

// issuesShown is how many issues one text of a check has: the names of the
// texts together are bounded, and a team may have many thousand issues.
const issuesShown = 25

// texts are all the words that come in and an agent of the team may read, so
// that nobody approves them unseen: of projects and issues, with what is on
// them.
func (p *plan) texts() (out []addon.DataText) {
	onProject, onIssue := map[int64][]string{}, map[int64][]string{}
	for _, m := range p.rows.Milestones {
		onProject[m.ProjectID] = append(onProject[m.ProjectID], said("Milestone "+m.Name, m.Description))
	}
	for _, l := range p.rows.Links {
		onProject[l.ProjectID] = append(onProject[l.ProjectID], linked(l.Title, l.URL))
	}
	for _, l := range p.rows.IssueLinks {
		onIssue[l.IssueID] = append(onIssue[l.IssueID], linked(l.Title, l.URL))
	}
	added := map[int64]projectmodel.Project{}
	for _, pr := range p.rows.Projects {
		added[pr.ID] = pr
	}
	issues := map[int64][]projectmodel.Issue{}
	for _, i := range p.rows.Issues {
		issues[i.ProjectID] = append(issues[i.ProjectID], i)
	}
	for _, pr := range p.team.projects {
		row := added[pr.id] // its words are empty for one that is here
		if text := said(append([]string{row.Summary, row.Description}, onProject[pr.id]...)...); text != "" {
			out = append(out, addon.DataText{Label: "Project", Title: pr.name, Text: text})
		}
		for all := issues[pr.id]; len(all) > 0; {
			some := all[:min(len(all), issuesShown)]
			all = all[len(some):]
			words := make([]string, len(some))
			for n, i := range some {
				words[n] = said(append([]string{p.called(i) + " " + i.Title, i.Description}, onIssue[i.ID]...)...)
			}
			title := fmt.Sprintf("%s: %s", pr.name, p.called(some[0]))
			if len(some) > 1 {
				title += " to " + p.called(some[len(some)-1])
			}
			out = append(out, addon.DataText{Label: "Issues of a project", Title: title, Text: strings.Join(words, "\n\n---\n\n")})
		}
	}
	var here []string
	for _, k := range p.team.known {
		if links := onIssue[k.id]; links != nil {
			here = append(here, said(append([]string{projectmapper.IssueIdentifier(p.team.key, p.issues[k.file.ID].number)}, links...)...))
		}
	}
	if here != nil {
		out = append(out, addon.DataText{Label: "Links on issues that are here already", Title: accountdata.Some(len(here), "issue", "issues"), Text: strings.Join(here, "\n\n---\n\n")})
	}
	return out
}

// called is what the team calls the issue here.
func (p *plan) called(i projectmodel.Issue) string {
	return projectmapper.IssueIdentifier(p.team.key, i.Number)
}

// said are the words that are there, one under the other.
func said(words ...string) string {
	var out []string
	for _, w := range words {
		if w != "" {
			out = append(out, w)
		}
	}
	return strings.Join(out, "\n\n")
}

// linked is what is read of a link; a Pano doc has no URL.
func linked(title, url string) string { return strings.TrimSpace("Link " + title + " " + url) }
