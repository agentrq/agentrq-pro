// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package view is the limits add-on's part of the admins' API.
package view

type (
	// Kind is a thing that can have a limit.
	Kind struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}

	// Limit is the system default for a kind: a number, or "unlimited".
	Limit struct {
		Kind  string `json:"kind"`
		Label string `json:"label"`
		Value string `json:"value"`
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

	// Error is why a request failed.
	Error struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	}

	// ErrorResponse is a failed request's answer.
	ErrorResponse struct {
		Error Error `json:"error"`
	}
)
