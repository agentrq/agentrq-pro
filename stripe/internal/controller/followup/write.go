// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/people"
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

func (c *controller) Letter(ctx context.Context, id int64, found bool) (entity.Letter, error) {
	lead, err := c.one(ctx, id, found)
	if err != nil {
		return entity.Letter{}, err
	}
	out := entity.Letter{ID: lead.ID(), Organization: lead.Organization, Name: lead.Name, Email: lead.Email, Unsubscribed: lead.Unsubscribed, Bcc: &c.Setting.Bcc}
	if out.ContactedAt, out.ContactedAdminID, err = last(ctx, c.Repository, lead.UserID); err != nil {
		return entity.Letter{}, err
	}
	out.Subject, out.Body = c.words(lead)
	to(audit.SuccessFromContext(ctx, AuditRead), lead).Msg("an email to somebody was begun")
	return out, nil
}

// last is when somebody last wrote to the person, and which admin.
func last(ctx context.Context, r repository.Repository, userID int64) (time.Time, int64, error) {
	lead, err := r.LastContact(ctx, userID)
	if err != nil {
		return time.Time{}, 0, err
	}
	kept, err := r.ListPeople(ctx, userID)
	p := kept[userID]
	if alone := mapper.LeadTimeToEntity(p.ContactedAt); alone.After(mapper.LeadTimeToEntity(lead.ContactedAt)) {
		return alone, p.ContactedAdminID, err
	}
	return mapper.LeadTimeToEntity(lead.ContactedAt), lead.ContactedAdminID, err
}

// to says in the audit log who it was about: an organization, or a person who has
// none.
func to(e *zerolog.Event, l entity.Lead) *zerolog.Event {
	if l.OrganizationID == 0 {
		return e.Int64("person_id", l.UserID)
	}
	return e.Int64("organization_id", l.OrganizationID)
}

// whole keeps the name of an organization from being read as a placeholder.
var whole = strings.NewReplacer("{", "(", "}", ")")

// words are what an admin begins with. To one on no list nobody knows what.
func (c *controller) words(l entity.Lead) (subject, body string) {
	if len(l.Reasons) == 0 {
		return "", hi
	}
	plans, of := c.Billing(l.OrganizationID), fmt.Sprintf("your organization \"%s\" on %s", whole.Replace(oneLine(l.Organization)), c.Origin)
	switch l.Reasons[0].Reason {
	case entity.LeadPayment:
		return "Did something go wrong with the payment?",
			hi + "you opened the payment page for " + of + " and did not finish. If you changed your mind, that is fine, and there is nothing to do.\n\nIf something did not work, or you have a question, reply to this email and we will help.\n\nSee the plans: " + plans
	case entity.LeadTrialEnds:
		return "Your trial ends soon: do you have any questions?",
			hi + "the trial of " + of + " ends on " + l.TrialEndsAt.UTC().Format("January 2, 2006") + ".\n\nDoes it do what you hoped for? If something is missing or unclear, reply to this email and we will help.\n\nSee your plan: " + plans
	case entity.LeadTrialIdle:
		return "Can we help you connect your first agent?",
			hi + "you have a trial for " + of + ", and no agent has connected to it yet.\n\nIf you got stuck on the way, reply to this email and tell us where. We will help.\n\nOpen AgentRQ: " + c.Origin + "/"
	}
	return "Can we help you choose a plan?",
		hi + of + " has no plan at the moment.\n\nIs there a question we can answer, or something you miss? Reply to this email and we will help.\n\nSee the plans: " + plans
}

// hi begins each. It is "Hi," to whoever has no name that can be used.
const hi = "Hi {{name}},\n\n"

// fill puts the person's name into l, which is refused where it cannot be.
func (c *controller) fill(l entity.Letter, name string) (entity.Letter, error) {
	for _, text := range []struct {
		field string
		of    *string
	}{{"subject", &l.Subject}, {"body", &l.Body}} {
		filled, err := c.Fill(strings.TrimSpace(*text.of), name)
		if err != nil {
			return l, entity.WrongError{Field: text.field, Text: err.Error()}
		}
		*text.of = filled
	}
	return l, l.Check()
}

// copies are who gets a copy of l: never the person, who would see that there are
// any.
func (c *controller) copies(l entity.Letter, to string) ([]string, error) {
	bcc := c.Setting.Bcc
	if l.Bcc != nil {
		bcc = *l.Bcc
	}
	all, err := entity.CheckBcc(bcc)
	return slices.DeleteFunc(all, func(a string) bool { return people.FoldEmail(a) == people.FoldEmail(to) }), err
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
	lead, err := c.one(ctx, l.ID, l.Found)
	if err != nil {
		return "", err
	}
	if _, err = c.copies(l, lead.Email); err != nil {
		return "", err
	}
	if l, err = c.fill(l, lead.Name); err != nil {
		return "", err
	}
	to(audit.SuccessFromContext(ctx, AuditPreview), lead).Msg("an email to somebody was previewed")
	return c.Page(c.mail(l, "", c.Origin+UnsubscribePath)), nil
}

func (c *controller) Send(ctx context.Context, l entity.Letter) (entity.Sent, error) {
	lead, filled, bcc, err := c.send(ctx, l)
	if err != nil {
		audit.FailureFromContext(ctx, AuditSend, reason(err)).Int64("id", l.ID).Msg("an email to somebody was not sent")
		return entity.Sent{}, err
	}
	c.Count(ctx, addon.Count{Action: ActionSend, Actor: "human"})
	to(audit.SuccessFromContext(ctx, AuditSend), lead).Msg("an email to somebody was sent")
	// The person has theirs, whatever becomes of these.
	out := entity.Sent{Lead: lead, NoCopy: c.copy(ctx, lead, filled, bcc)}
	if len(bcc) > 0 {
		to(audit.SuccessFromContext(ctx, AuditCopy), lead).Int("copies", len(bcc)-len(out.NoCopy)).Int("not_sent", len(out.NoCopy)).Msg("a copy of an email to somebody went out")
	}
	return out, nil
}

// copy sends l, which the person has got, to each of bcc as well, and is those it
// did not reach. It has no link to unsubscribe: that is the person's.
func (c *controller) copy(ctx context.Context, lead entity.Lead, l entity.Letter, bcc []string) (failed []string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailTime)
	defer cancel()
	m := c.mail(l, lead.Email, "")
	for _, m.DeliverTo = range bcc {
		if err := c.Params.Send(ctx, m); err != nil {
			to(zlog.Warn().Err(err), lead).Msg("[stripe] the mail server did not take a copy of an admin's email, or did not say so")
			failed = append(failed, m.DeliverTo)
		}
	}
	return failed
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

// send sends l to the person, and is the lead after it, l as it went and who is to
// have a copy.
func (c *controller) send(ctx context.Context, l entity.Letter) (after entity.Lead, filled entity.Letter, bcc []string, err error) {
	if lacks := c.lacks(); lacks != "" {
		return after, l, nil, entity.ErrWriteOff{Lacks: lacks}
	}
	if err := l.Check(); err != nil {
		return after, l, nil, err
	}
	// Without the key nobody knows who unsubscribed, and nothing is sent.
	key, err := c.secret(ctx, true)
	if err != nil {
		return after, l, nil, err
	}
	// Who turned the news off a moment ago is not written to either.
	if err := c.carry(ctx); err != nil {
		return after, l, nil, err
	}
	lead, err := c.one(ctx, l.ID, l.Found)
	switch {
	case err != nil:
		return after, l, nil, err
	case lead.Unsubscribed:
		return after, l, nil, entity.ErrUnsubscribed
	case lead.Email == "":
		return after, l, nil, entity.ErrNoLead
	}
	// All that can be wrong with it is said before anything goes.
	if bcc, err = c.copies(l, lead.Email); err != nil {
		return after, l, nil, err
	}
	if filled, err = c.fill(l, lead.Name); err != nil {
		return after, l, nil, err
	}
	// Written down before it goes: of two clicks, or two admins, one sends.
	is, release, err := c.claim(ctx, lead, l)
	if err != nil {
		return after, l, nil, err
	}
	// It is on its way though whoever clicked is gone.
	mail, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailTime)
	err = c.Params.Send(mail, c.mail(filled, lead.Email, c.link(key, lead.Email)))
	cancel()
	then, cancel := context.WithTimeout(context.WithoutCancel(ctx), afterTime)
	defer cancel()
	if err != nil {
		to(zlog.Warn().Err(err), lead).Msg("[stripe] the mail server did not take an admin's email, or did not say so")
		// It may have gone, and stays written down: sent again it comes twice.
		if errors.Is(err, entity.ErrMaybeSent) {
			return after, l, nil, entity.ErrMaybeSent
		}
		if err := release(then); err != nil {
			to(zlog.Warn().Err(err), lead).Msg("[stripe] an email that was not sent is still written down as sent")
		}
		return after, l, nil, entity.ErrNotSent
	}
	// That it cannot be read says nothing of the email, which must not go again.
	if after, err = c.one(then, lead.ID(), true); err != nil {
		after = is
	}
	return after, filled, bcc, nil
}

// claim writes down that the person is written to now: is is the lead after it,
// and release takes it back, unless somebody changed it since. ErrContacted when
// somebody has written to them since l.ContactedAt.
func (c *controller) claim(ctx context.Context, lead entity.Lead, l entity.Letter) (is entity.Lead, release func(context.Context) error, err error) {
	is = lead
	is.ContactedAt, is.ContactedAdminID = c.Now(), l.AdminID
	if lead.OrganizationID == 0 {
		release, err = c.claimPerson(ctx, is, l)
		return is, release, err
	}
	var was model.Lead
	err = c.change(ctx, lead.OrganizationID, func(r repository.Repository, row *model.Lead) error {
		if err := free(ctx, r, lead.UserID, l.ContactedAt); err != nil {
			return err
		}
		was = *row
		row.ContactedAt, row.ContactedUserID, row.ContactedAdminID = &is.ContactedAt, lead.UserID, l.AdminID
		return nil
	})
	is.Revision = was.Revision + 1
	return is, func(ctx context.Context) error {
		was.Revision, was.UpdatedAt = is.Revision, c.Now()
		if saved, err := c.Repository.SaveLead(ctx, was); !saved {
			return cmp.Or(err, error(entity.ErrLeadChanged))
		}
		return nil
	}, err
}

// free holds the person until r's transaction ends, and is ErrContacted when
// somebody has written to them since at, for any organization of theirs.
func free(ctx context.Context, r repository.Repository, userID int64, at time.Time) error {
	if err := r.HoldPerson(ctx, userID); err != nil {
		return err
	}
	contacted, _, err := last(ctx, r, userID)
	if err == nil && !contacted.Equal(at) {
		err = entity.ErrContacted
	}
	return err
}

// claimPerson is claim for a person without an organization.
func (c *controller) claimPerson(ctx context.Context, is entity.Lead, l entity.Letter) (release func(context.Context) error, err error) {
	var was model.MailPerson
	err = c.Repository.Transaction(ctx, func(r repository.Repository) error {
		if err := free(ctx, r, is.UserID, l.ContactedAt); err != nil {
			return err
		}
		kept, err := r.ListPeople(ctx, is.UserID)
		if err != nil {
			return err
		}
		was = kept[is.UserID]
		return r.SaveContact(ctx, model.MailPerson{UserID: is.UserID, CreatedAt: is.ContactedAt, ContactedAt: &is.ContactedAt, ContactedAdminID: l.AdminID})
	})
	return func(ctx context.Context) error {
		return c.Repository.Transaction(ctx, func(r repository.Repository) error {
			// Somebody else may have written to them since.
			if err := free(ctx, r, is.UserID, is.ContactedAt); err != nil {
				return err
			}
			return r.SaveContact(ctx, model.MailPerson{UserID: is.UserID, CreatedAt: is.ContactedAt, ContactedAt: was.ContactedAt, ContactedAdminID: was.ContactedAdminID})
		})
	}, err
}
