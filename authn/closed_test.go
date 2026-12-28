// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"context"
	"slices"
	"testing"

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
				Message: "This account needs a plan.", Pages: []string{"/plans"}, Open: []string{"closer:read"},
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
	if got := closing.accounts; !slices.Equal(got.Pages, []string{"/plans"}) || !slices.Equal(got.Open, append([]string{"closer:read", OrganizationList, OrganizationRead}, AnswerRoutes()...)) {
		t.Errorf("closed with %+v", got)
	}
	s.want(fay, fay, "DELETE", "/organization", named("Personal"), 204, "")
	if len(heard) != 1 || b62(heard[0]) != s.ownOrganization(fay) {
		t.Errorf("heard of %v", heard)
	}
}
