// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq/backend/addon"
)

// Another add-on's closed accounts join those of deleted organizations, with
// its message and pages in place of theirs, and its routes open beside; and it
// hears of a deletion.
func TestAlsoClose(t *testing.T) {
	var heard []int64
	more := addon.AddOn{
		Name: "closer", Block: "closer", Defaults: []byte("enabled: false\n"),
		Build: func(addon.Host) (addon.Parts, error) {
			AlsoClose(addon.ClosedAccounts{
				List:    func(context.Context) ([]int64, error) { return []int64{pat}, nil },
				Message: "This account needs a plan.", Pages: []string{"/plans"}, Open: []string{"closer:read", OrganizationRead},
			})
			OnOrganizationDeleted(func(_ *gorm.DB, id int64) error {
				heard = append(heard, id)
				return nil
			})
			return addon.Parts{}, nil
		},
	}
	s := serve(t, map[string]string{"closer": "enabled: true"}, nil, more)
	s.AddUser(fay, "Fay")
	s.AddUser(pat, "Pat")
	s.organization(fay)
	s.join(900, fay, pat, 2)
	s.organization(pat)

	s.want(pat, pat, "GET", "/workspaces", "", 403, "This account needs a plan.")
	if got := closing.accounts; !slices.Equal(got.Pages, []string{"/plans"}) || !slices.Equal(got.Open, []string{"closer:read", OrganizationRead}) {
		t.Errorf("closed with %+v", got)
	}
	s.want(fay, fay, "DELETE", "/organization", named("Personal"), 204, "")
	if len(heard) != 1 || b62(heard[0]) != s.ownOrganization(fay) {
		t.Errorf("heard of %v", heard)
	}
}

// Somebody without a plan cannot work in their organization, and can still take
// all they have to another that has one.
func TestAClosedAccountMovesAway(t *testing.T) {
	const there = 900
	closer := addon.AddOn{
		Name: "closer", Block: "closer", Defaults: []byte("enabled: false\n"),
		Build: func(addon.Host) (addon.Parts, error) {
			AlsoClose(addon.ClosedAccounts{
				List:    func(context.Context) ([]int64, error) { return []int64{pat}, nil },
				Message: "This account needs a plan.", Pages: []string{"/plans"}, Open: append(RemovalRoutes(), OrganizationRead),
			})
			return addon.Parts{}, nil
		},
	}
	s := serve(t, map[string]string{"closer": "enabled: true"}, nil, closer)
	s.AddUser(fay, "Fay")
	s.AddUser(pat, "Pat")
	s.organization(fay)
	s.organization(pat)
	s.join(there, pat, fay, 2)
	s.AddWorkspace(800, pat, "Loom")

	s.want(pat, pat, "GET", "/workspaces", "", 403, "This account needs a plan.")
	s.want(pat, pat, "GET", "/organization/move/"+b62(there), "", 200, `"refusals":[]`)
	s.want(pat, pat, "POST", "/organization/move", `{"accountId":"`+b62(there)+`","name":"Fay"}`, 202, `"state":"stopping"`)
	for until := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		_, body := s.callOn(pat, pat, "GET", "/organization/move", "")
		if strings.Contains(body, `"state":"moved"`) || strings.Contains(body, `"state":""`) {
			break
		}
		if time.Now().After(until) || strings.Contains(body, "failed") {
			t.Fatalf("the move is at %s", body)
		}
	}
	s.want(pat, there, "GET", "/workspaces", "", 200, "Loom")
}
