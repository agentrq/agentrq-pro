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

	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	repository "github.com/agentrq/agentrq-pro/stripe/internal/repository/followup"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// apart is how long after an email to the admin the next one may go, and
	// retry when one that failed is tried again.
	apart, retry = time.Hour, 5 * time.Minute
	// off is after how long without a look they were turned off: what came
	// meanwhile is on the list, and in no email.
	off = 24 * time.Hour
	// mostNamed is how many an email names.
	mostNamed = 20
	// nameMost is how much of a name it has.
	nameMost = 80
)

// Start also writes down who can be written to from now on, as they sign up, and
// cleans up after an older server, which knows nothing of these
// tables and may have deleted an account.
func (c *controller) Start(ctx context.Context) error {
	go func() {
		defer close(c.done)
		c.round(ctx)
		if !c.alerts() && !c.Offered() {
			return
		}
		t := time.NewTicker(c.Every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				c.round(ctx)
			}
		}
	}()
	return nil
}

func (c *controller) Stop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.Grace)
	defer cancel()
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// round is one look, which waits while the server is in maintenance.
func (c *controller) round(ctx context.Context) {
	end, ok := addon.Round(ctx)
	if !ok {
		return
	}
	defer end()
	defer recovered.Log("[stripe] looking for who is new without a subscription")
	err := c.Repository.DeleteGone(ctx)
	if err == nil && c.Offered() {
		err = errors.Join(c.Repository.BeginPeople(ctx, c.Now()), c.carry(ctx))
	}
	if err == nil && c.alerts() {
		err = c.alert(ctx)
	}
	if err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[stripe] who is new could not be looked for, or the admin not be told of them; it is tried again")
	}
}

// alerts is whether an admin is told of who is new.
func (c *controller) alerts() bool { return c.On && c.Setting.AlertTo != "" && c.MailOn() }

// told is an organization on the list for a reason.
type told struct {
	organization int64
	reason       model.LeadReason
}

// alert tells the admin of who is new since the last time, in one email.
func (c *controller) alert(ctx context.Context) error {
	now := c.Now()
	all, err := c.leads(ctx)
	if err != nil {
		return err
	}
	row, first, err := c.begin(ctx, all, now)
	if err != nil || first {
		return err
	}
	fresh, err := c.fresh(ctx, all)
	if err != nil || len(fresh) == 0 || row.NextAt > now.Unix() {
		return err
	}
	next := now.Add(apart).Unix()
	if mine, err := c.Repository.ClaimAlert(ctx, row.NextAt, next); err != nil || !mine {
		return err
	}
	if err := c.named(ctx, fresh[:min(len(fresh), mostNamed)]); err != nil {
		return c.again(ctx, next, now, err)
	}
	subject, body := c.news(fresh)
	mail, cancel := context.WithTimeout(ctx, mailTime)
	defer cancel()
	// One that may have gone is not sent again: the list has them all.
	if err := c.Alert(mail, entity.Mail{To: c.Setting.AlertTo, Subject: subject, Body: body}); err != nil && !errors.Is(err, entity.ErrMaybeSent) {
		return c.again(ctx, next, now, err)
	}
	audit.SuccessFromContext(ctx, AuditAlert).Int("organizations", len(fresh)).Msg("the admin was told by email who is new without a subscription")
	return c.Repository.CreateTold(context.WithoutCancel(ctx), mapper.LeadToldToModel(fresh, now))
}

// again has it be tried soon, not in an hour.
func (c *controller) again(ctx context.Context, was int64, now time.Time, failed error) error {
	if _, err := c.Repository.ClaimAlert(context.WithoutCancel(ctx), was, now.Add(retry).Unix()); err != nil {
		zlog.Warn().Err(err).Msg("[stripe] the next email to the admin waits for an hour")
	}
	return failed
}

// begin is the pace. The first time, and after a while without a look, everybody
// on the list is taken as told: whoever turns this on sees them there.
func (c *controller) begin(ctx context.Context, all []entity.Lead, now time.Time) (row model.LeadAlert, first bool, err error) {
	err = c.Repository.Transaction(ctx, func(r repository.Repository) error {
		if row, first, err = r.StartAlerts(ctx, now); err != nil {
			return err
		}
		if first = first || now.Sub(time.Unix(row.SeenAt, 0)) > off; first {
			if err := r.CreateTold(ctx, mapper.LeadToldToModel(all, now)); err != nil {
				return err
			}
		}
		return r.SaveAlertSeen(ctx, now)
	})
	return row, first, err
}

// fresh are those of all with a reason that the admin was not told of, with such
// reasons alone. What was told of an organization is forgotten once it is off the
// list.
func (c *controller) fresh(ctx context.Context, all []entity.Lead) ([]entity.Lead, error) {
	rows, err := c.Repository.ListTold(ctx)
	if err != nil {
		return nil, err
	}
	known := make(map[told]bool, len(rows))
	for _, row := range rows {
		known[told{row.OrganizationID, row.Reason}] = true
		// Who opens a payment page again has no plan meanwhile, which is no news.
		if row.Reason == model.LeadPayment {
			known[told{row.OrganizationID, model.LeadNoPlan}] = true
		}
	}
	listed := map[int64]bool{}
	var out []entity.Lead
	for _, l := range all {
		listed[l.OrganizationID] = true
		var news []entity.LeadSince
		for _, r := range l.Reasons {
			if !known[told{l.OrganizationID, mapper.LeadReasonToStored(r.Reason)}] {
				news = append(news, r)
			}
		}
		if len(news) > 0 {
			l.Reasons = news
			out = append(out, l)
		}
	}
	for _, row := range rows {
		// What a later release wrote is left to that release.
		if !listed[row.OrganizationID] && row.Reason <= model.LeadReasonLast {
			if err := c.Repository.DeleteTold(ctx, row); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// reasons are what an email calls them.
var reasons = map[entity.LeadReason]string{
	entity.LeadNoPlan:    "signed up, no plan",
	entity.LeadPayment:   "opened the payment page, not finished",
	entity.LeadTrialEnds: "trial ends within 3 days",
	entity.LeadTrialIdle: "in the trial, but no agent has ever connected",
}

// inAlert is what an organization is called there: by its id where its name has an
// address in it, as of somebody who signed up with no other name.
func inAlert(l entity.Lead) string {
	if strings.Contains(l.Organization, "@") {
		return "organization " + mapper.IDToView(l.OrganizationID)
	}
	return oneLine(l.Organization)
}

// news is the email to the admin. It has no address: those stay on the server.
func (c *controller) news(fresh []entity.Lead) (subject, body string) {
	subject = "1 organization to follow up on"
	if n := len(fresh); n != 1 {
		subject = fmt.Sprintf("%d organizations to follow up on", n)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "New without a subscription on %s:\n\n", c.Origin)
	for _, l := range fresh[:min(len(fresh), mostNamed)] {
		why := make([]string, len(l.Reasons))
		for i, r := range l.Reasons {
			why[i] = reasons[r.Reason]
		}
		fmt.Fprintf(&out, "- %s: %s\n", inAlert(l), strings.Join(why, "; "))
	}
	if more := len(fresh) - mostNamed; more > 0 {
		fmt.Fprintf(&out, "- and %d more\n", more)
	}
	fmt.Fprintf(&out, "\nSee the list: %s/admin/stripe?followUp=1\n", c.Origin)
	return subject, out.String()
}

// oneLine is a name that somebody chose, as part of a line.
func oneLine(name string) string {
	runes := []rune(strings.Join(strings.Fields(name), " "))
	if len(runes) > nameMost {
		return string(runes[:nameMost-1]) + "…"
	}
	return string(runes)
}
