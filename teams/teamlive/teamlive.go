// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teamlive tells teammates' open pages of their teams' changes, on
// the add-on API: a task change of a shared workspace reaches it through
// Host.Events, the task through Host.LiveTask, and each teammate's pages
// through Host.Live.
package teamlive

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/again"
	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/teams/teamapi"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

// Repository is what the fan-out reads.
type Repository interface {
	ListTeamReaders(ctx context.Context, workspaceID int64) ([]teamrepo.TeamReader, error)
	TeamWorkspaceInfo(ctx context.Context, workspaceID int64) (teamrepo.TeamWorkspaceRow, error)
	ListTeamMembers(ctx context.Context, teamID int64) ([]teamrepo.TeamMemberWithUser, error)
}

// Live is the add-on API the fan-out tells pages through, as a Host gives
// it.
type Live struct {
	Live         func(userID int64, e addon.LiveEvent)
	Listening    func(userID int64) bool
	AnyListening func() bool
	LiveTask     func(ctx context.Context, e addon.Event) (addon.LiveTask, error)
	// Users names a shared task's owner; nil leaves the row's name.
	Users people.Users
	// Sleep waits between two reads that fail; nil is again.Sleep.
	Sleep func(ctx context.Context, d time.Duration) bool
}

// retry makes the reads of what until they succeed: a page that is not told
// of a change shows what was until it is loaded again. read tells the pages
// once it has read everything, so none is told twice.
func (l Live) retry(ctx context.Context, what string, id int64, read func() error) {
	failed := false
	err := again.Do(ctx, l.Sleep, again.Longest, func() error {
		err := read()
		if err != nil && !failed {
			failed = true
			zlog.Warn().Err(err).Int64("id", id).Msg("[teams] failed to read " + what)
		}
		return err
	})
	if err != nil && ctx.Err() == nil {
		zlog.Error().Err(err).Int64("id", id).Msg("[teams] the open pages were not told of a change: failed to read " + what)
	}
}

// eventPrefix starts the type of an event a team member is sent for a
// team's change: "team.task.created" and so on. A type of its own keeps it
// out of the pages that list the account's own tasks.
const eventPrefix = "team."

// Run tells teammates of each task change events carries, each in its own
// goroutine as the server's own pages are told, until events closes: a slow
// read holds up no other change, and events is taken as fast as it comes,
// so none is dropped for want of a reader. It returns once the changes in
// flight are told; when ctx ends, so do their reads.
func Run(ctx context.Context, repo Repository, live Live, events <-chan addon.Event) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for e := range events {
		wg.Go(func() { TaskChanged(ctx, repo, live, e) })
	}
}

// TaskChanged sends a task event of a workspace to every member of a team
// who reads it there and has their account stream open, tagged with the
// team. Who reads it is asked at every event, so a share withdrawn, a member
// gone or a workspace archived stops the events at once. A task is sent as
// the team's task list shows it, with its owner and shared name, the same in
// every team; one moved out of the workspace since the event is no longer
// its readers' business. Nothing is read while no page at all is open. A read
// that fails is made again, and all of them with it: who reads it, and the
// task, are as they are when it is sent.
func TaskChanged(ctx context.Context, repo Repository, live Live, e addon.Event) {
	if e.Resource != "task" && e.Resource != "message" {
		return
	}
	live.retry(ctx, "a shared workspace's task", e.WorkspaceID, func() error { return tellTask(ctx, repo, live, e) })
}

// tellTask is one try of TaskChanged. It fails, with nobody told, when
// something could not be read.
func tellTask(ctx context.Context, repo Repository, live Live, e addon.Event) error {
	if !live.AnyListening() {
		return nil
	}
	readers, err := repo.ListTeamReaders(ctx, e.WorkspaceID)
	if err != nil {
		return err
	}
	var listening []teamrepo.TeamReader
	for _, rd := range readers {
		if live.Listening(rd.UserID) {
			listening = append(listening, rd)
		}
	}
	if len(listening) == 0 {
		return nil
	}
	lt, err := live.LiveTask(ctx, e)
	if errors.Is(err, addon.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if lt.Type == "" || lt.WorkspaceID != e.WorkspaceID {
		return nil
	}
	var task map[string]json.RawMessage
	var shown teamrepo.TeamWorkspaceRow
	if lt.Type != "task.deleted" {
		if err := json.Unmarshal(lt.Payload, &task); err != nil || task == nil {
			zlog.Warn().Err(err).Int64("workspace", e.WorkspaceID).Msg("[teams] failed to read a shared task")
			return nil
		}
		shown, err = repo.TeamWorkspaceInfo(ctx, e.WorkspaceID)
		if errors.Is(err, addon.ErrNotFound) {
			return nil // deleted since
		}
		if err == nil {
			err = live.Users.Name(ctx, []people.Person{{ID: shown.UserID, Name: &shown.OwnerName, Picture: &shown.OwnerPicture}})
		}
		if err != nil {
			return err
		}
	}
	for _, rd := range listening {
		var payload any = lt.Payload
		if task != nil {
			tt, err := teamapi.FromTaskViewToTeamTaskView(task, teamWorkspace(shown), rd.TeamID)
			if err != nil {
				// This reader's copy alone: the others are still told.
				zlog.Warn().Err(err).Int64("workspace", e.WorkspaceID).Int64("team", rd.TeamID).Msg("[teams] failed to read a shared task")
				continue
			}
			payload = tt
		}
		live.Live(rd.UserID, addon.LiveEvent{Type: eventPrefix + lt.Type, Scope: rd.TeamID, Payload: payload})
	}
	return nil
}

// skillEvents name the event a team skill change is sent as, after the team
// prefix: "team.skill.created" and so on, by the action Teams counts it as.
var skillEvents = map[string]string{
	teamentity.CountTeamSkillCreate: "skill.created",
	teamentity.CountTeamSkillDelete: "skill.deleted",
	teamentity.CountTeamSkillGive:   "skill.given",
	teamentity.CountTeamSkillOptIn:  "skill.optedIn",
	teamentity.CountTeamSkillOptOut: "skill.optedOut",
}

// SkillChanged tells every member of team teamID with their account stream
// open that skill skillID, one of the team's, changed by action, one of
// skillEvents' actions, so an open team page or Skills tab reads them
// again. Another action is not told.
func SkillChanged(ctx context.Context, repo Repository, live Live, action string, teamID, skillID int64) {
	name, ok := skillEvents[action]
	if !ok {
		return
	}
	live.retry(ctx, "a team's members", teamID, func() error {
		if !live.AnyListening() {
			return nil
		}
		members, err := repo.ListTeamMembers(ctx, teamID)
		if err != nil {
			return err
		}
		e := addon.LiveEvent{Type: eventPrefix + name, Scope: teamID,
			Payload: map[string]string{"id": monoflake.ID(skillID).String()}}
		for _, m := range members {
			if live.Listening(m.UserID) {
				live.Live(m.UserID, e)
			}
		}
		return nil
	})
}

// teamWorkspace is w, a shared workspace's row, as a team's pages show it.
func teamWorkspace(w teamrepo.TeamWorkspaceRow) teamentity.TeamWorkspace {
	return teamentity.TeamWorkspace{
		ID: w.ID, Name: w.Name, ForkOfID: w.ForkOfID, TeamWorkspaceID: w.TeamWorkspaceID, SharedName: w.SharedName,
		OwnerID: w.UserID, OwnerName: w.OwnerName, OwnerPicture: w.OwnerPicture, Tasks: !w.HideTasks,
	}
}
