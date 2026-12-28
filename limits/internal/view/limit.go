// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package view is the limits add-on's part of the admins' API.
package view

import "time"

type (
	// Category is the heading a kind is shown under.
	Category struct {
		Title string `json:"title"`
		Help  string `json:"help"`
	}

	// Kind is a thing that can have a limit.
	Kind struct {
		Key   string `json:"key"`
		Label string `json:"label"`
		Help  string `json:"help"`
		// Unit is what its number counts, as "days", where the label does not
		// say it.
		Unit     string   `json:"unit,omitempty"`
		Category Category `json:"category"`
		// Least is the smallest number it can be.
		Least int64 `json:"least"`
		// Deletes is whether a lower number deletes something.
		Deletes bool `json:"deletes"`
	}

	// PreviewResponse is how many finished tasks a number of days would
	// delete: Tasks, or more unless All were counted.
	PreviewResponse struct {
		// Shorter is whether it is less than the time kept now: only then
		// anything is counted, and deleted.
		Shorter bool `json:"shorter"`
		// Days is the time that was counted with: the system default as it is
		// now, for a plan that follows it.
		Days  int64 `json:"days,omitempty"`
		Tasks int64 `json:"tasks"`
		All   bool  `json:"all"`
		// PlansAway is as in DefaultsResponse: nothing was counted.
		PlansAway bool `json:"plansAway,omitempty"`
	}

	// Limit is the system default for a kind: a number, or "unlimited".
	Limit struct {
		// DeletesFrom is when it begins to delete, while that is to come.
		DeletesFrom time.Time `json:"deletesFrom,omitzero"`
		Kind        string    `json:"kind"`
		Value       string    `json:"value"`
	}

	// DefaultsResponse is the system defaults that are set, and every kind,
	// with the plans if there are any.
	DefaultsResponse struct {
		Defaults []Limit `json:"defaults"`
		Kinds    []Kind  `json:"kinds"`
		Plans    []Plan  `json:"plans,omitempty"`
		// PlansAway is while the add-on with the plans is off, though
		// organizations have some: nothing is deleted until it is on again.
		PlansAway bool `json:"plansAway,omitempty"`
	}

	// Plan is a plan and its own limits: of any other kind it follows the
	// system default.
	Plan struct {
		ID   int16  `json:"id"`
		Name string `json:"name"`
		// AgentsIncluded are for each person, 0 for the system default.
		AgentsIncluded int64   `json:"agentsIncluded"`
		Limits         []Limit `json:"limits"`
	}

	// PlanLimitsResponse is one plan's own limits, and the kinds it can have.
	PlanLimitsResponse struct {
		Limits []Limit `json:"limits"`
		Kinds  []Kind  `json:"kinds"`
	}

	// ImpactResponse is how many organizations are on a plan, and how many of
	// them have more than the numbers asked about, by kind, or more of both
	// unless All were counted.
	ImpactResponse struct {
		Organizations int64            `json:"organizations"`
		Over          map[string]int64 `json:"over"`
		All           bool             `json:"all"`
	}

	// SaveDefaultRequest sets the system default for a kind.
	SaveDefaultRequest struct {
		Value string `json:"value"`
	}

	// Change is one limit to set: a number, "unlimited", or "__DEFAULT__" for a
	// plan that follows the system default, over Was,
	// the value it had when it was read.
	Change struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
		Was   string `json:"was"`
	}

	// SaveDefaultsRequest sets several system defaults, or limits of a plan, all
	// of them or none.
	SaveDefaultsRequest struct {
		Changes []Change `json:"changes"`
	}

	// Error is why a request failed.
	Error struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	}

	// ErrorResponse is a failed request's answer.
	ErrorResponse struct {
		Error Error `json:"error"`
		// Conflict is a save over values that are others by now, and Kinds
		// are those.
		Conflict bool     `json:"conflict,omitempty"`
		Kinds    []string `json:"kinds,omitempty"`
	}
)
