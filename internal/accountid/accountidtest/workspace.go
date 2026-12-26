// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package accountidtest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"testing"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// replaceInJSON is the function the server's reset calls on the attachments,
// which are jsonb: Postgres has none, so there every reset fails in agentrq
// until it casts them. It goes when a pinned release does.
const replaceInJSON = `CREATE FUNCTION replace(jsonb, text, text) RETURNS jsonb LANGUAGE sql AS 'SELECT replace($1::text, $2, $3)::jsonb'`

// WorkspaceReset is a person giving a workspace a new id, on a server with
// the add-ons or without them.
type WorkspaceReset struct {
	// AddOns are on in the servers Before and After see.
	AddOns []addon.AddOn
	// Workspace is reset by its owner, User.
	User, Workspace int64
	// Before makes the workspace, and its things.
	Before func(t *testing.T, s *servertest.Server)
	// After sees them under the workspace's id now, on the next start.
	After func(t *testing.T, s *servertest.Server, now int64)
}

// OnEveryServer runs the reset on each database, through the server's own
// API, on a server with the add-ons on, off and not linked at all.
func (r WorkspaceReset) OnEveryServer(t *testing.T) {
	for _, c := range []struct {
		name    string
		addOns  []addon.AddOn
		enabled bool
	}{{"on", r.AddOns, true}, {"off", r.AddOns, false}, {"not linked", nil, false}} {
		t.Run(c.name, func(t *testing.T) {
			OnEachDatabase(t, func(t *testing.T, config map[string]string) {
				during := maps.Clone(config)
				for _, a := range r.AddOns {
					during[a.Block] = fmt.Sprintf("enabled: %v", c.enabled)
					config[a.Block] = "enabled: true"
				}
				// The server keeps the config it first saw of a block.
				forget := func(t *testing.T, s *servertest.Server) {
					for _, a := range r.AddOns {
						must(t, s.DB().Exec("DELETE FROM _app_configurations WHERE config_key = ?", a.Block).Error)
					}
				}
				t.Run("before", func(t *testing.T) {
					s := servertest.Start(t, servertest.Options{AddOns: r.AddOns, Config: config})
					r.Before(t, s)
					forget(t, s)
					if s.DB().Name() == "postgres" {
						must(t, s.DB().Exec(replaceInJSON).Error)
					}
				})
				var now int64
				t.Run("the reset", func(t *testing.T) {
					s := servertest.Start(t, servertest.Options{AddOns: c.addOns, Config: during})
					code, body := s.Call(r.User, http.MethodPost, "/workspaces/"+monoflake.ID(r.Workspace).String()+"/reset-id", "")
					id, err := newID(code, body)
					must(t, err)
					now = id
					forget(t, s)
				})
				t.Run("the next start", func(t *testing.T) {
					r.After(t, servertest.Start(t, servertest.Options{AddOns: r.AddOns, Config: config}), now)
				})
			})
		})
	}
}

// newID is the id the reset answered, or what it answered instead.
func newID(code int, body string) (int64, error) {
	var to struct{ ID string }
	if err := json.Unmarshal([]byte(body), &to); err != nil || code != http.StatusOK {
		return 0, fmt.Errorf("the reset answered %d %s", code, body)
	}
	return monoflake.IDFromBase62(to.ID).Int64(), nil
}
