// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/projects/internal/coredb"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"
)

// urlLink is a link to url as a task's message gives it, written by Alice's
// backend.
func urlLink(url string) projectmodel.IssueLink {
	return projectmodel.IssueLink{ID: testIDs(), Kind: projectmodel.LinkKindPullRequest, Provider: projectmodel.LinkProviderGitHub, URL: url,
		KeyHash: linkclass.KeyHash(url), Title: url, AddedByUserID: pjAlice, ByWorkspaceID: pjBackend}
}

// docLink is a link to Pano doc id.
func docLink(id int64) projectmodel.IssueLink {
	return projectmodel.IssueLink{ID: testIDs(), Kind: projectmodel.LinkKindPano, Provider: projectmodel.LinkProviderAgentRQ, TargetID: id,
		KeyHash: linkclass.KeyHash(monoflake.ID(id).String()), Title: "label", AddedByUserID: pjAlice}
}

// ownLink is a link to the issue's own page in team 1.
func ownLink(number int64) projectmodel.IssueLink {
	l := urlLink("https://x.io/own")
	l.Kind, l.KeyHash = projectmodel.LinkKindIssue, linkclass.KeyHash(linkclass.IssueKey(monoflake.ID(1).String(), "ENG-"+strconv.FormatInt(number, 10)))
	return l
}

// shown are the titles of the issue's links, as listed at teamT0.
func (g issueRig) shown(t *testing.T, id int64) []string {
	t.Helper()
	rows, err := g.r.ListIssueLinks(context.Background(), id, 0, teamT0)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(rows))
	for i, l := range rows {
		out[i] = l.Title
	}
	return out
}

func (g issueRig) copyLinks(t *testing.T, id, max int64, links ...projectmodel.IssueLink) int {
	t.Helper()
	team, added, err := g.r.CopyIssueLinks(context.Background(), IssueLinkCopy{IssueID: id, Links: links, Max: max, At: teamT0})
	if err != nil || team != 1 {
		t.Fatalf("copy: team %d, %v", team, err)
	}
	return added
}

func TestIssueLinksCopyRules(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		iss := g.issue(t, g.p.ID, "Copy", nil)
		pr := urlLink("https://github.com/o/r/pull/1")
		// Bob's spec is shared with the team; his secret, Alice's plan and
		// the old doc are not, or have expired.
		added := g.copyLinks(t, iss.ID, 0, pr, ownLink(iss.Number), docLink(pjSpec), docLink(pjSecret), docLink(pjPlan), docLink(pjOld))
		if added != 2 {
			t.Errorf("added %d, want the PR and the spec", added)
		}
		if got := g.shown(t, iss.ID); strings.Join(got, ",") != "https://github.com/o/r/pull/1,spec" {
			t.Errorf("shown %v", got)
		}
		// The same link again adds nothing.
		again := urlLink(pr.URL)
		if n := g.copyLinks(t, iss.ID, 0, again); n != 0 {
			t.Errorf("the same link added %d", n)
		}
		// Removed, it stays removed when mentioned again.
		rows, _ := g.r.ListIssueLinks(context.Background(), iss.ID, 0, teamT0)
		if err := g.r.RemoveIssueLink(context.Background(), issueChange(iss.ID, 0), rows[0].ID); err != nil {
			t.Fatal(err)
		}
		if n := g.copyLinks(t, iss.ID, 0, urlLink(pr.URL)); n != 0 {
			t.Errorf("a removed link came back: %d", n)
		}
		if got := g.shown(t, iss.ID); strings.Join(got, ",") != "spec" {
			t.Errorf("shown after the remove %v", got)
		}
		if h := g.history(iss.ID); len(h) < 3 || !strings.HasPrefix(h[len(h)-1], "linkRemoved ") {
			t.Errorf("history %v", h)
		}
		// The cap counts the removed one: two of two, so nothing more.
		if n := g.copyLinks(t, iss.ID, 2, urlLink("https://github.com/o/r/pull/2")); n != 0 {
			t.Errorf("past the cap added %d", n)
		}
		// A cap lowered below what the issue holds has no room either.
		if n := g.copyLinks(t, iss.ID, 1, urlLink("https://github.com/o/r/pull/2")); n != 0 {
			t.Errorf("past a lowered cap added %d", n)
		}
		// Room for one adds the first new one only.
		if n := g.copyLinks(t, iss.ID, 3, urlLink("https://github.com/o/r/pull/2"), urlLink("https://github.com/o/r/pull/3")); n != 1 {
			t.Errorf("with room for one added %d", n)
		}
		// An issue that is not there.
		if _, _, err := g.r.CopyIssueLinks(context.Background(), IssueLinkCopy{IssueID: 999, Links: []projectmodel.IssueLink{pr}}); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("no issue: %v", err)
		}
	})
}

// Links sent again after an answer that was lost count as new, once more
// than they are stored; those of another message do not.
func TestIssueLinksCopiedAgain(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		iss := g.issue(t, g.p.ID, "Again", nil)
		mine, others := urlLink("https://github.com/o/r/pull/1"), urlLink("https://github.com/o/r/pull/2")
		g.copyLinks(t, iss.ID, 0, mine, others)
		history := len(g.history(iss.ID))
		others.ID += 1 << 40
		team, added, err := g.r.CopyIssueLinks(context.Background(), IssueLinkCopy{IssueID: iss.ID, Links: []projectmodel.IssueLink{mine, others}, At: teamT0, Again: true})
		if err != nil || team != 1 || added != 1 || len(g.shown(t, iss.ID)) != 2 || len(g.history(iss.ID)) != history {
			t.Errorf("team %d, added %d: %v; shown %v", team, added, err, g.shown(t, iss.ID))
		}
	})
}

// A link copied records who wrote it, and the list names them.
func TestIssueLinksListNamesTheirWriters(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		ctx := context.Background()
		iss := g.issue(t, g.p.ID, "Names", nil)
		task := g.mustWorkOn(t, ctx, iss.ID, pjFork, pjAlice)
		g.db.Create(&coremodel.Agent{ID: 77, Name: "coder"})
		// The workspace is shared with another team too, under a name this
		// team must not see.
		g.db.Create(&teammodel.TeamWorkspace{ID: 90, TeamID: 2, Name: "Elsewhere", NameKey: "elsewhere"})
		g.db.Create(&teammodel.WorkspaceShare{ID: 90, TeamID: 2, WorkspaceID: pjBackend, UserID: pjAlice, TeamWorkspaceID: 90})
		l := urlLink("https://github.com/o/r/pull/9")
		l.ByWorkspaceID, l.AgentID, l.FromTaskID = pjFork, 77, task.ID
		g.copyLinks(t, iss.ID, 0, l)
		rows, err := g.r.ListIssueLinks(ctx, iss.ID, 0, teamT0)
		if err != nil || len(rows) != 1 {
			t.Fatalf("%v %v", rows, err)
		}
		got := rows[0]
		if got.AddedByUserID != pjAlice || got.AgentName != "coder" || got.WorkspaceName != "Backend" ||
			got.FromTaskTitle != "t" || got.Source != projectmodel.IssueLinkSourceAuto {
			t.Errorf("row %+v", got)
		}
		// Off the issue, the task's title is no longer shown.
		g.db.Where("task_id = ?", task.ID).Delete(&projectmodel.IssueTask{})
		rows, _ = g.r.ListIssueLinks(ctx, iss.ID, 0, teamT0)
		if rows[0].FromTaskTitle != "" {
			t.Errorf("the title of a task off the issue: %q", rows[0].FromTaskTitle)
		}
		acts, err := g.r.ListIssueActivities(ctx, iss.ID, 0, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, a := range acts {
			if a.Action == projectmodel.IssueActionLinkAdded {
				found = a.LinkKind == projectmodel.LinkKindPullRequest && a.LinkURL == l.URL && a.LinkTitle == l.Title && a.AgentID == 77
			}
		}
		if !found {
			t.Errorf("the history does not name the link: %+v", acts)
		}
		// A doc expired by now is not listed.
		g.copyLinks(t, iss.ID, 0, docLink(pjSpec))
		if rows, _ := g.r.ListIssueLinks(ctx, iss.ID, 0, teamT0.Add(2*time.Hour)); len(rows) != 1 {
			t.Errorf("listed after the doc expired: %d", len(rows))
		}
	})
}

func TestIssueLinksAddAndRemoveByHand(t *testing.T) {
	ctx := context.Background()
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		iss := g.issue(t, g.p.ID, "Hand", nil)
		add := func(l projectmodel.IssueLink, max int64) (IssueLinkRow, bool, error) {
			l.TeamID, l.IssueID = 1, iss.ID
			return addIssueLink(ctx, g.r, l, max, teammodel.PanoDocShare{ID: testIDs(), CreatedAt: teamT0}, act(), teamT0)
		}
		pr := urlLink("https://github.com/o/r/pull/1")
		pr.Title = "Fix it"
		row, shared, err := add(pr, 0)
		if err != nil || shared || row.Title != "Fix it" || row.Source != projectmodel.IssueLinkSourceManual || row.AddedByUserID != pjAlice {
			t.Fatalf("add: %+v %v %v", row, shared, err)
		}
		prRow := row
		if _, _, err := add(urlLink(pr.URL), 0); !errors.Is(err, ErrIssueLinkExists) {
			t.Errorf("again: %v", err)
		}
		// Alice's own doc is shared with the team as it is linked; the title
		// is the doc's.
		plan := docLink(pjPlan)
		plan.Title = ""
		row, shared, err = add(plan, 0)
		if err != nil || !shared || row.Title != "plan" {
			t.Errorf("her doc: %+v %v %v", row, shared, err)
		}
		// Bob's unshared doc is not hers to link.
		if _, _, err := add(docLink(pjSecret), 0); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("his unshared doc: %v", err)
		}
		// The cap.
		if _, _, err := add(urlLink("https://github.com/o/r/pull/2"), 2); !capReached(err, CapIssueLinks, 2) {
			t.Errorf("the cap: %v", err)
		}
		// Removed, then added by hand: it shows again, as Bob's.
		ch := issueChange(iss.ID, 0)
		if err := g.r.RemoveIssueLink(ctx, ch, row.ID); err != nil {
			t.Fatal(err)
		}
		if err := g.r.RemoveIssueLink(ctx, ch, row.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("removed twice: %v", err)
		}
		again := docLink(pjPlan)
		again.AddedByUserID = pjAlice
		back, _, err := add(again, 2)
		if err != nil || back.ID != row.ID || back.Source != projectmodel.IssueLinkSourceManual {
			t.Errorf("added back: %+v %v", back, err)
		}
		// A URL added back takes the title given now.
		if err := g.r.RemoveIssueLink(ctx, ch, prRow.ID); err != nil {
			t.Fatal(err)
		}
		pr.Title = "Shipped"
		if back, _, err := add(pr, 0); err != nil || back.ID != prRow.ID || back.Title != "Shipped" {
			t.Errorf("a URL added back: %+v %v", back, err)
		}
		// Not a member, or another team's issue.
		stranger := urlLink("https://github.com/o/r/pull/3")
		stranger.AddedByUserID = pjCarol
		if _, _, err := add(stranger, 0); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("a stranger: %v", err)
		}
		other := urlLink("https://github.com/o/r/pull/4")
		other.TeamID, other.IssueID, other.AddedByUserID = 2, iss.ID, pjCarol
		if _, _, err := addIssueLink(ctx, g.r, other, 0, teammodel.PanoDocShare{}, act(), teamT0); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("another team's: %v", err)
		}
		if err := g.r.RemoveIssueLink(ctx, IssueChange{TeamID: 2, UserID: pjCarol, IssueID: iss.ID, At: teamT0}, row.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("removed by another team: %v", err)
		}
		if err := g.r.RemoveIssueLink(ctx, IssueChange{TeamID: 1, UserID: pjCarol, IssueID: iss.ID, At: teamT0}, row.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("removed by a stranger: %v", err)
		}
		if err := g.r.RemoveIssueLink(ctx, issueChange(999, 0), row.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("no issue: %v", err)
		}
		// Through another issue, a link of this one is not found, and stays.
		elsewhere := g.issue(t, g.p.ID, "Elsewhere", nil)
		if err := g.r.RemoveIssueLink(ctx, issueChange(elsewhere.ID, 0), row.ID); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("removed through another issue: %v", err)
		}
		if got := g.shown(t, iss.ID); len(got) != 2 {
			t.Errorf("shown after a remove through another issue %v", got)
		}
		if _, _, err := add(projectmodel.IssueLink{ID: testIDs(), Kind: projectmodel.LinkKindPano, TargetID: 999, AddedByUserID: pjAlice}, 0); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("no doc: %v", err)
		}
		missing := urlLink("https://github.com/o/r/pull/5")
		missing.TeamID, missing.IssueID = 1, 999
		if _, _, err := addIssueLink(ctx, g.r, missing, 0, teammodel.PanoDocShare{}, act(), teamT0); !errors.Is(err, coredb.ErrNotFound) {
			t.Errorf("no issue: %v", err)
		}
		if h := g.history(iss.ID); len(h) != 7 {
			t.Errorf("history %v", h)
		}
	})
}

// Each change that ends what a link rests on takes it with it.
func TestIssueLinksGoWithWhatTheyRestOn(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		change func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error
		// left: the team's links left in the table; others: whether another
		// team's link to the same doc stays.
		left   int64
		others bool
	}{
		"Bob's doc is unshared": {func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error {
			err := g.r.DeletePanoDocShare(ctx, pjSpec, 1)
			return err
		}, 2, true},
		"Bob's doc is deleted": {func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error {
			err := g.r.DeletePanoDoc(ctx, pjSpec)
			return err
		}, 2, false},
		"Bob leaves": {func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error {
			err := g.r.RemoveTeamMember(ctx, 1, pjAlice, pjBob)
			return err
		}, 2, true},
		"the linked task is deleted": {func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error {
			return g.r.DeleteTask(ctx, task.WorkspaceID, task.ID, pjAlice)
		}, 2, true},
		"its workspace is deleted": {func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error {
			return g.r.DeleteWorkspace(ctx, pjBackend, pjAlice)
		}, 2, true},
		"the issue is deleted": {func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error {
			return g.r.DeleteIssue(ctx, issueChange(iss.ID, g.now(t, iss.ID).Version))
		}, 0, true},
		"the project is deleted": {func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error {
			pr, _ := g.r.GetProject(ctx, pjAlice, 1, g.p.ID)
			return g.r.DeleteProject(ctx, projectChange(g.p.ID, 0, pr.Version))
		}, 0, true},
		"the team is deleted": {func(t *testing.T, g issueRig, iss IssueRow, task coremodel.Task) error {
			err := g.r.DeleteTeam(ctx, 1)
			return err
		}, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			forEachIssueDB(t, func(t *testing.T, g issueRig) {
				iss := g.issue(t, g.p.ID, "Rest", nil)
				task := g.mustWorkOn(t, ctx, iss.ID, pjBackend, pjAlice)
				link := urlLink("https://x.io/task")
				link.Kind, link.TargetID = projectmodel.LinkKindTask, task.ID
				g.copyLinks(t, iss.ID, 0, urlLink("https://github.com/o/r/pull/1"), docLink(pjSpec), link)
				// Another team's issue links the same doc, which Bob shares
				// with it too.
				other := docLink(pjSpec)
				other.TeamID, other.IssueID = 2, 9999
				if err := g.db.Create(&other).Error; err != nil {
					t.Fatal(err)
				}
				if err := c.change(t, g, iss, task); err != nil {
					t.Fatal(err)
				}
				var n int64
				g.db.Model(&projectmodel.IssueLink{}).Where("team_id = ?", 1).Count(&n)
				if n != c.left {
					t.Errorf("%d links left, want %d", n, c.left)
				}
				var others int64
				g.db.Model(&projectmodel.IssueLink{}).Where("team_id = ?", 2).Count(&others)
				if (others == 1) != c.others {
					t.Errorf("another team's link left: %d, want it %v", others, c.others)
				}
			})
		})
	}
}

func TestIssueLinkQueriesUseIndexes(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		if g.db.Dialector.Name() != "sqlite" {
			t.Skip("the plans are SQLite's")
		}
		iss := g.issue(t, g.p.ID, "Plan", nil)
		g.copyLinks(t, iss.ID, 0, urlLink("https://github.com/o/r/pull/1"))
		for _, tc := range []struct {
			name string
			q    func(tx *gorm.DB) *gorm.DB
		}{
			{"an issue's links", func(tx *gorm.DB) *gorm.DB {
				var rows []IssueLinkRow
				return issueLinkRows(tx, 0, teamT0).Where("addon_projects_issue_links.issue_id = ?", iss.ID).Order("addon_projects_issue_links.created_at ASC, addon_projects_issue_links.id ASC").Find(&rows)
			}},
			{"the links to a doc or a task", func(tx *gorm.DB) *gorm.DB {
				return tx.Where("target_id <> 0 AND target_id = ? AND kind = ?", pjSpec, projectmodel.LinkKindPano).Delete(&projectmodel.IssueLink{})
			}},
			{"a member's doc links", func(tx *gorm.DB) *gorm.DB {
				return tx.Where("target_id <> 0 AND team_id = ? AND kind = ? AND target_id IN (?)", 1, projectmodel.LinkKindPano,
					tx.Model(&teammodel.PanoDocShare{}).Select("doc_id").Where("team_id = ? AND user_id = ?", 1, pjBob)).Delete(&projectmodel.IssueLink{})
			}},
			{"an issue's link by key", func(tx *gorm.DB) *gorm.DB {
				var l projectmodel.IssueLink
				return tx.Where("issue_id = ? AND key_hash = ?", iss.ID, int64(1)).Find(&l)
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stmt := tc.q(g.db.Session(&gorm.Session{DryRun: true})).Statement
				rows, err := g.db.Raw("EXPLAIN QUERY PLAN "+stmt.SQL.String(), stmt.Vars...).Rows()
				if err != nil {
					t.Fatal(err)
				}
				defer rows.Close()
				for rows.Next() {
					var id, parent, unused int
					var detail string
					if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
						t.Fatal(err)
					}
					if strings.HasPrefix(detail, "SCAN addon_projects_issue_links") {
						t.Errorf("the plan scans: %q, for %s", detail, stmt.SQL.String())
					}
				}
			})
		}
	})
}

// The copy and the add count the cap under the issue's lock, and so wait
// for, and count, a link another change adds while it holds the row.
func TestIssueLinksWaitForTheIssueLock(t *testing.T) {
	ctx := context.Background()
	another := func(issueID int64) func(tx *gorm.DB) error {
		return func(tx *gorm.DB) error {
			l := urlLink("https://github.com/o/r/pull/99")
			l.TeamID, l.IssueID = 1, issueID
			return tx.Create(&l).Error
		}
	}
	for name, c := range map[string]func(t *testing.T, g issueRig) error{
		"a copy": func(t *testing.T, g issueRig) error {
			iss := g.issue(t, g.p.ID, "Busy", nil)
			var added int
			err := holdIssueLock(t, g.db, "addon_projects_issues", iss.ID, another(iss.ID), func() error {
				var err error
				_, added, err = g.r.CopyIssueLinks(ctx, IssueLinkCopy{IssueID: iss.ID, Links: []projectmodel.IssueLink{urlLink("https://github.com/o/r/pull/1")}, Max: 1, At: teamT0})
				return err
			})
			if err != nil || added != 0 {
				return fmt.Errorf("got %d added, %v", added, err)
			}
			return nil
		},
		"an add by hand": func(t *testing.T, g issueRig) error {
			iss := g.issue(t, g.p.ID, "Busy", nil)
			err := holdIssueLock(t, g.db, "addon_projects_issues", iss.ID, another(iss.ID), func() error {
				l := urlLink("https://github.com/o/r/pull/1")
				l.TeamID, l.IssueID = 1, iss.ID
				_, _, err := addIssueLink(ctx, g.r, l, 1, teammodel.PanoDocShare{}, act(), teamT0)
				return err
			})
			if !capReached(err, CapIssueLinks, 1) {
				return fmt.Errorf("got %v, want the links cap of 1", err)
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			forEachIssueDB(t, func(t *testing.T, g issueRig) {
				if g.db.Dialector.Name() != "postgres" {
					t.Skip("SQLite takes one writer at a time")
				}
				if err := c(t, g); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

// A failure of any statement a link change or read sends is returned.
func TestIssueLinkEveryStatementFailure(t *testing.T) {
	ctx := context.Background()
	for name, call := range map[string]func(t *testing.T, g issueRig, arm func()) error{
		"a copy": func(t *testing.T, g issueRig, arm func()) error {
			iss := g.issue(t, g.p.ID, "Copy", nil)
			arm()
			_, _, err := g.r.CopyIssueLinks(ctx, IssueLinkCopy{IssueID: iss.ID, Max: 9, At: teamT0,
				Links: []projectmodel.IssueLink{urlLink("https://github.com/o/r/pull/1"), docLink(pjSpec)}})
			return err
		},
		"a copy made again": func(t *testing.T, g issueRig, arm func()) error {
			iss := g.issue(t, g.p.ID, "Copy", nil)
			pr := urlLink("https://github.com/o/r/pull/1")
			g.copyLinks(t, iss.ID, 0, pr)
			arm()
			_, _, err := g.r.CopyIssueLinks(ctx, IssueLinkCopy{IssueID: iss.ID, Links: []projectmodel.IssueLink{pr}, At: teamT0, Again: true})
			return err
		},
		"the history of a task's link": func(t *testing.T, g issueRig, arm func()) error {
			iss := g.issue(t, g.p.ID, "Told", nil)
			g.copyLinks(t, iss.ID, 0, taskLinks(t, g.db)["shared"])
			arm()
			_, err := g.r.ListIssueActivities(ctx, iss.ID, pjAlice, 20, 0)
			return err
		},
		"an add": func(t *testing.T, g issueRig, arm func()) error {
			iss := g.issue(t, g.p.ID, "Add", nil)
			l := urlLink("https://github.com/o/r/pull/1")
			l.TeamID, l.IssueID = 1, iss.ID
			arm()
			_, _, err := addIssueLink(ctx, g.r, l, 9, teammodel.PanoDocShare{}, act(), teamT0)
			return err
		},
		"a doc added": func(t *testing.T, g issueRig, arm func()) error {
			iss := g.issue(t, g.p.ID, "Add", nil)
			l := docLink(pjPlan)
			l.TeamID, l.IssueID = 1, iss.ID
			arm()
			_, _, err := addIssueLink(ctx, g.r, l, 9, teammodel.PanoDocShare{ID: testIDs()}, act(), teamT0)
			return err
		},
		"one added back": func(t *testing.T, g issueRig, arm func()) error {
			iss := g.issue(t, g.p.ID, "Back", nil)
			l := urlLink("https://github.com/o/r/pull/1")
			l.TeamID, l.IssueID = 1, iss.ID
			row, _, err := addIssueLink(ctx, g.r, l, 0, teammodel.PanoDocShare{}, act(), teamT0)
			if err != nil {
				t.Fatal(err)
			}
			if err := g.r.RemoveIssueLink(ctx, issueChange(iss.ID, 0), row.ID); err != nil {
				t.Fatal(err)
			}
			l.ID = testIDs()
			arm()
			_, _, err = addIssueLink(ctx, g.r, l, 0, teammodel.PanoDocShare{}, act(), teamT0)
			return err
		},
		"a remove and the list": func(t *testing.T, g issueRig, arm func()) error {
			iss := g.issue(t, g.p.ID, "Remove", nil)
			l := urlLink("https://github.com/o/r/pull/1")
			l.TeamID, l.IssueID = 1, iss.ID
			row, _, err := addIssueLink(ctx, g.r, l, 0, teammodel.PanoDocShare{}, act(), teamT0)
			if err != nil {
				t.Fatal(err)
			}
			arm()
			if _, err := g.r.ListIssueLinks(ctx, iss.ID, 0, teamT0); err != nil {
				return err
			}
			return g.r.RemoveIssueLink(ctx, issueChange(iss.ID, 0), row.ID)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for n := 1; ; n++ {
				g := freshIssueRig(t)
				armed, seen := false, 0
				remove := failNthStatement(t, g.db, n, &armed, &seen)
				err := call(t, g, func() { armed = true })
				remove()
				if seen < n {
					if err != nil {
						t.Fatalf("with no failure: %v", err)
					}
					return
				}
				if !errors.Is(err, errTeamDB) {
					t.Fatalf("a failure at statement %d returned %v, want it", n, err)
				}
			}
		})
	}
}

// taskLinks seeds a task in each of Alice's workspaces, titled by it, and
// returns, by that title, its link as stored with no title given: its id.
func taskLinks(t *testing.T, db *gorm.DB) map[string]projectmodel.IssueLink {
	t.Helper()
	out := map[string]projectmodel.IssueLink{}
	for name, ws := range map[string]int64{"shared": pjBackend, "fork": pjFork, "private": pjPrivate, "hidden": pjHidden, "archived": pjArchived} {
		task := coremodel.Task{ID: testIDs(), UserID: pjAlice, WorkspaceID: ws, Title: name, Status: "ongoing", CreatedAt: teamT0, UpdatedAt: teamT0}
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		id := monoflake.ID(task.ID).String()
		url := "https://app.example/workspaces/" + monoflake.ID(ws).String() + "/tasks/" + id
		out[name] = projectmodel.IssueLink{ID: testIDs(), Kind: projectmodel.LinkKindTask, Provider: projectmodel.LinkProviderAgentRQ, URL: url,
			TargetID: task.ID, KeyHash: linkclass.KeyHash(url), Title: id, AddedByUserID: pjAlice}
	}
	return out
}

// sorted is titles in order, joined, as the links' order follows their ids.
func sorted(titles []string) string {
	s := slices.Clone(titles)
	slices.Sort(s)
	return strings.Join(s, ",")
}

// A task's link given no title shows the task's title while the team may
// read its tasks, and the title it was stored with otherwise.
func TestIssueLinksShowTheirTasksTitles(t *testing.T) {
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		iss := g.issue(t, g.p.ID, "Tasks", nil)
		links := taskLinks(t, g.db)
		for _, name := range []string{"shared", "fork", "private", "hidden", "archived"} {
			g.copyLinks(t, iss.ID, 0, links[name])
		}
		want := []string{"shared", "fork", monoflake.ID(links["private"].TargetID).String(), monoflake.ID(links["hidden"].TargetID).String(), monoflake.ID(links["archived"].TargetID).String()}
		if got := sorted(g.shown(t, iss.ID)); got != sorted(want) {
			t.Errorf("shown %v, want %v", got, sorted(want))
		}
		// Renamed, it shows its new title; gone, the stored one.
		g.db.Model(&coremodel.Task{}).Where("id = ?", links["shared"].TargetID).Update("title", "renamed")
		g.db.Where("id = ?", links["fork"].TargetID).Delete(&coremodel.Task{})
		want[0], want[1] = "renamed", monoflake.ID(links["fork"].TargetID).String()
		if got := sorted(g.shown(t, iss.ID)); got != sorted(want) {
			t.Errorf("after a rename and a delete: shown %v, want %v", got, sorted(want))
		}
		// Added by hand, it shows it as it is added, with no title or its
		// id; a title given stays.
		other := g.issue(t, g.p.ID, "By hand", nil)
		for i, tc := range []struct{ title, want string }{
			{monoflake.ID(links["shared"].TargetID).String(), "renamed"},
			{"", "renamed"},
			{"Spike task", "Spike task"},
		} {
			l := links["shared"]
			l.ID, l.IssueID, l.TeamID, l.KeyHash, l.Title = testIDs(), other.ID, 1, int64(i+1), tc.title
			row, _, err := addIssueLink(context.Background(), g.r, l, 0, teammodel.PanoDocShare{}, teammodel.TeamManagementActivity{}, teamT0)
			if err != nil || row.Title != tc.want {
				t.Errorf("added by hand as %q: %q, %v; want %q", tc.title, row.Title, err, tc.want)
			}
		}
		if got := sorted(g.shown(t, other.ID)); got != "Spike task,renamed,renamed" {
			t.Errorf("by hand, shown %v", got)
		}
	})
}

// The reader's own tasks show their titles to them alone, in a workspace the
// team may not read too; the issue's history names the links as the list does.
func TestIssueLinksShowTheReaderTheirOwnTasksTitles(t *testing.T) {
	ctx := context.Background()
	forEachIssueDB(t, func(t *testing.T, g issueRig) {
		iss := g.issue(t, g.p.ID, "Own", nil)
		links := taskLinks(t, g.db)
		names := []string{"shared", "private", "hidden", "archived"}
		for _, name := range names {
			g.copyLinks(t, iss.ID, 0, links[name])
		}
		id := func(name string) string { return links[name].Title }
		teams := []string{"shared", id("private"), id("hidden"), id("archived")}
		for reader, want := range map[int64][]string{pjAlice: names, pjBob: teams, 0: teams} {
			rows, err := g.r.ListIssueLinks(ctx, iss.ID, reader, teamT0)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, l := range rows {
				got = append(got, l.Title)
				one, err := g.r.GetIssueLinkRow(ctx, l.ID, reader, teamT0)
				if err != nil || one.Title != l.Title {
					t.Errorf("reader %d: one link %q, %v; listed %q", reader, one.Title, err, l.Title)
				}
			}
			if sorted(got) != sorted(want) {
				t.Errorf("reader %d: listed %v, want %v", reader, got, want)
			}
		}
		// The history: a removed link keeps its name, and one that is no
		// task's is as it was stored.
		if err := g.r.RemoveIssueLink(ctx, issueChange(iss.ID, 0), links["private"].ID); err != nil {
			t.Fatal(err)
		}
		pr := urlLink("https://github.com/o/r/pull/1")
		g.copyLinks(t, iss.ID, 0, pr)
		for reader, want := range map[int64][]string{pjAlice: append(names, "private", pr.Title), pjBob: append(teams, id("private"), pr.Title)} {
			acts, err := g.r.ListIssueActivities(ctx, iss.ID, reader, 20, 0)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, a := range acts {
				if a.Action == projectmodel.IssueActionLinkAdded || a.Action == projectmodel.IssueActionLinkRemoved {
					got = append(got, a.LinkTitle)
				}
			}
			if sorted(got) != sorted(want) {
				t.Errorf("reader %d: history %v, want %v", reader, got, want)
			}
		}
	})
}

// addIssueLink adds a link as the issue controller does: a member's, a Pano
// doc readied first, under the issue's lock, shown again when it was removed,
// else counted against max (0 is no cap). shared reports a doc the change
// shared with the team.
func addIssueLink(ctx context.Context, r Repository, l projectmodel.IssueLink, max int64, share teammodel.PanoDocShare, shareAct teammodel.TeamManagementActivity, now time.Time) (out IssueLinkRow, shared bool, err error) {
	err = r.Transaction(ctx, func(tx Repository) error {
		if l.Kind == projectmodel.LinkKindPano {
			title, made, err := tx.LinkPanoDoc(ctx, l.TeamID, l.AddedByUserID, l.TargetID, now, share, shareAct)
			if err != nil {
				return err
			}
			if l.Title == "" {
				l.Title = title
			}
			shared = made
		} else if _, err := tx.GetTeamMember(ctx, l.TeamID, l.AddedByUserID); err != nil {
			return err
		}
		iss, err := tx.LockIssue(ctx, l.IssueID)
		if err != nil {
			return err
		}
		if iss.TeamID != l.TeamID {
			return coredb.ErrNotFound
		}
		old, err := tx.GetIssueLinkByKey(ctx, l.IssueID, l.KeyHash)
		switch {
		case err == nil && old.RemovedAt == nil:
			return ErrIssueLinkExists
		case err == nil:
			l.ID, l.Source = old.ID, projectmodel.IssueLinkSourceManual
			if err := tx.RestoreIssueLink(ctx, l); err != nil {
				return err
			}
		case !errors.Is(err, coredb.ErrNotFound):
			return err
		default:
			if max > 0 {
				n, err := tx.CountIssueLinks(ctx, l.IssueID)
				if err != nil {
					return err
				}
				if n >= max {
					return &ProjectCapReached{Cap: CapIssueLinks, Limit: max}
				}
			}
			l.Source, l.CreatedAt = projectmodel.IssueLinkSourceManual, now
			if l, err = tx.CreateIssueLink(ctx, l); err != nil {
				return err
			}
		}
		if err := tx.LogIssueLinkAdded(ctx, iss, l, now); err != nil {
			return err
		}
		out, err = tx.GetIssueLinkRow(ctx, l.ID, 0, now)
		return err
	})
	if err != nil {
		return IssueLinkRow{}, false, err
	}
	return out, shared, nil
}
