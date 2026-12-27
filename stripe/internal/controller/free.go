// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// AuditEndFree is the audit line of an admin's date for the end of the Free
	// plan, set or taken back, and AuditFreeEnded that of the end itself.
	AuditEndFree   audit.Action = "admin.free.end"
	AuditFreeEnded audit.Action = "organization.free.ended"
)

const (
	day, week = 24 * time.Hour, 7 * 24 * time.Hour
	// mailTime is how long one email can take.
	mailTime = time.Minute
)

func (c *controller) FreePlan(ctx context.Context) (entity.FreePlan, error) {
	rows, err := c.Repository.ListFreeEndings(ctx)
	if err != nil {
		return entity.FreePlan{}, err
	}
	all, endings := mapper.FreeEndingsToEntity(rows)
	return entity.FreePlan{Organizations: all, Endings: endings, Mail: c.MailOn()}, nil
}

func (c *controller) FindFree(ctx context.Context, email string) ([]entity.FreeOrganization, error) {
	id, err := c.UserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	rows, err := c.Repository.ListFreeOf(ctx, id)
	if err != nil {
		return nil, err
	}
	return mapper.FreeOrganizationsToEntity(rows), nil
}

func (c *controller) EndFree(ctx context.Context, e entity.EndFree) (int64, error) {
	now := c.Now()
	// To the second, as the pages send it back to name those that end then.
	e.EndsAt = e.EndsAt.Truncate(time.Second)
	if !e.EndsAt.IsZero() && e.EndsAt.Before(now.Add(week)) {
		return 0, entity.WrongError{Field: "endsAt", Text: "Pick a time at least 7 days from now, so that everybody hears of it before."}
	}
	n, err := c.Repository.SaveFreeEnd(ctx, mapper.EndFreeToModel(e), mapper.TimeToModel(e.EndsAt), now)
	if err != nil || n == 0 {
		return 0, err
	}
	line := audit.SuccessFromContext(ctx, AuditEndFree).Int64("organizations", n)
	if e.OrganizationID != 0 {
		line = line.Str("organization_id", mapper.IDToView(e.OrganizationID))
	}
	if !e.Was.IsZero() {
		line = line.Time("before", e.Was)
	}
	if e.EndsAt.IsZero() {
		line.Msg("the Free plan stays after all")
	} else {
		line.Time("ends_at", e.EndsAt).Msg("the Free plan gets an end")
	}
	select {
	case c.free <- struct{}{}:
	default: // it is about to look anyway
	}
	return n, nil
}

// runFree sees to the Free plans that end, until ctx does.
func (c *controller) runFree(ctx context.Context) {
	t := time.NewTicker(c.Every)
	defer t.Stop()
	for {
		if err := c.seeToFree(ctx); err != nil && ctx.Err() == nil {
			zlog.Warn().Err(err).Msg("[stripe] the Free plans that end could not be seen to; it is tried again")
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.free:
		}
	}
}

// seeToFree sends the emails that are due, and ends the plans that are.
func (c *controller) seeToFree(ctx context.Context) error {
	for {
		rows, err := c.Repository.ListFreeDue(ctx, c.Now(), page)
		if err != nil || len(rows) == 0 {
			return err
		}
		for _, row := range rows {
			// The server that moves it is the one that sees to it. What fails
			// waits until then.
			claimed := c.Now().Add(later)
			mine, err := c.Repository.ClaimFree(ctx, row, claimed)
			if err != nil {
				return err
			}
			if !mine {
				continue
			}
			if err := c.seeTo(ctx, mapper.SubscriptionToEntity(row), claimed); err != nil {
				zlog.Warn().Err(err).Int64("organization_id", row.OrganizationID).Msg("[stripe] an organization could not be told of the end of its Free plan, which waits for it; it is tried again in an hour")
			}
		}
	}
}

// seeTo does what is due for s, which this server claimed.
func (c *controller) seeTo(ctx context.Context, s entity.Subscription, claimed time.Time) error {
	now, mail := c.Now(), c.MailOn()
	s, says, next := stepFree(s, now, mail)
	if says != nil && mail {
		if err := c.tell(ctx, s, says); err != nil {
			return err
		}
	}
	saved, err := c.Repository.SaveFree(ctx, mapper.FreeToModel(s, next, now), claimed)
	if err != nil {
		return err
	}
	if saved && s.Status == entity.StatusFreeEnded {
		audit.SuccessFromContext(ctx, AuditFreeEnded).Str("organization_id", mapper.IDToView(s.OrganizationID)).Msg("the Free plan of an organization ended")
	}
	return nil
}

// stepFree is s after what is due at now, the email that is to go before, nil
// for none, and when to look again, zero for never. Without email nobody is
// told, and the date stands. With it, the plan ends a week after the first
// email went, or later.
func stepFree(s entity.Subscription, now time.Time, mail bool) (_ entity.Subscription, says email, next time.Time) {
	switch {
	case s.Status != entity.StatusFree:
		// It subscribed, and has no Free plan that could end.
		s.FreeEndsAt, s.FreeTold, s.FreeToldAt = time.Time{}, entity.ToldNothing, time.Time{}
		return s, nil, time.Time{}
	case s.FreeEndsAt.IsZero():
		if s.FreeTold != entity.ToldNothing {
			says = staysFree
		}
		s.FreeTold, s.FreeToldAt = entity.ToldNothing, time.Time{}
		return s, says, time.Time{}
	case mail && s.FreeTold == entity.ToldNothing:
		says, s.FreeTold, s.FreeToldAt = endsFirst, entity.ToldFirst, now
		if least := now.Add(week); s.FreeEndsAt.Before(least) {
			// To the full hour, so that those who waited together end together.
			s.FreeEndsAt = least.Add(time.Hour - 1).Truncate(time.Hour)
		}
		if !s.FreeEndsAt.After(now.Add(week + day)) {
			// The next one would come right after it.
			s.FreeTold = entity.ToldWeek
		}
	case !s.FreeEndsAt.After(now):
		s.Status, s.EndedAt = entity.StatusFreeEnded, now
		s.FreeEndsAt, s.FreeTold, s.FreeToldAt = time.Time{}, entity.ToldNothing, time.Time{}
		return s, nil, time.Time{}
	case s.FreeTold != entity.ToldNothing && s.FreeTold != entity.ToldDay && !s.FreeEndsAt.After(now.Add(day)):
		says, s.FreeTold = endsSoon, entity.ToldDay
	case s.FreeTold == entity.ToldFirst && !s.FreeEndsAt.After(now.Add(week)):
		says, s.FreeTold = endsSoon, entity.ToldWeek
	}
	switch s.FreeTold {
	case entity.ToldFirst:
		return s, says, s.FreeEndsAt.Add(-week)
	case entity.ToldWeek:
		return s, says, s.FreeEndsAt.Add(-day)
	}
	return s, says, s.FreeEndsAt
}

// tell sends says to every admin of the organization of s. It is told once
// anybody was: the others are not told twice for one whose address fails.
func (c *controller) tell(ctx context.Context, s entity.Subscription, says email) error {
	admins, err := c.Repository.ListAdmins(ctx, s.OrganizationID)
	if err != nil {
		return err
	}
	name, err := c.Repository.OrganizationName(ctx, s.OrganizationID)
	if err != nil {
		return err
	}
	subject, body := says(letter{Organization: name, EndsAt: s.FreeEndsAt, Origin: c.Origin, Billing: c.Origin + billingPath})
	var failed error
	told := 0
	for _, id := range admins {
		ctx, cancel := context.WithTimeout(ctx, mailTime)
		err := c.Email(ctx, id, subject, body)
		cancel()
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		told++
	}
	if told > 0 || failed == nil {
		if failed != nil {
			zlog.Warn().Err(failed).Int64("organization_id", s.OrganizationID).Msg("[stripe] not every admin could be told of the end of the Free plan")
		}
		return nil
	}
	return fmt.Errorf("no admin could be told: %w", failed)
}
