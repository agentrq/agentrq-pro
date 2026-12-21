// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package view is the imports add-on's JSON on the wire.
package view

// Counts are what an import brings in: the workspaces it adds (the
// supervisor's merges, and is not counted), their tasks and those tasks'
// messages, memories, presets, Pano docs and account settings.
type Counts struct {
	Workspaces int `json:"workspaces"`
	Tasks      int `json:"tasks"`
	Messages   int `json:"messages"`
	Memories   int `json:"memories"`
	Presets    int `json:"presets"`
	PanoDocs   int `json:"panoDocs"`
	Settings   int `json:"settings"`
	// Unchanged counts the records left as they are: older than the file
	// the account imported last, or the account's already.
	Unchanged int `json:"unchanged"`
	// Skipped says why of each record left out the person should know of.
	Skipped []string `json:"skipped"`
}

// ImportResponse answers an upload the server took: checked, for the person
// to approve, with no id; or approved, its job queued. Counts are what it
// will bring in.
type ImportResponse struct {
	ID     string `json:"id,omitempty"`
	Status string `json:"status"`
	Counts Counts `json:"counts"`
}

// ErrorResponse answers an upload the server refused: why, and every
// problem the file has.
// It has the shape of every refusal of the server's API, with the reasons
// beside it.
type ErrorResponse struct {
	Error   ErrorBody `json:"error"`
	Reasons []string  `json:"reasons"`
}

// ErrorBody is the server's sentence for the person, and its HTTP status.
type ErrorBody struct {
	Message string `json:"message"`
	Code    int    `json:"code"`
}
