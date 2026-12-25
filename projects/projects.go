// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package projects is the projects add-on: a team's projects, their
// milestones, links and workspaces, and their issues, which a member's
// task works on. A server built with it imports it for its init.
package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/projects/internal/issue"
	"github.com/agentrq/agentrq-pro/projects/internal/issuelink"
	"github.com/agentrq/agentrq-pro/projects/internal/license"
	"github.com/agentrq/agentrq-pro/projects/internal/project"
	"github.com/agentrq/agentrq-pro/projects/internal/projectapi"
	"github.com/agentrq/agentrq-pro/projects/internal/projectconfig"
	"github.com/agentrq/agentrq-pro/projects/internal/projectentity"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectlive"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmapper"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmcp"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq-pro/projects/internal/ratelimit"
	"github.com/agentrq/agentrq-pro/projects/internal/workspacetools"
	"github.com/agentrq/agentrq-pro/teams"
	"github.com/agentrq/agentrq/backend/addon"
)

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:       "projects",
	Block:      projectconfig.Block,
	Defaults:   []byte(projectconfig.Defaults),
	Models:     projectmodel.Models(),
	Hooks:      projectrepo.Hooks(hookSlot),
	Check:      check,
	Build:      build,
	Telemetry:  projectevent.Telemetry(),
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "hi@agentrq.com",
	LicenseSubject: "Commercial License for Projects Add-on",
}

// hookSlot is whom the hooks tell of their changes: they run while the
// add-on is off too, and tell nobody until Build sets it.
var hookSlot = &projectrepo.HookSlot{}

// init registers the add-on, and its part in Teams' own changes on Teams'
// hook list: Teams, which this package imports, registered first.
func init() {
	addon.Register(AddOn)
	teams.AddHooks(projectrepo.TeamHooks(hookSlot))
}

// now is the clock license keys are checked by, checkLicense the check a
// save makes, cover the one the start makes, and teamsBuilt whether Teams
// was built in this start; tests replace them.
var (
	now          = time.Now
	checkLicense = license.Check
	cover        = license.Cover
	teamsBuilt   = teams.Built
)

// errTeamsOff is Build's answer when Teams was not built in this start: a
// team's projects need its teams, members and shares, so the add-on stays
// off, and the server starts without it. Its hooks still run.
var errTeamsOff = fmt.Errorf("projects: the Teams add-on is off; turn Teams on (teams.enabled), with a license that covers it, for projects: %w", addon.ErrDependencyOff)

// check refuses a block an admin may not save: a negative cap, or a license
// key that is set and is not genuine, or not for this add-on. AgentRQ runs
// it at every start too, so a key that has merely ended passes: it must not
// stop the server, and the start logs it.
func check(c addon.Config) error {
	cfg, err := projectconfig.Load(c)
	if err != nil {
		return err
	}
	if strings.TrimSpace(cfg.LicenseKey) == "" {
		return nil
	}
	_, err = checkLicense(cfg.LicenseKey, now())
	if errors.Is(err, license.ErrNotCurrent) {
		return nil
	}
	return err
}

// licensed is nil when the server's license covers the add-on, and logs the
// license; otherwise it is addon.ErrNotLicensed, with the reason, and the
// server starts without the add-on. Its own key is tried first, then the
// server's.
func licensed(h addon.Host, own string) error {
	names := h.LicenseNames
	var errs []error
	for _, key := range keysFor(own, h.LicenseKey) {
		l, err := cover(h.LicenseEdition, key, names, now())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !l.ExpiresAt.IsZero() && l.ExpiresAt.Before(now()) {
			zlog.Warn().Str("server", l.ServerName).Time("ended", l.ExpiresAt).Time("off after", l.ExpiresAt.Add(license.Grace)).Str("public_key", license.PublicKey()).
				Msg("[projects] the license key has ended: renew it, or the add-on is off at the first start after its grace")
			return nil
		}
		ev := zlog.Info().Str("server", l.ServerName).Str("type", l.Type).Str("public_key", license.PublicKey())
		if !l.ExpiresAt.IsZero() {
			ev = ev.Time("until", l.ExpiresAt)
		}
		ev.Msg("[projects] licensed")
		return nil
	}
	if len(errs) == 0 {
		errs = append(errs, license.ErrNoKey)
	}
	err := errors.Join(errs...)
	if errors.Is(err, license.ErrNotThisServer) {
		zlog.Warn().Err(err).Strs("accepted", names).
			Msg("[projects] off: the license key names another server; a key must name one of the names this server's own license accepts")
	}
	return fmt.Errorf("projects: %w; for a license, email hi@agentrq.com: %w", err, addon.ErrNotLicensed)
}

// keysFor are the keys an add-on tries, its own and then the server's, each
// once: one key from Contextual, Inc. may license the server and its
// add-ons together.
func keysFor(own, server string) []string {
	var keys []string
	for _, k := range []string{strings.TrimSpace(own), strings.TrimSpace(server)} {
		if k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// build makes the add-on's parts once Teams is built and the license
// covers it.
func build(h addon.Host) (addon.Parts, error) {
	if !teamsBuilt() {
		return addon.Parts{}, errTeamsOff
	}
	cfg, err := projectconfig.Load(h.Config)
	if err != nil {
		return addon.Parts{}, err
	}
	if err := licensed(h, cfg.LicenseKey); err != nil {
		return addon.Parts{}, err
	}
	repo := projectrepo.New(h.DB, h.Caller)
	live := projectlive.New(repo, projectlive.Host{Count: h.Count, Live: h.Live, Listening: h.Listening,
		AnyListening: h.AnyListening, Events: h.Events})
	links := issuelink.New(issuelink.Params{Repository: repo, Events: live, Caller: h.Caller, NextID: h.NextID,
		Origin: h.Origin, Origins: h.Origins, MaxLinksPerIssue: cfg.MaxLinksPerIssue})
	limits := createLimits{projects: ratelimit.NewBudget(cfg.MaxCreatesPerMinute), issues: ratelimit.NewBudget(cfg.MaxCreatesPerMinute)}
	projects := project.New(project.Params{Repository: repo, NextID: h.NextID, Events: live, Caller: h.Caller,
		Limiter: limits, Origin: h.Origin, Origins: h.Origins, Caps: projectconfig.ProjectCaps(cfg)})
	issues := issue.New(issue.Params{Repository: repo, CreateTask: h.CreateTask, Bodies: links, Agents: agentNames(h.AgentNames), NextID: h.NextID,
		Events: live, Caller: h.Caller, Limiter: limits, Origin: h.Origin, Origins: h.Origins, Caps: projectconfig.IssueCaps(cfg)})
	ws := workspacetools.TeamParts{Projects: projects, Issues: issues, Shares: repo}
	hookSlot.Set(projectrepo.HookHost{Caller: h.Caller, Notify: live})
	return addon.Parts{
		Routes:                 projectapi.Routes(projects, issues, h.UserID),
		Start:                  start(h, live.Follow),
		Messages:               links.FromMessage,
		WorkspaceTools:         workspacetools.Tools(ws),
		WorkspaceGet:           workspacetools.Get(ws),
		SupervisorTools:        projectmcp.Tools(projectmcp.Parts{Projects: projects, Issues: issues, Teams: repo}),
		SupervisorInstructions: projectmcp.Instructions,
		Triggers:               triggerTarget(repo, issues),
	}, nil
}

// start catches up on the account id resets a server without the add-on
// made, then begins the add-on's work.
func start(h addon.Host, begin func(ctx context.Context) error) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if err := accountid.CatchUp(ctx, h, projectrepo.MoveAccountID); err != nil {
			return err
		}
		return begin(ctx)
	}
}

// createLimits are an account's budgets of projects and, apart, issues
// created in a minute.
type createLimits struct{ projects, issues *ratelimit.Budget }

func (l createLimits) AllowProject(userID int64) bool { return l.projects.Allow(userID) }
func (l createLimits) AllowIssue(userID int64) bool   { return l.issues.Allow(userID) }

// triggerChecker refuses a trigger into a project its owner may not make
// issues in.
type triggerChecker interface {
	CheckTrigger(ctx context.Context, userID, projectID int64) error
	DeleteTrigger(ctx context.Context, triggerID int64) error
}

// errArchived refuses a trigger into an archived project.
var errArchived = &projectentity.TeamError{Kind: projectentity.TeamConflict, Message: "the project is archived: unarchive it first"}

// triggerTarget lets an event's trigger create an issue in a team's
// project, as its owner, with the event's id as its trigger id, as a
// triggered task has. An archived project, or one whose team the owner
// left, is refused; an event lists the issues it created as "issues".
func triggerTarget(repo triggerChecker, issues issue.Triggers) *addon.TriggerTarget {
	return &addon.TriggerTarget{
		Kind: "project",
		Key:  "issues",
		Check: func(ctx context.Context, t addon.Trigger) error {
			err := repo.CheckTrigger(ctx, t.UserID, t.TargetID)
			if errors.Is(err, projectrepo.ErrProjectArchived) {
				return errArchived
			}
			return err
		},
		Fire: func(ctx context.Context, t addon.Trigger, title, body string) error {
			_, err := issues.CreateTriggeredIssue(ctx, projectentity.TriggeredIssueRequest{
				UserID: t.UserID, ProjectID: t.TargetID, TriggerID: t.EventID, EventTriggerID: t.ID, Title: title, Description: body,
			})
			if errors.Is(err, projectentity.ErrNotFound) {
				// Its project went, or its owner left the team, since it was
				// checked: it fires into nothing from now on.
				return repo.DeleteTrigger(ctx, t.ID)
			}
			return err
		},
		Made: func(ctx context.Context, userID, eventID int64) (any, error) {
			rows, err := issues.ListEventIssues(ctx, userID, eventID)
			if err != nil {
				return nil, err
			}
			return projectmapper.FromEventIssueEntitiesToViews(rows), nil
		},
	}
}

// agentNames names agents as the server does, through the host: a new
// agent's name is written to its table only a while after its first change.
type agentNames func(ctx context.Context, agentIDs []int64) (map[int64]string, error)

func (f agentNames) Names(ctx context.Context, agentIDs, _ []int64) (map[int64]string, map[int64]string, error) {
	names, err := f(ctx, agentIDs)
	return names, nil, err
}
