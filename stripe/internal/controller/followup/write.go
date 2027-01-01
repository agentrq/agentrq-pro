// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	repository "github.com/agentrq/agentrq-pro/stripe/internal/repository/followup"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

// mailTime is how long one email can take, and afterTime what is written down
// and read after it, also when the email took all of its own.
var mailTime, afterTime = time.Minute, 10 * time.Second

// lacks is why nobody can be written to; "" when they can.
func (c *controller) lacks() string {
	if !c.MailOn() {
		return "Nobody can be written to: this server sends no email."
	}
	return c.Setting.Lacks()
}

func (c *controller) Letter(ctx context.Context, organizationID int64) (entity.Letter, error) {
	lead, err := c.one(ctx, organizationID)
	if err != nil {
		return entity.Letter{}, err
	}
	out := entity.Letter{OrganizationID: lead.OrganizationID, Organization: lead.Organization, Name: lead.Name, Email: lead.Email, Reason: lead.Reasons[0].Reason, Unsubscribed: lead.Unsubscribed}
	last, err := c.Repository.LastContact(ctx, lead.UserID)
	if err != nil {
		return entity.Letter{}, err
	}
	out.ContactedAt, out.ContactedAdminID = mapper.LeadTimeToEntity(last.ContactedAt), last.ContactedAdminID
	out.Subject, out.Body = c.words(lead)
	audit.SuccessFromContext(ctx, AuditRead).Int64("organization_id", organizationID).Msg("an email to somebody without a subscription was begun")
	return out, nil
}

// words are what an admin begins with.
func (c *controller) words(l entity.Lead) (subject, body string) {
	plans, of := c.Billing(l.OrganizationID), fmt.Sprintf("your organization \"%s\" on %s", oneLine(l.Organization), c.Origin)
	switch l.Reasons[0].Reason {
	case entity.LeadPayment:
		return "Did something go wrong with the payment?",
			"Hi,\n\nyou opened the payment page for " + of + " and did not finish. If you changed your mind, that is fine, and there is nothing to do.\n\nIf something did not work, or you have a question, reply to this email and we will help.\n\nSee the plans: " + plans
	case entity.LeadTrialEnds:
		return "Your trial ends soon: do you have any questions?",
			"Hi,\n\nthe trial of " + of + " ends on " + l.TrialEndsAt.UTC().Format("January 2, 2006") + ".\n\nDoes it do what you hoped for? If something is missing or unclear, reply to this email and we will help.\n\nSee your plan: " + plans
	case entity.LeadTrialIdle:
		return "Can we help you connect your first agent?",
			"Hi,\n\nyou have a trial for " + of + ", and no agent has connected to it yet.\n\nIf you got stuck on the way, reply to this email and tell us where. We will help.\n\nOpen AgentRQ: " + c.Origin + "/"
	}
	return "Can we help you choose a plan?",
		"Hi,\n\n" + of + " has no plan at the moment.\n\nIs there a question we can answer, or something you miss? Reply to this email and we will help.\n\nSee the plans: " + plans
}

// mail is l as it goes out to somebody, with their link to unsubscribe.
func (c *controller) mail(l entity.Letter, to, unsubscribe string) entity.Mail {
	s := c.Setting
	return entity.Mail{
		To: to, Subject: strings.TrimSpace(l.Subject), Body: strings.TrimSpace(strings.ReplaceAll(l.Body, "\r\n", "\n")) + "\n", ReplyTo: s.ReplyTo, Unsubscribe: unsubscribe,
		Footer: s.Company + ", " + s.Address + ". You get this email because you have an account on " + c.Origin + ".",
	}
}

func (c *controller) Preview(ctx context.Context, l entity.Letter) (string, error) {
	if lacks := c.lacks(); lacks != "" {
		return "", entity.ErrWriteOff{Lacks: lacks}
	}
	if err := l.Check(); err != nil {
		return "", err
	}
	audit.SuccessFromContext(ctx, AuditPreview).Int64("organization_id", l.OrganizationID).Msg("an email to somebody without a subscription was previewed")
	return c.Page(c.mail(l, "", c.Origin+UnsubscribePath)), nil
}

func (c *controller) Send(ctx context.Context, l entity.Letter) (entity.Lead, error) {
	lead, err := c.send(ctx, l)
	if err != nil {
		audit.FailureFromContext(ctx, AuditSend, reason(err)).Int64("organization_id", l.OrganizationID).Msg("an email to somebody without a subscription was not sent")
		return entity.Lead{}, err
	}
	c.Count(ctx, addon.Count{Action: ActionSend, Actor: "human"})
	audit.SuccessFromContext(ctx, AuditSend).Int64("organization_id", l.OrganizationID).Msg("an email to somebody without a subscription was sent")
	return lead, nil
}

// reason is why, in a word that names nobody.
func reason(err error) string {
	var wrong entity.WrongError
	var off entity.ErrWriteOff
	switch {
	case errors.As(err, &wrong):
		return "invalid"
	case errors.As(err, &off):
		return "off"
	case errors.Is(err, entity.ErrNoLead):
		return "not_listed"
	case errors.Is(err, entity.ErrUnsubscribed):
		return "unsubscribed"
	case errors.Is(err, entity.ErrContacted):
		return "contacted_since"
	case errors.Is(err, entity.ErrNotSent):
		return "mail_server"
	case errors.Is(err, entity.ErrMaybeSent):
		return "unclear"
	}
	return "error"
}

func (c *controller) send(ctx context.Context, l entity.Letter) (entity.Lead, error) {
	if lacks := c.lacks(); lacks != "" {
		return entity.Lead{}, entity.ErrWriteOff{Lacks: lacks}
	}
	if err := l.Check(); err != nil {
		return entity.Lead{}, err
	}
	// Without the key nobody knows who unsubscribed, and nothing is sent.
	key, err := c.secret(ctx, true)
	if err != nil {
		return entity.Lead{}, err
	}
	lead, err := c.one(ctx, l.OrganizationID)
	switch {
	case err != nil:
		return entity.Lead{}, err
	case lead.Unsubscribed:
		return entity.Lead{}, entity.ErrUnsubscribed
	case lead.Email == "":
		return entity.Lead{}, entity.ErrNoLead
	}
	// Written down before it goes: of two clicks, or two admins, one sends.
	was, is, err := c.claim(ctx, lead, l)
	if err != nil {
		return entity.Lead{}, err
	}
	// It is on its way though whoever clicked is gone.
	mail, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailTime)
	err = c.Params.Send(mail, c.mail(l, lead.Email, c.link(key, lead.Email)))
	cancel()
	after, cancel := context.WithTimeout(context.WithoutCancel(ctx), afterTime)
	defer cancel()
	if err != nil {
		zlog.Warn().Err(err).Int64("organization_id", lead.OrganizationID).Msg("[stripe] the mail server did not take an admin's email, or did not say so")
		// It may have gone, and stays written down: sent again it comes twice.
		if errors.Is(err, entity.ErrMaybeSent) {
			return entity.Lead{}, entity.ErrMaybeSent
		}
		c.release(after, was, is)
		return entity.Lead{}, entity.ErrNotSent
	}
	return c.sent(after, lead, is), nil
}

// claim writes down that the person is written to now: was is the row before, and
// is the one after it. ErrContacted when somebody has since l.ContactedAt.
func (c *controller) claim(ctx context.Context, lead entity.Lead, l entity.Letter) (was, is model.Lead, err error) {
	now := c.Now()
	err = c.change(ctx, lead.OrganizationID, func(r repository.Repository, row *model.Lead) error {
		// Of all their organizations, as it is one person.
		if err := r.HoldPerson(ctx, lead.UserID); err != nil {
			return err
		}
		last, err := r.LastContact(ctx, lead.UserID)
		if err != nil {
			return err
		}
		if !mapper.LeadTimeToEntity(last.ContactedAt).Equal(l.ContactedAt) {
			return entity.ErrContacted
		}
		was = *row
		row.ContactedAt, row.ContactedUserID, row.ContactedAdminID = &now, lead.UserID, l.AdminID
		is = *row
		is.Revision++
		return nil
	})
	return was, is, err
}

// release takes back what claim wrote, unless somebody changed the row since.
func (c *controller) release(ctx context.Context, was, is model.Lead) {
	was.Revision, was.UpdatedAt = is.Revision, c.Now()
	if saved, err := c.Repository.SaveLead(ctx, was); err != nil || !saved {
		zlog.Warn().Err(err).Int64("organization_id", was.OrganizationID).Msg("[stripe] an email that was not sent is still written down as sent")
	}
}

// sent is the lead after the email. That it cannot be read says nothing of the
// email, which must not go again.
func (c *controller) sent(ctx context.Context, before entity.Lead, is model.Lead) entity.Lead {
	after, err := c.one(ctx, before.OrganizationID)
	if err != nil {
		before.ContactedAt, before.ContactedAdminID, before.Revision = mapper.LeadTimeToEntity(is.ContactedAt), is.ContactedAdminID, is.Revision
		return before
	}
	return after
}
