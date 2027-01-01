// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

func (c *controller) Search(ctx context.Context, s entity.LeadSearch) (entity.LeadsFound, error) {
	var out entity.LeadsFound
	if err := s.Check(); err != nil {
		return out, err
	}
	var ids []int64
	var emails, folded, texts []string
	for _, t := range s.Terms {
		if t.ID != 0 {
			ids = append(ids, t.ID)
		}
		if fold := people.FoldEmail(t.Email); fold != "" && !slices.Contains(folded, fold) {
			emails, folded = append(emails, t.Email), append(folded, fold)
		}
		if t.Text != "" {
			texts = append(texts, strings.ToLower(t.Text))
		}
	}
	having, err := c.Repository.ListPeopleOf(ctx, folded)
	if err != nil {
		return out, err
	}
	// One more than are answered, to know that there are more.
	organizations, err := c.Repository.FindOrganizations(ctx, texts, entity.LeadFoundMost+1)
	if err != nil {
		return out, err
	}
	named, err := c.Repository.FindPeople(ctx, texts, entity.LeadFoundMost+1)
	if err != nil {
		return out, err
	}
	persons, err := c.persons(ctx, ids)
	if err != nil {
		return out, err
	}
	// Whoever is named exactly comes first, or the many of a common word would be
	// all there is room for.
	exact, err := c.found(ctx, ids, slices.AppendSeq(having, maps.Values(persons)))
	if err != nil {
		return out, err
	}
	alike, err := c.found(ctx, organizations, named)
	if err != nil {
		return out, err
	}
	known := map[int64]bool{}
	for _, l := range slices.Concat(exact, alike) {
		if !known[l.ID()] {
			known[l.ID()] = true
			out.Leads = append(out.Leads, l)
		}
	}
	if out.More = len(out.Leads) > entity.LeadFoundMost; out.More {
		out.Leads = out.Leads[:entity.LeadFoundMost]
	}
	if out.Leads, err = c.asListed(ctx, out.Leads); err != nil {
		return out, err
	}
	for _, t := range s.Terms {
		if t.ID != 0 && t.Text == "" && !known[t.ID] && persons[t.ID] == 0 {
			out.Missing = append(out.Missing, t.Said)
		}
	}
	if out.Addresses, err = c.nobodys(ctx, emails, having); err != nil {
		return out, err
	}
	audit.SuccessFromContext(ctx, AuditSearch).Int("terms", len(s.Terms)).Int("found", len(out.Leads)).Msg("an admin searched for people to follow up on")
	return out, nil
}

// found are the organizations among ids, and those of people.
func (c *controller) found(ctx context.Context, ids, people []int64) ([]entity.Lead, error) {
	all, err := c.organizations(ctx, ids)
	if err != nil {
		return nil, err
	}
	theirs, err := c.ofPeople(ctx, people)
	return append(all, theirs...), err
}

// persons are whose account each of ids is that is one, by it. Somebody who is in
// no organization has an account all the same.
func (c *controller) persons(ctx context.Context, ids []int64) (map[int64]int64, error) {
	out, err := c.Repository.ListPersons(ctx, ids)
	if err != nil {
		return nil, err
	}
	accounts, err := c.Contacts(ctx, ids)
	for id := range accounts {
		if out[id] == 0 {
			out[id] = id
		}
	}
	// An account outlives its person, frozen.
	maps.DeleteFunc(out, func(id, person int64) bool { return accounts[id].Email == "" || person == addon.RootAccountID })
	return out, err
}

// anywhere is the lead of id, whatever it is at, without names and reasons: of an
// organization, or else of a person; none for neither.
func (c *controller) anywhere(ctx context.Context, id int64) ([]entity.Lead, error) {
	out, err := c.organizations(ctx, []int64{id})
	if err != nil || len(out) > 0 {
		return out, err
	}
	persons, err := c.persons(ctx, []int64{id})
	if err != nil || persons[id] == 0 {
		return nil, err
	}
	return c.alone(ctx, []int64{persons[id]})
}

// organizations are anywhere's of the organizations among ids.
func (c *controller) organizations(ctx context.Context, ids []int64) ([]entity.Lead, error) {
	rows, err := c.Repository.ListFound(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []entity.Lead
	for _, row := range rows {
		l := mapper.LeadRowToEntity(row, false, c.Now())
		l.Reasons = nil
		out = append(out, l)
	}
	return out, nil
}

// alone are those of people without an organization.
func (c *controller) alone(ctx context.Context, people []int64) ([]entity.Lead, error) {
	kept, err := c.Repository.ListPeople(ctx, people...)
	out := make([]entity.Lead, len(people))
	for i, id := range people {
		out[i] = entity.Lead{UserID: id, ContactedAt: mapper.LeadTimeToEntity(kept[id].ContactedAt), ContactedAdminID: kept[id].ContactedAdminID}
	}
	return out, err
}

// ofPeople are the leads of the organizations that people founded, and of each who
// founded none.
func (c *controller) ofPeople(ctx context.Context, people []int64) ([]entity.Lead, error) {
	founded, err := c.Repository.ListFounded(ctx, people)
	if err != nil {
		return nil, err
	}
	founders, ids := map[int64]bool{}, make([]int64, len(founded))
	for i, f := range founded {
		founders[f.UserID], ids[i] = true, f.OrganizationID
	}
	out, err := c.organizations(ctx, ids)
	if err != nil {
		return nil, err
	}
	members, err := c.alone(ctx, slices.DeleteFunc(slices.Clone(people), func(id int64) bool { return founders[id] }))
	return append(out, members...), err
}

// asListed are all with their names, and as the list has them where they are on it.
func (c *controller) asListed(ctx context.Context, all []entity.Lead) ([]entity.Lead, error) {
	var ids []int64
	for _, l := range all {
		if l.OrganizationID != 0 {
			ids = append(ids, l.OrganizationID)
		}
	}
	// Without any id it would be the whole list.
	if len(ids) > 0 {
		listed, err := c.leads(ctx, ids...)
		if err != nil {
			return nil, err
		}
		for _, l := range listed {
			all[slices.IndexFunc(all, func(a entity.Lead) bool { return a.OrganizationID == l.OrganizationID })] = l
		}
	}
	entity.SortLeads(all)
	return all, c.named(ctx, all)
}

// nobodys are those of emails, as they were typed, that none of ids has.
func (c *controller) nobodys(ctx context.Context, emails []string, ids []int64) ([]entity.LeadAddress, error) {
	contacts, err := c.Contacts(ctx, ids)
	if err != nil {
		return nil, err
	}
	has := map[string]bool{}
	for _, p := range contacts {
		has[people.FoldEmail(p.Email)] = true
	}
	var none []entity.Lead
	for _, email := range emails {
		if !has[people.FoldEmail(email)] {
			none = append(none, entity.Lead{Email: email})
		}
	}
	if len(none) == 0 {
		return nil, nil
	}
	err = c.unsubscribed(ctx, none)
	out := make([]entity.LeadAddress, len(none))
	for i, l := range none {
		out[i] = entity.LeadAddress{Email: l.Email, Unsubscribed: l.Unsubscribed}
	}
	return out, err
}
