// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authntest

import (
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// The add-on runs, with its organizations, until its license and the days of
// grace after it are over.
func TestAddOn(t *testing.T) {
	for name, c := range map[string]struct {
		ends time.Time
		runs bool
	}{"never ends": {time.Time{}, true}, "ended": {time.Now().Add(-30 * 24 * time.Hour), false}} {
		t.Run(name, func(t *testing.T) {
			s := servertest.Start(t, servertest.Options{AddOns: []addon.AddOn{AddOn(t, c.ends)}})
			if authn.Built() != c.runs {
				t.Errorf("built: %v", authn.Built())
			}
			for what, q := range map[string]func() (int64, error){
				"organizations": func() (n int64, err error) { return n, authn.Organizations(s.DB()).Count(&n).Error },
				"memberships":   func() (n int64, err error) { return n, authn.Memberships(s.DB()).Count(&n).Error },
			} {
				// Root's alone.
				if n, err := q(); err != nil || (n == 1) != c.runs {
					t.Errorf("%d %s, %v", n, what, err)
				}
			}
		})
	}
}
