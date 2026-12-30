// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package teams is the Teams add-on: teams of accounts, their invitations
// and activity, the workspaces and Pano docs their members share with them,
// team workspaces with their skills and Git Sync, and team mode, which reads
// a teammate's shared tasks and memory. It is built from the add-on API
// alone; a server built with it imports it for its init.
package teamdata

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

const (
	inOrganization = "In your organization: what they did is theirs again, once you invite them and they join"
	outside        = "Not in your organization: the same, if you invite them with the address in the file"
)

func member(id int64, name, email string) teamentity.TeamDataMember {
	return teamentity.TeamDataMember{TeamDataPerson: teamentity.TeamDataPerson{ID: id, Name: name}, Email: email}
}

// Whom the team may invite is in the check before anything is kept: a colleague
// by their name here too, anybody else only as the file has them.
func TestAnImportSaysWhoMayBeInvited(t *testing.T) {
	c, s, in := importing(), arriving(), aTeam()
	in.JobID = 7
	in.Data.Members[0].Email = " BOB@X.io "
	in.Data.Members = append(in.Data.Members, member(600, " Dan\x00 "+strings.Repeat("n", 300), "dan@else.io"), member(601, "Again", "Dan@else.io"), member(602, "Nobody", "no address"), member(0, "Zero", "zero@x.io"))
	s.state.Colleagues = []int64{alice, bob}
	c.work = map[int64]teamentity.ImportedWork{aBob: {Issues: 2, Entries: 1, Chosen: 1}}
	checked, err := c.CheckTeam(t.Context(), s, in)
	if err != nil || s.kept != nil {
		t.Fatalf("a check keeps %v, %v", s.kept, err)
	}
	if got := shown(checked, inOrganization); !slices.Equal(got, []string{`"" here, "Bob" in the file: 2 issues, 1 line of history, 1 project to lead or issue to do`}) {
		t.Errorf("of the organization: %q", got)
	}
	if got := shown(checked, outside); len(got) != 1 || !strings.HasPrefix(got[0], `"Dan nnn`) || !strings.HasSuffix(got[0], `n" <dan@else.io>: nothing in the projects`) {
		t.Errorf("of nobody here: %q", got)
	}
	_, did, err := c.ImportTeam(t.Context(), s, in, StoredSkills{50: nil})
	if err != nil || did.Matched != 1 || len(s.kept) != 2 {
		t.Fatalf("did %+v and kept %+v, %v", did, s.kept, err)
	}
	b, dan := s.kept[0], s.kept[1]
	if want := (teammodel.ImportedMember{ID: b.ID, TeamID: s.team.ID, FileID: aBob, Name: "Bob", Email: "bob@x.io", MatchedUserID: bob, ImportedBy: alice, JobID: 7, Issues: 2, Entries: 1, Chosen: 1, CreatedAt: now}); b != want || b.ID == 0 {
		t.Errorf("Bob is kept as %+v, want %+v", b, want)
	}
	if dan.MatchedUserID != 0 || dan.Email != "dan@else.io" || len([]rune(dan.Name)) != maxPersonName || dan.ID == b.ID {
		t.Errorf("Dan is kept as %+v", dan)
	}
}

// A later file adds to who is kept, under the address approved before. Whoever
// joined is linked at once, and who is in the team otherwise stays a name.
func TestALaterImportKnowsWhoJoined(t *testing.T) {
	c, s, in := importing(), arriving(), aTeam()
	s.was = teammodel.TeamOfFile{OrganizationID: acme, TeamID: core, Name: "core", Member: true}
	s.state.MemberIDs = []int64{alice, bob}
	kept := now.Add(-24 * time.Hour)
	s.state.Imported = []teammodel.ImportedMember{
		{ID: 1, FileID: 600, Email: "dan@else.io", Issues: 1, CreatedAt: kept}, {ID: 2, FileID: 601, Email: "eve@else.io", CreatedAt: kept},
		{ID: 3, FileID: 602, UserID: carol, CreatedAt: kept}, {ID: 4, FileID: 603, Issues: 5, Chosen: 1, CreatedAt: now.Add(-teammodel.ImportedMemberFor)},
	}
	s.state.Waiting = []int64{1, 2}
	in.Data.Members = append(in.Data.Members, member(600, "Dan", "other@else.io"), member(601, "Eve", "eve@else.io"), member(602, "Carol", "carol@x.io"), member(603, "Old", "old@else.io"))
	c.work = map[int64]teamentity.ImportedWork{600: {Issues: 2}}
	got, _, err := c.ImportTeam(t.Context(), s, in, StoredSkills{50: nil})
	if err != nil || !maps.Equal(c.asked.Linked, map[int64]int64{602: carol}) {
		t.Fatalf("linked %v, %v", c.asked.Linked, err)
	}
	if want := []string{`"Dan" <dan@else.io>: 3 issues`, `"Old" <old@else.io>: 5 issues, 1 project to lead or issue to do`}; !slices.Equal(shown(got, outside), want) {
		t.Errorf("shows %q, want %q", shown(got, outside), want)
	}
	if len(s.kept) != 2 || s.kept[0].FileID != 600 || s.kept[0].Email != "dan@else.io" || s.kept[0].Issues != 3 || !s.kept[0].CreatedAt.Equal(kept) || !s.kept[1].CreatedAt.Equal(now) || s.kept[1].Issues != 5 {
		t.Errorf("kept %+v", s.kept)
	}
	if !slices.Contains(got.Skipped, "1 member of the file is in the team here already: what the file says they did stays under the name it has") {
		t.Errorf("says %q", got.Skipped)
	}
}

// Only so many addresses are kept, whatever a file has.
func TestAnImportKeepsSoManyAddresses(t *testing.T) {
	c, s, in := importing(), arriving(), aTeam()
	for n := range maxInvitees {
		in.Data.Members = append(in.Data.Members, member(int64(10_000+n), "x", fmt.Sprintf("x%d@else.io", n)))
	}
	got, _, err := c.ImportTeam(t.Context(), s, in, StoredSkills{50: nil})
	if err != nil || len(s.kept) != maxInvitees || !slices.Contains(got.Skipped, "1 more member: an import keeps at most 1000 addresses") {
		t.Errorf("kept %d and says %q, %v", len(s.kept), got.Skipped, err)
	}
	// Who is kept already takes one place, with something new to say or not.
	s.state.Imported, s.state.Waiting, c.work = nil, nil, map[int64]teamentity.ImportedWork{}
	for n := range maxInvitees - 1 {
		id := int64(10_000 + n)
		s.state.Imported = append(s.state.Imported, teammodel.ImportedMember{ID: id, FileID: id, Email: fmt.Sprintf("x%d@else.io", n), CreatedAt: now})
		s.state.Waiting, c.work[id] = append(s.state.Waiting, id), teamentity.ImportedWork{Issues: 1}
	}
	if got, _, err = c.ImportTeam(t.Context(), s, in, StoredSkills{50: nil}); err != nil || len(s.kept) != maxInvitees || !slices.Contains(got.Skipped, "1 more member: an import keeps at most 1000 addresses") {
		t.Errorf("then kept %d and says %q, %v", len(s.kept), got.Skipped, err)
	}
	c.part = errDown
	if _, err := c.CheckTeam(t.Context(), s, in); !errors.Is(err, errDown) {
		t.Errorf("another add-on failing: %v", err)
	}
}
