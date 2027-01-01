// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package followup has the admins of the server follow up on organizations
// without a subscription: who they are, what was written down about them, and
// one email at a time to whose they are.
package followup

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	repository "github.com/agentrq/agentrq-pro/stripe/internal/repository/followup"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

// The actions in the audit log. No line has an address, a name or what was
// written.
const (
	AuditList        audit.Action = "admin.follow_up.list"
	AuditSave        audit.Action = "admin.follow_up.save"
	AuditRead        audit.Action = "admin.follow_up.read"
	AuditPreview     audit.Action = "admin.follow_up.preview"
	AuditSend        audit.Action = "admin.follow_up.send"
	AuditCopy        audit.Action = "admin.follow_up.copy"
	AuditAlert       audit.Action = "admin.follow_up.alert"
	AuditSearch      audit.Action = "admin.follow_up.search"
	AuditTakeOff     audit.Action = "admin.follow_up.unsubscribe"
	AuditUnsubscribe audit.Action = "follow_up.unsubscribe"
	AuditSubscribe   audit.Action = "follow_up.subscribe"
)

// The actions of the telemetry.
const (
	ActionSend        = "follow_up_send"
	ActionUnsubscribe = "follow_up_unsubscribe"
)

// UnsubscribePath is where the links to unsubscribe lead, under Origin.
const UnsubscribePath = "/api/v1/public/addons/stripe/unsubscribe"

type (
	// Params are what New makes a Controller from.
	Params struct {
		Repository repository.Repository
		Now        func() time.Time
		// Origin is the web app's address.
		Origin string
		// Billing is the page on which an organization subscribes.
		Billing func(organizationID int64) string
		// Setting is who sends, and who is told. On is whether the admins follow
		// up at all: without it a link to unsubscribe still works.
		Setting entity.FollowUp
		On      bool
		// MailOn is whether the server sends email, Send sends one, and Page is
		// how it looks, as an HTML page. Alert writes to an admin. Fill puts the
		// first name of somebody into a text; its error is for who wrote that.
		MailOn func() bool
		Send   func(ctx context.Context, m entity.Mail) error
		Page   func(m entity.Mail) string
		Fill   func(text, name string) (string, error)
		Alert  func(ctx context.Context, m entity.Mail) error
		// Contacts are people's names and addresses, without those who are not
		// there, and Called what an organization of that name is called, whose
		// account is of owner.
		Contacts func(ctx context.Context, ids []int64) (map[int64]entity.Contact, error)
		Called   func(name, owner string) string
		// NewsRefused is who turned AgentRQ's news off, and RefuseNews turns it off
		// for somebody who unsubscribed here.
		NewsRefused func(ctx context.Context) ([]int64, error)
		RefuseNews  func(ctx context.Context, personID int64) error
		// Seal encrypts with the server's key, and Open decrypts.
		Seal, Open func(string) (string, error)
		Count      func(context.Context, addon.Count)
		// Every is how often a server looks for somebody new, and Grace how long
		// one that stops waits for that.
		Every, Grace time.Duration
	}

	// Controller is what the admins do with the list, and what people do with the
	// link in an email.
	Controller interface {
		// List is a page of the list.
		List(ctx context.Context, q entity.LeadQuery) (entity.Leads, error)
		// Save writes down what an admin changed about one on the list, and is the
		// lead after it. ErrLeadChanged for one that somebody else changed since.
		Save(ctx context.Context, c entity.LeadChange) (entity.Lead, error)
		// Search is who has one of the ids, addresses or names, on the list or not.
		Search(ctx context.Context, s entity.LeadSearch) (entity.LeadsFound, error)
		// Letter is the email to begin with, to the one of id, as a Lead has it; found
		// is as in LeadChange.
		Letter(ctx context.Context, id int64, found bool) (entity.Letter, error)
		// Preview is how l looks to whoever gets it, as an HTML page; its link to
		// unsubscribe does nothing.
		Preview(ctx context.Context, l entity.Letter) (string, error)
		// Send sends l, once, and a copy to each of its Bcc. ErrContacted when somebody
		// has written to the person since l.ContactedAt.
		Send(ctx context.Context, l entity.Letter) (entity.Sent, error)
		// TakeOff has somebody get no more of these emails, as they asked an admin.
		// Only they can undo it.
		TakeOff(ctx context.Context, who entity.LeadOff) error
		// KnowsLink is whether token is of a link of ours: ErrBadLink for none.
		// Unsubscribe has the address that it was sent to get no more of these
		// emails.
		KnowsLink(ctx context.Context, token string) error
		Unsubscribe(ctx context.Context, token string) error
		// Offered is whether anybody can be written to, so that there is something to
		// say of these emails.
		Offered() bool
		// Refused are those of people, by their address, who are unsubscribed, read
		// with r: AgentRQ sends them no news. Chose writes down what somebody chose
		// of the news, in their settings or, byLink, with the link in some: it is
		// the same choice.
		Refused(ctx context.Context, r repository.Repository, people map[int64]string) ([]int64, error)
		Chose(ctx context.Context, personID int64, email string, on, byLink bool) error
		// Export is what is kept of the person whose account it is.
		Export(ctx context.Context, accountID int64) (entity.LeadExport, error)
		// Start tells an admin of who is new, until ctx ends. Stop waits for what
		// is under way.
		Start(ctx context.Context) error
		Stop(ctx context.Context) error
	}

	controller struct {
		Params
		key  atomic.Pointer[string]
		done chan struct{}
	}
)

// New is a Controller on p.
func New(p Params) Controller {
	// To the second, as every database keeps it and an answer has it.
	local := p.Now
	p.Now = func() time.Time { return local().UTC().Truncate(time.Second) }
	return &controller{Params: p, done: make(chan struct{})}
}

// Forget deletes what is kept of a deleted account and its organization, in r's
// transaction, whether the admins follow up or not. That its address is
// unsubscribed stays.
func Forget(ctx context.Context, r repository.Repository, userID int64) error {
	if err := r.ForgetPerson(ctx, userID); err != nil {
		return err
	}
	return r.DeleteGone(ctx)
}

// OrganizationGone is Forget for an organization that was deleted alone.
func OrganizationGone(ctx context.Context, r repository.Repository) error { return r.DeleteGone(ctx) }

var listed = []entity.Status{entity.StatusNone, entity.StatusEnded, entity.StatusFreeEnded, entity.StatusTrial}

// leads are those on the list, the latest first, or those of ids alone. They have
// no names yet.
func (c *controller) leads(ctx context.Context, ids ...int64) ([]entity.Lead, error) {
	rows, err := c.Repository.ListRows(ctx, mapper.StatusesToModel(listed...), ids...)
	if err != nil {
		return nil, err
	}
	var trials []int64
	for _, row := range rows {
		if row.Status == model.StatusTrial {
			trials = append(trials, row.OrganizationID)
		}
	}
	agents, err := c.Repository.ListAgents(ctx, trials)
	if err != nil {
		return nil, err
	}
	// Where the server kept no statistics nobody knows, and nothing is said.
	idle := map[int64]bool{}
	for _, a := range agents {
		idle[a.OrganizationID] = a.Counted && !a.Connected
	}
	var out []entity.Lead
	now := c.Now()
	for _, row := range rows {
		if l := mapper.LeadRowToEntity(row, idle[row.OrganizationID], now); len(l.Reasons) > 0 {
			out = append(out, l)
		}
	}
	entity.SortLeads(out)
	return out, nil
}

// named adds what they and their people are called, and who is unsubscribed.
func (c *controller) named(ctx context.Context, all []entity.Lead) error {
	if len(all) == 0 {
		return nil
	}
	ids, people := make([]int64, len(all)), map[int64]bool{}
	for i, l := range all {
		ids[i] = l.OrganizationID
		people[l.UserID] = true
	}
	names, err := c.Repository.ListNames(ctx, ids)
	if err != nil {
		return err
	}
	contacts, err := c.Contacts(ctx, slices.Collect(maps.Keys(people)))
	if err != nil {
		return err
	}
	for i, l := range all {
		p := contacts[l.UserID]
		all[i].Name, all[i].Email = p.Name, p.Email
		if l.OrganizationID != 0 {
			all[i].Organization = c.Called(names[l.OrganizationID], called(p))
		}
	}
	return c.unsubscribed(ctx, all)
}

func called(p entity.Contact) string {
	if p.Name != "" {
		return p.Name
	}
	return p.Email
}

func (c *controller) List(ctx context.Context, q entity.LeadQuery) (entity.Leads, error) {
	all, err := c.leads(ctx)
	if err != nil {
		return entity.Leads{}, err
	}
	out := entity.Leads{Counts: map[entity.LeadReason]int{}, Lacks: c.lacks()}
	var of []entity.Lead
	for _, l := range all {
		for _, r := range l.Reasons {
			out.Counts[r.Reason]++
		}
		if l.Has(q.Reason) {
			of = append(of, l)
		}
	}
	out.Count = len(of)
	// The last page, when those on it left.
	out.Page = min(q.Page, max((len(of)+entity.LeadPage-1)/entity.LeadPage, 1))
	out.Leads = of[min((out.Page-1)*entity.LeadPage, len(of)):min(out.Page*entity.LeadPage, len(of))]
	if err := c.named(ctx, out.Leads); err != nil {
		return entity.Leads{}, err
	}
	if out.Free, err = c.Repository.CountStatus(ctx, model.StatusFree); err != nil {
		return entity.Leads{}, err
	}
	if out.FreeName, err = c.Repository.PlanName(ctx, entity.PlanFree); err != nil {
		return entity.Leads{}, err
	}
	audit.SuccessFromContext(ctx, AuditList).Int("organizations", len(out.Leads)).Int("page", out.Page).Msg("the organizations without a subscription were listed")
	return out, nil
}

// one is the lead of id, with its names; ErrNoLead for one that is not on the
// list, unless found is set and it is there at all.
func (c *controller) one(ctx context.Context, id int64, found bool) (entity.Lead, error) {
	all, err := c.leads(ctx, id)
	if err == nil && len(all) == 0 && found {
		all, err = c.anywhere(ctx, id)
	}
	if err != nil {
		return entity.Lead{}, err
	}
	if len(all) == 0 {
		return entity.Lead{}, entity.ErrNoLead
	}
	return all[0], c.named(ctx, all)
}

func (c *controller) Save(ctx context.Context, ch entity.LeadChange) (entity.Lead, error) {
	if err := ch.Check(); err != nil {
		return entity.Lead{}, err
	}
	l, err := c.one(ctx, ch.OrganizationID, ch.Found)
	if err == nil && l.OrganizationID == 0 {
		err = entity.ErrNoLead
	}
	if err != nil {
		return entity.Lead{}, err
	}
	now := c.Now()
	err = c.change(ctx, l.OrganizationID, func(r repository.Repository, row *model.Lead) error {
		if row.Revision != ch.Revision {
			return entity.ErrLeadChanged
		}
		if ch.Note != nil {
			row.Note = strings.TrimSpace(*ch.Note)
		}
		if ch.Done != nil {
			row.DoneAt, row.DoneAdminID = nil, 0
			if *ch.Done {
				row.DoneAt, row.DoneAdminID = &now, ch.AdminID
			}
		}
		if ch.Contacted {
			row.ContactedAt, row.ContactedUserID, row.ContactedAdminID = &now, l.UserID, ch.AdminID
		}
		return nil
	})
	if err != nil {
		return entity.Lead{}, err
	}
	audit.SuccessFromContext(ctx, AuditSave).Int64("organization_id", l.OrganizationID).Bool("note", ch.Note != nil).Bool("done", ch.Done != nil).Bool("contacted", ch.Contacted).
		Msg("what is written down about an organization without a subscription was changed")
	return c.one(ctx, l.OrganizationID, ch.Found)
}

// change has does change the row of an organization, in one transaction.
func (c *controller) change(ctx context.Context, organizationID int64, does func(r repository.Repository, row *model.Lead) error) error {
	return c.Repository.Transaction(ctx, func(r repository.Repository) error {
		if err := r.CreateLead(ctx, organizationID, c.Now()); err != nil {
			return err
		}
		row, err := r.GetLead(ctx, organizationID)
		if err != nil {
			return err
		}
		if err := does(r, &row); err != nil {
			return err
		}
		row.UpdatedAt = c.Now()
		saved, err := r.SaveLead(ctx, row)
		if err == nil && !saved {
			err = entity.ErrLeadChanged
		}
		return err
	})
}

func (c *controller) Export(ctx context.Context, accountID int64) (entity.LeadExport, error) {
	var out entity.LeadExport
	rows, err := c.Repository.ListKept(ctx, accountID)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		out.Leads = append(out.Leads, mapper.LeadRowToEntity(row, false, c.Now()))
	}
	person, err := c.Repository.PersonOf(ctx, accountID)
	if err != nil || person == 0 {
		return out, err
	}
	contacts, err := c.Contacts(ctx, []int64{person})
	if err != nil {
		return out, err
	}
	u, err := c.unsubscribe(ctx, contacts[person].Email)
	if err != nil {
		return out, err
	}
	out.UnsubscribedAt, out.UnsubscribedHow = u.CreatedAt, mapper.UnsubscribingToEntity(u.How)
	kept, err := c.Repository.ListPeople(ctx, person)
	out.Person = mapper.MailPersonToEntity(kept[person])
	return out, err
}
