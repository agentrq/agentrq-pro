// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

func b62(id int64) string { return monoflake.ID(id).String() }

// Once the server resets root's id, root leads its projects, and its issues,
// their history and links name it, as before, and it can change them,
// whatever Projects was at the reset: on, off, without a license or not
// linked. Bob's own stay his.
func TestServer_RootKeepsItsProjectsAtItsNewID(t *testing.T) {
	const rootWas, root, bob = int64(482467435371298900), int64(1), int64(482467435371298818)
	fakeCover(t)
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		return AddOn.Build(h)
	}
	// Teams without its license, which only its own tests can stand in for:
	// its tables, its hook and the catch-up of its build.
	team := teams.AddOn
	team.Build = func(h addon.Host) (addon.Parts, error) {
		return addon.Parts{}, accountid.CatchUp(context.Background(), h, team.Hooks.AccountIDReset)
	}
	// Root's name where an accounts add-on keeps the accounts: the server's.
	const rootName = "Root Administrator"
	accountidtest.Reset{
		AddOn: licensed, Needs: []addon.AddOn{team}, Root: rootWas,
		Before: func(t *testing.T, s *servertest.Server, _ string) {
			accountidtest.AddUser(t, s, rootWas, "Root")
			accountidtest.AddUser(t, s, bob, "Bob")
			s.AddWorkspace(100, rootWas, "roots")
			now := time.Now()
			issue := func(id, number, by, to int64) *projectmodel.Issue {
				return &projectmodel.Issue{ID: id, TeamID: 10, Number: number, ProjectID: 20, Title: "Ship", TitleKey: "ship", Status: projectmodel.IssueStatusNotStarted,
					CreatorUserID: by, AssigneeUserID: to, WorkerUserID: by, Version: 1, CreatedAt: now, UpdatedAt: now}
			}
			history := func(second, by, from, to int64, action projectmodel.IssueAction) *projectmodel.IssueActivity {
				return &projectmodel.IssueActivity{TeamID: 10, IssueID: 40, ActorUserID: by, Action: action, FromValue: from, ToValue: to, CreatedAt: now.Add(time.Duration(second) * time.Second)}
			}
			for _, row := range []any{
				&teammodel.Team{ID: 10, Name: "core", Version: 1},
				&teammodel.TeamMember{ID: 1, TeamID: 10, UserID: rootWas}, &teammodel.TeamMember{ID: 2, TeamID: 10, UserID: bob},
				&teammodel.TeamWorkspace{ID: 50, TeamID: 10, Name: "roots", NameKey: "roots", Version: 1},
				&teammodel.WorkspaceShare{ID: 1, TeamID: 10, WorkspaceID: 100, UserID: rootWas, TeamWorkspaceID: 50},
				&projectmodel.TeamKey{TeamID: 10, IssueKey: "ENG", LastNumber: 2},
				&projectmodel.Project{ID: 20, TeamID: 10, Name: "Launch", NameKey: "launch", Status: projectmodel.ProjectStatusOngoing, LeadUserID: rootWas, CreatedByUserID: rootWas, CreatedAt: now, UpdatedAt: now, Version: 1},
				&projectmodel.ProjectWorkspace{ID: 1, TeamID: 10, ProjectID: 20, WorkspaceID: 100, UserID: rootWas, CreatedAt: now},
				issue(40, 1, rootWas, rootWas), issue(41, 2, bob, bob),
				history(1, rootWas, 0, 0, projectmodel.IssueActionCreated),
				history(2, bob, bob, rootWas, projectmodel.IssueActionAssigneeChanged),
				// A task whose id is root's old one, which stays.
				history(3, rootWas, 0, rootWas, projectmodel.IssueActionTaskLinked),
				&projectmodel.IssueLink{TeamID: 10, IssueID: 40, Kind: projectmodel.LinkKindExternal, URL: "https://example.com", Title: "x", Source: projectmodel.IssueLinkSourceManual, AddedByUserID: rootWas, CreatedAt: now},
			} {
				if err := s.DB().Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
		},
		After: func(t *testing.T, s *servertest.Server) {
			call := func(user int64, method, path, body string, into any) {
				t.Helper()
				code, answer := s.Call(user, method, "/teams/"+b62(10)+path, body)
				if code >= http.StatusMultipleChoices {
					t.Fatalf("%s %s answered %d %s", method, path, code, answer)
				}
				if into != nil {
					if err := json.Unmarshal([]byte(answer), into); err != nil {
						t.Fatalf("%s %s answered %s: %v", method, path, answer, err)
					}
				}
			}
			for _, member := range []int64{root, bob} {
				var project, issue, bobs, history json.RawMessage
				call(member, "GET", "/projects/"+b62(20), "", &project)
				call(member, "GET", "/issues/"+b62(40), "", &issue)
				call(member, "GET", "/issues/"+b62(41), "", &bobs)
				call(member, "GET", "/issues/"+b62(40)+"/history", "", &history)
				var acts struct {
					Activities []struct{ Action, FromID, ToID, TaskID, To string }
				}
				if err := json.Unmarshal(history, &acts); err != nil {
					t.Fatal(err)
				}
				if a := acts.Activities; len(a) != 3 || a[1].FromID != b62(bob) || a[1].ToID != b62(root) || a[1].To != rootName || a[2].TaskID != b62(rootWas) {
					t.Errorf("the history reads %s", history)
				}
				for what, body := range map[string]string{"project": string(project), "issue": string(issue)} {
					if !strings.Contains(body, b62(root)) || strings.Contains(body, b62(rootWas)) {
						t.Errorf("the %s reads %s", what, body)
					}
				}
				if strings.Contains(string(bobs), `"`+b62(root)+`"`) {
					t.Errorf("Bob's issue reads %s", bobs)
				}
			}
			call(root, "PATCH", "/projects/"+b62(20), `{"version":1,"name":"Landing"}`, nil)
			call(root, "PATCH", "/issues/"+b62(40), fmt.Sprintf(`{"version":1,"assigneeUserId":%q}`, b62(bob)), nil)
			call(root, "DELETE", "/projects/"+b62(20)+"/workspaces/"+b62(100), "", nil)
			call(root, "DELETE", "/issues/"+b62(40)+"?version=2", "", nil)
			// A session from before the reset is root's still.
			call(rootWas, "GET", "/projects/"+b62(20), "", nil)
		},
	}.OnEveryServer(t)
}

// Projects' rows are root's by its new id once it is built, before it
// starts: an event in between finds root in its team, and does not delete
// root's trigger as one whose owner left. A build whose catch-up fails does
// not go on.
func TestBuildCatchesUp(t *testing.T) {
	const was, now = int64(9001), int64(9002)
	db := openDB(t)
	h, _ := host(t, db)
	if err := db.Create(&projectmodel.Project{ID: 9020, TeamID: 9010, Name: "a", NameKey: "a", LeadUserID: was}).Error; err != nil {
		t.Fatal(err)
	}
	down := errors.New("database unavailable")
	for _, c := range []struct {
		err  error
		lead int64
	}{{down, was}, {nil, now}} {
		h.AccountIDResets = func(context.Context, time.Time) ([]addon.AccountIDReset, error) {
			return []addon.AccountIDReset{{OldID: was, NewID: now}}, c.err
		}
		var p projectmodel.Project
		if _, err := build(h); !errors.Is(err, c.err) || db.First(&p, 9020).Error != nil || p.LeadUserID != c.lead {
			t.Errorf("the log answering %v: build = %v, and the project's lead is %d, want %d", c.err, err, p.LeadUserID, c.lead)
		}
	}
}
