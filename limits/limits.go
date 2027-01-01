// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package limits is the limits add-on: an admin sets how many agents,
// machines and other things an organization may have. The sign-in add-on,
// which it needs, has the organizations. A server built with it imports it
// for its init.
package limits

import (
	"context"
	"fmt"
	"time"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/accountmove"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/controller"
	"github.com/agentrq/agentrq-pro/limits/internal/handler"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:       "limits",
	Block:      "limits",
	Defaults:   []byte("enabled: false\n"),
	EnabledEnv: "AGENTRQ_LIMITS_ENABLED",
	Models:     []any{&model.Limit{}, &model.Job{}},
	Sealed:     &addon.Sealed{}, // no table holds anything sealed
	Hooks:      hooks,
	Build:      build,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "license@agentrq.com",
	LicenseSubject: "Commercial License for Limits Add-on",
}

func init() {
	addon.Register(AddOn)
	limit.Register(agents)
	limit.Register(machines)
	limit.Register(controller.DataKept)
}

// authnBuilt is whether the sign-in add-on was built in this start; tests
// replace it.
var authnBuilt = authn.Built

// errAuthnOff is Build's answer when the sign-in add-on, which has the
// organizations, does not run. The server then starts without limits. It
// checks no license itself: any key that covers one covers the other.
var errAuthnOff = fmt.Errorf("limits: the Sign-in add-on does not run, and it has the organizations; turn it on (authn.enabled, or AGENTRQ_AUTHN_ENABLED=true), with a valid license key. Until then nothing is limited: %w", addon.ErrDependencyOff)

func build(h addon.Host) (addon.Parts, error) {
	limit.Keep(nil)
	limit.HaveValues(nil)
	accountmove.Have("limits", accountmove.Part{})
	if !authnBuilt() {
		return addon.Parts{}, errAuthnOff
	}
	repo := repository.New(h.DB)
	planOf := func(ctx context.Context, account int64) (limit.Plan, error) { return limit.PlanOf(h.DB(ctx), account) }
	plansAway := func(ctx context.Context) (bool, error) { return limit.PlansAway(h.DB(ctx)) }
	c := controller.New(controller.Params{
		Repository: repo, Kinds: limit.Kinds, NextID: h.NextID, Now: time.Now, Plans: limit.AllPlans, PlansAway: plansAway, Patience: 5 * time.Second,
		PlansOf: func(ctx context.Context, accounts []int64) (map[int64]limit.Plan, error) {
			return limit.PlansOf(h.DB(ctx), accounts)
		},
		Count: func(ctx context.Context, key string, accounts []int64) (map[int64]int64, error) {
			return limit.CountEach(h.DB(ctx), key, accounts)
		},
	})
	data := controller.NewData(controller.DataParams{
		Repository: repo, Count: h.CountFinishedTasks, Delete: h.DeleteFinishedTasks, PlanOf: planOf, PlansAway: plansAway, NextID: h.NextID, Now: time.Now,
		Every: 5 * time.Minute, Pause: 200 * time.Millisecond, Patience: 5 * time.Second, Grace: 5 * time.Second,
	})
	limit.Keep(place)
	limit.HaveValues(c.Allowed)
	accountmove.Have("limits", accountmove.Part{Refuses: func(ctx context.Context, from, to int64) ([]string, error) {
		return data.WhyNotMove(ctx, from, to, func(ctx context.Context, to, more int64) (int64, error) {
			over, _, err := limit.Short(h.DB(ctx), to, machines, more)
			return over, err
		})
	}})
	return addon.Parts{
		AdminRoutes: handler.Routes(handler.Params{Controller: c, Preview: data.Preview, Request: h.Request}),
		Start:       data.Start,
		Stop:        data.Stop,
	}, nil
}
