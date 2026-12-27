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
		Shorter bool  `json:"shorter"`
		Tasks   int64 `json:"tasks"`
		All     bool  `json:"all"`
	}

	// Limit is the system default for a kind: a number, or "unlimited".
	Limit struct {
		// DeletesFrom is when it begins to delete, while that is to come.
		DeletesFrom time.Time `json:"deletesFrom,omitzero"`
		Kind        string    `json:"kind"`
		Value       string    `json:"value"`
	}

	// DefaultsResponse is the system defaults that are set, and every kind.
	DefaultsResponse struct {
		Defaults []Limit `json:"defaults"`
		Kinds    []Kind  `json:"kinds"`
	}

	// SaveDefaultRequest sets the system default for a kind.
	SaveDefaultRequest struct {
		Value string `json:"value"`
	}

	// Change is one system default to set: a number or "unlimited", over Was,
	// the value it had when it was read.
	Change struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
		Was   string `json:"was"`
	}

	// SaveDefaultsRequest sets several system defaults, all of them or none.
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
