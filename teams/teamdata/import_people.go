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
	"context"
	"fmt"
	"net/mail"
	"slices"
	"strings"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammapper"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

const (
	// maxInvitees is how many addresses of a file are kept at most.
	maxInvitees = 1000
	// maxAddress is the longest address an invitation goes to.
	maxAddress = 255
	// maxPersonName is how much of a person's name is kept, in characters.
	maxPersonName = 255
)

// address is whose an address is, among those of the team and of the
// organization of whoever imports. Of nobody else's anything is asked.
type address struct {
	account int64
	name    string
	inTeam  bool
}

// who finds the account among the file's members, by the address it signs in
// with, and whose the others' addresses are. No other field of the file says who
// somebody is here.
func (p *importPlan) who(ctx context.Context) error {
	ids := slices.Concat([]int64{p.in.AccountID}, p.state.MemberIDs, p.state.Colleagues)
	found := make([]struct{ name, email string }, len(ids))
	all := make([]people.Person, len(ids))
	for i, id := range ids {
		all[i] = people.Person{ID: id, Name: &found[i].name, Email: &found[i].email}
	}
	if err := p.c.p.Users.Name(ctx, all); err != nil {
		return err
	}
	p.addresses = map[string]address{}
	for i, id := range ids {
		email := people.FoldEmail(found[i].email)
		if _, taken := p.addresses[email]; email == "" || taken {
			continue // the team's own come first
		}
		p.addresses[email] = address{account: id, name: found[i].name, inTeam: i <= len(p.state.MemberIDs)}
	}
	for _, m := range p.in.Data.Members {
		if p.me == 0 && p.addresses[people.FoldEmail(m.Email)].account == p.in.AccountID {
			p.me = m.ID
		}
	}
	for _, m := range p.state.Imported {
		if m.UserID != 0 {
			p.linked[m.FileID] = m.UserID
		}
	}
	return nil
}

// invite works out whom of the file the team may invite afterwards, once it is
// known what came in of each, and says who that is: whoever joins with one of
// these addresses is who the file says. It invites nobody.
func (p *importPlan) invite() {
	before, waiting, taken := map[int64]teammodel.ImportedMember{}, map[int64]bool{}, map[string]bool{}
	for _, m := range p.state.Imported {
		before[m.FileID] = m
		if slices.Contains(p.state.Waiting, m.ID) {
			waiting[m.FileID], taken[m.Email] = true, true
		}
	}
	var colleagues, others []string
	addresses, more, here := len(waiting), 0, 0
	for _, m := range p.in.Data.Members {
		email := people.FoldEmail(m.Email)
		m.Name = oneName(m.Name)
		whose, did := p.addresses[email], p.work[m.ID]
		was, again := before[m.ID], waiting[m.ID]
		// All that is theirs if they join, whichever file brought it.
		all := did.Add(teammapper.FromImportedMemberModelToEntity(was).Work)
		row := teammapper.ToImportedMemberModel(0, p.now, p.id, p.in, m, email, 0, all)
		switch _, joined := p.linked[m.ID]; {
		case m.ID == p.me || m.ID == 0 || joined || !isAddress(email):
			continue
		case again && did == (teamentity.ImportedWork{}):
			continue // nothing new to say
		case again:
			// The address they were kept with was approved with a name; it stays.
			row.Email, row.CreatedAt = was.Email, was.CreatedAt
			whose = p.addresses[was.Email]
		case taken[email]:
			continue
		case whose.inTeam:
			here++
			continue
		case addresses >= maxInvitees:
			more++
			continue
		default:
			addresses++
		}
		taken[email] = true
		row.ID = p.c.p.NextID()
		if whose.account != 0 {
			row.MatchedUserID = whose.account
			p.matched++
			colleagues = append(colleagues, fmt.Sprintf("%q here, %q in the file: %s", whose.name, m.Name, all))
		} else {
			others = append(others, fmt.Sprintf("%q <%s>: %s", m.Name, row.Email, all))
		}
		p.invitees = append(p.invitees, row)
	}
	p.show("In your organization: what they did is theirs again, once you invite them and they join", colleagues...)
	p.show("Not in your organization: the same, if you invite them with the address in the file", others...)
	if here > 0 {
		p.skip("%s in the team here already: what the file says they did stays under the name it has", accountdata.Some(here, "member of the file is", "members of the file are"))
	}
	if more > 0 {
		p.skip("%s: an import keeps at most %d addresses", accountdata.Some(more, "more member", "more members"), maxInvitees)
	}
}

// oneName is a name of the file as it is kept: one line of it.
func oneName(name string) string {
	name = strings.Join(strings.Fields(strings.ReplaceAll(name, "\x00", " ")), " ")
	if r := []rune(name); len(r) > maxPersonName {
		name = string(r[:maxPersonName])
	}
	return name
}

// isAddress is whether an invitation can go to the folded address.
func isAddress(email string) bool {
	a, err := mail.ParseAddress(email)
	return err == nil && a.Address == email && len(email) <= maxAddress
}
