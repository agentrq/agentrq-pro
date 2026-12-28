// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projects

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/projects/internal/coremodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// A share ending, or holding its tasks back, while its workspace is deleted
// or archived, or its account emptied: whichever comes first, both finish.
// Only Postgres lets the two overlap.
func TestServer_UnsharingWhileTheWorkspaceGoes(t *testing.T) {
	if os.Getenv("AGENTRQ_TEST_POSTGRES_DSN") == "" {
		t.Skip("SQLite takes one change at a time")
	}
	fakeCover(t)
	licensed := AddOn
	licensed.Build = func(h addon.Host) (addon.Parts, error) {
		h.LicenseEdition, h.LicenseKey, h.LicenseNames = "commercial", "good", []string{"agentrq.example"}
		return AddOn.Build(h)
	}
	// Teams without its license, which only its own tests can stand in for:
	// its tables and its hooks, with its store beside them.
	team := teams.AddOn
	team.Build = func(h addon.Host) (addon.Parts, error) {
		return addon.Parts{}, accountid.CatchUp(context.Background(), h, team.Hooks.AccountIDReset)
	}
	s := servertest.Start(t, servertest.Options{
		AddOns:   []addon.AddOn{team, licensed, addontest.SignInAddOn(), addontest.AccountsAddOn()},
		Config:   map[string]string{"projects": "enabled: true"},
		Postgres: true,
	})
	host, ctx, now := s.Host("projects"), context.Background(), time.Now().UTC()
	store := teamrepo.New(host.DB, teamrepo.Deps{WorkspaceUnshared: projectrepo.TeamHooks(hookSlot).WorkspaceUnshared})

	// Each case has its own account, with a workspace shared with a team, and
	// a task in it that works on the team's issue: all of them have the id at.
	at := int64(1000)
	ids := func() int64 { at++; return at }
	act := func() teammodel.TeamManagementActivity {
		return teammodel.TeamManagementActivity{ID: ids(), Details: "{}", CreatedAt: now}
	}
	shareOf := func(id int64) teammodel.WorkspaceShare {
		return teammodel.WorkspaceShare{ID: id, TeamID: id, WorkspaceID: id, UserID: id, TeamWorkspaceID: id, CreatedAt: now, UpdatedAt: now}
	}
	hide := func(id int64) error {
		share := shareOf(id)
		share.HideTasks = true
		_, _, err := store.SetWorkspaceShare(ctx, share, teammodel.TeamWorkspace{ID: ids(), Name: "work", NameKey: "work", Version: 1}, ids, 1, act())
		return err
	}
	// Starting the team's mission holds the workspace too.
	const startsMission = "holding its tasks back and starting the team's mission"
	unshares := map[string]func(id int64) error{
		"holding its tasks back": hide,
		startsMission:            hide,
		"unsharing": func(id int64) error {
			_, err := store.DeleteWorkspaceShare(ctx, id, id, id, 1, act(), func(*gorm.DB, time.Time) error { return nil })
			return err
		},
	}
	answered := func(code int, body string) error {
		if code >= http.StatusMultipleChoices {
			return errors.New(body)
		}
		return nil
	}
	leaves := map[string]func(id int64) error{
		"deleted":  func(id int64) error { return answered(s.Call(id, "DELETE", "/workspaces/"+b62(id), "")) },
		"archived": func(id int64) error { return answered(s.Call(id, "POST", "/workspaces/"+b62(id)+"/archive", "")) },
		"emptied": func(id int64) error {
			return host.EmptyAccount(ctx, id, func(*gorm.DB) error { return nil })
		},
	}
	// both runs first until it comes to op on table, then second until it
	// waits, or is done, then the rest of first.
	both := func(t *testing.T, op, table string, checkTeam int64, first, second func() error) (error, error) {
		var came atomic.Bool
		done := make(chan error, 1)
		meet := func(tx *gorm.DB) error {
			if !came.CompareAndSwap(false, true) {
				return nil
			}
			go func() { done <- second() }()
			// Ask the connection holding the rows. A fixed pause can miss
			// the overlap entirely on a busy machine.
			conn := tx.Statement.ConnPool
			for until := time.Now().Add(time.Minute); time.Now().Before(until); {
				var waits bool
				if err := conn.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND pg_backend_pid() = ANY(pg_blocking_pids(pid)))").Scan(&waits); err != nil {
					return err
				}
				if waits {
					// Emptying must still be able to end the team. Retrying
					// a deadlock can otherwise hide a reversed lock order.
					if checkTeam != 0 {
						_, err := conn.ExecContext(ctx, "SELECT id FROM addon_teams_teams WHERE id = $1 FOR UPDATE NOWAIT", checkTeam)
						return err
					}
					return nil
				}
				select {
				case err := <-done:
					done <- err
					return nil
				case <-time.After(5 * time.Millisecond):
				}
			}
			return errors.New("second operation neither waited nor finished")
		}
		if op == "empty" {
			// EmptyAccount checks that the account is still due after
			// locking tasks, before it takes any workspace.
			first = func() error { return host.EmptyAccount(ctx, checkTeam, meet) }
		} else {
			s.FailDB(func(did string, tx *gorm.DB) error {
				if did == op && tx.Statement.Table == table {
					return meet(tx)
				}
				return nil
			})
			defer s.FailDB(nil)
		}
		err := first()
		if !came.Load() {
			t.Fatalf("it never came to %s of %s", op, table)
		}
		return err, <-done
	}
	for what, unshare := range unshares {
		for how, leave := range leaves {
			for _, alone := range []bool{false, true} {
				// Where the first stops for the second: it holds the tasks, or
				// is about to write the share.
				stages := []string{"it goes first", "the tasks held", "the share next"}
				if how == "emptied" && alone {
					stages = append(stages, "before the workspace")
				}
				for _, stops := range stages {
					name := what + ", " + how
					if alone {
						name += ", alone in the team"
					}
					name += ", " + stops
					t.Run(name, func(t *testing.T) {
						id := ids()
						s.AddUser(id, fmt.Sprint("Alice", id))
						s.AddWorkspace(id, id, "work")
						share := shareOf(id)
						share.OwnMission = what == startsMission
						rows := []any{
							&teammodel.Team{ID: id, Name: "core", Version: 1}, &teammodel.TeamMember{ID: id, TeamID: id, UserID: id},
							&teammodel.TeamWorkspace{ID: id, TeamID: id, Name: "work", NameKey: "work", Version: 1}, &share,
							&projectmodel.TeamKey{TeamID: id, IssueKey: "ENG", LastNumber: 1},
							&projectmodel.Project{ID: id, TeamID: id, Name: "Launch", NameKey: "launch", Status: projectmodel.ProjectStatusOngoing, CreatedAt: now, UpdatedAt: now, Version: 1},
							&projectmodel.ProjectWorkspace{ID: id, TeamID: id, ProjectID: id, WorkspaceID: id, UserID: id, CreatedAt: now},
							&projectmodel.Issue{ID: id, TeamID: id, Number: 1, ProjectID: id, Title: "Ship", TitleKey: "ship", Status: projectmodel.IssueStatusOngoing, TaskID: id, Version: 1, CreatedAt: now, UpdatedAt: now},
							&coremodel.Task{ID: id, UserID: id, WorkspaceID: id, Title: "Ship", Status: "ongoing", CreatedAt: now, UpdatedAt: now},
							&projectmodel.IssueTask{TaskID: id, IssueID: id, CreatedAt: now},
						}
						if !alone {
							rows = append(rows, &teammodel.TeamMember{ID: ids(), TeamID: id, UserID: 1})
						}
						for _, row := range rows {
							if err := s.DB().Create(row).Error; err != nil {
								t.Fatal(err)
							}
						}
						unshare, leave := func() error { return unshare(id) }, func() error { return leave(id) }
						var unshared, left error
						switch op := "update"; stops {
						case "before the workspace":
							left, unshared = both(t, "empty", "", id, nil, unshare)
						case "it goes first":
							var checkTeam int64
							if how == "emptied" && alone {
								checkTeam = id
							}
							left, unshared = both(t, "delete", "addon_projects_issue_tasks", checkTeam, leave, unshare)
						case "the tasks held":
							unshared, left = both(t, "delete", "addon_projects_issue_tasks", 0, unshare, leave)
						case "the share next":
							if what == "unsharing" {
								op = "delete"
							}
							unshared, left = both(t, op, "addon_teams_workspace_shares", 0, unshare, leave)
						}
						// Nothing is left to unshare once the workspace is gone.
						if errors.Is(unshared, addon.ErrNotFound) && how != "archived" {
							unshared = nil
						}
						if unshared != nil || left != nil {
							t.Errorf("%s gave %v, the workspace %s %v", what, unshared, how, left)
						}
						var on int64
						if s.DB().Model(&projectmodel.IssueTask{}).Where("issue_id = ?", id).Count(&on); on != 0 {
							t.Errorf("%d tasks are still on the issue", on)
						}
					})
				}
			}
		}
	}
}
