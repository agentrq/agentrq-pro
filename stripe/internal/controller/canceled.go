// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"slices"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// keeps is how long the data stays after the subscription ended, and
	// warnsAhead how long before its deletion the admins are told again, at the
	// latest. That is due an hour before, so that an email that goes a little
	// late still names the date of the first.
	keeps, warnsAhead = 14 * day, 3 * day
	warningDue        = warnsAhead + time.Hour
	// mostCanceled is how many an admin sees at once.
	mostCanceled = 100
)

func (c *controller) Canceled(ctx context.Context) (entity.CanceledPlan, error) {
	n, err := c.Repository.CountCanceled(ctx)
	if err != nil {
		return entity.CanceledPlan{}, err
	}
	rows, err := c.Repository.ListCanceled(ctx, mostCanceled)
	if err != nil {
		return entity.CanceledPlan{}, err
	}
	out := entity.CanceledPlan{Organizations: mapper.CanceledOrganizationsToEntity(rows), Count: n, Deletes: c.Deletes}
	for i, o := range out.Organizations {
		// Where the setting is another now, they are about to be told so.
		if this := o.ToldOf.Equal(o.EndedAt); !this || !c.Deletes {
			out.Organizations[i].DeletesAt = time.Time{}
		}
		if this := o.ToldOf.Equal(o.EndedAt); !this || c.Deletes || ofEarlier(o.WouldDeleteAt, o.EndedAt) {
			out.Organizations[i].WouldDeleteAt, out.Organizations[i].ConfirmedAt = time.Time{}, time.Time{}
		}
	}
	called := map[int64]*string{}
	for i, o := range out.Organizations {
		called[o.ID] = &out.Organizations[i].Name
	}
	return out, errors.Join(c.call(ctx, called), c.nameAdmins(ctx, out.Organizations))
}

func (c *controller) CanceledContents(ctx context.Context, organizationID int64) (entity.Contents, error) {
	row, err := c.Repository.GetByOrganization(ctx, organizationID)
	if errors.Is(err, repository.ErrNotFound) || err == nil && !mapper.SubscriptionToEntity(row).IsCanceled() {
		return entity.Contents{}, entity.ErrNotFound
	}
	if err != nil {
		return entity.Contents{}, err
	}
	account, err := c.Repository.AccountOf(ctx, organizationID)
	if err != nil {
		return entity.Contents{}, err
	}
	if account == 0 || account == addon.RootAccountID {
		return entity.Contents{}, entity.ErrNotFound
	}
	counts, err := c.Contents(ctx, account)
	if errors.Is(err, addon.ErrNotFound) {
		// Deleted just now: its organization goes a little later.
		return entity.Contents{}, entity.ErrNotFound
	}
	return mapper.ContentsToEntity(counts), err
}

// nameAdmins adds the admins' addresses, as many organizations have one name.
func (c *controller) nameAdmins(ctx context.Context, of []entity.CanceledOrganization) error {
	ids, users, admins := make([]int64, len(of)), []int64{}, map[int64][]int64{}
	for i, o := range of {
		ids[i] = o.ID
	}
	rows, err := c.Repository.ListAdminsOf(ctx, ids)
	if err != nil {
		return err
	}
	for _, a := range rows {
		users, admins[a.OrganizationID] = append(users, a.UserID), append(admins[a.OrganizationID], a.UserID)
	}
	emails, err := c.Emails(ctx, users)
	if err != nil {
		return err
	}
	for i, o := range of {
		for _, id := range admins[o.ID] {
			if emails[id] != "" {
				of[i].Admins = append(of[i].Admins, emails[id])
			}
		}
	}
	return nil
}

// canceledAnew has those be told that were told otherwise, or nothing, before
// this start or before a plan was on sale: the setting may be another, and email
// may have been off.
func (c *controller) canceledAnew(ctx context.Context) {
	told := []entity.CanceledTold{entity.CanceledUntold, entity.CanceledToldEnd}
	if !c.Deletes {
		told = []entity.CanceledTold{entity.CanceledUntold, entity.CanceledToldDate, entity.CanceledWarned}
	}
	now := c.Now()
	// A claim is never further ahead than later.
	if err := c.Repository.SaveCanceledDue(ctx, mapper.CanceledToldToModel(told...), now, now.Add(later)); err != nil {
		zlog.Warn().Err(err).Msg("[stripe] whom to tell of a subscription that ended could not be looked up; it is tried again in a day")
	}
}

// seeToCanceled tells the admins of the organizations whose subscription ended.
func (c *controller) seeToCanceled(ctx context.Context) error {
	return c.seeToDue(ctx, c.Repository.ListCanceledDue, func(row model.Subscription, claimed time.Time, r *round) error {
		s := ofThisEnd(mapper.SubscriptionToEntity(row))
		claim := mapper.CanceledToModel(s, claimed, c.Now())
		mine, err := c.Repository.ClaimCanceled(ctx, row, claim)
		if err != nil || !mine {
			return err
		}
		err = c.tellCanceled(ctx, s, claim, r)
		if r.away > 1 {
			// The others wait too.
			return err
		}
		if err != nil {
			zlog.Warn().Err(err).Int64("organization_id", row.OrganizationID).Msg("[stripe] an organization whose subscription ended could not be seen to, so nothing of it is deleted; it is tried again in an hour")
		}
		return nil
	})
}

// tellCanceled does what is due for s, which this server claimed.
func (c *controller) tellCanceled(ctx context.Context, s entity.Subscription, claim model.Subscription, r *round) error {
	if s.IsCanceled() && !c.readable(s) {
		// Of another account in Stripe, which cannot be asked: they are told
		// nothing, and nothing happens.
		return nil
	}
	t, err := c.terms(ctx, s.OrganizationID)
	if err != nil {
		return err
	}
	now := c.Now()
	is, says, next := stepCanceled(s, now, t)
	confirms := s.Canceled.ConfirmedAt.IsZero() && !is.Canceled.ConfirmedAt.IsZero()
	if says != nil || confirms {
		if says != nil && !c.MailOn() {
			return c.keepCanceled(ctx, s, now.Add(day), claim)
		}
		if says != nil && r.silent() {
			return errSilent
		}
		// Somebody may have subscribed since.
		was := s.EndedAt
		s, _, err = c.readCanceled(ctx, s.OrganizationID, r)
		if err != nil {
			return err
		}
		if s.IsCanceled() && !s.EndedAt.Equal(was) {
			// Another end, which the claim is not of. It is due at once, and
			// whoever claims it tells of it.
			return nil
		}
		is, says, next = stepCanceled(s, now, t)
	}
	if says != nil {
		err := c.tell(ctx, s.OrganizationID, letter{EndsAt: s.EndedAt, DeletesAt: is.Canceled.DeletesAt, Was: s.Canceled.DeletesAt}, says, r)
		if errors.Is(err, entity.ErrNoAddress) {
			// Nobody was told, so there is no date.
			return c.keepCanceled(ctx, s, now.Add(day), claim)
		}
		if err != nil {
			return err
		}
	}
	if confirms && is.IsCanceled() {
		zlog.Info().Int64("organization_id", s.OrganizationID).Time("ended_at", s.EndedAt).Msg("[stripe] the subscription of this organization is over, and its data would be deleted now; deleting is off")
	}
	return c.keepCanceled(ctx, is, next, claim)
}

// readCanceled asks Stripe how it stands, and leaves some of Stripe's limit of
// requests to people. It is also the subscription in Stripe, if there is one.
func (c *controller) readCanceled(ctx context.Context, organizationID int64, r *round) (entity.Subscription, entity.Bought, error) {
	s, b, err := c.refresh(ctx, organizationID, checkout{})
	if err == nil || unclear(err) {
		r.away = 0
	} else {
		r.away++
	}
	if !wait(ctx, time.After(c.Pause)) {
		return s, b, ctx.Err()
	}
	return ofThisEnd(s), b, err
}

// terms are what the end of a subscription means for an organization: whether
// data is deleted at all, whether that of this one never is, and whether a plan
// is on sale.
type terms struct{ deletes, never, selling bool }

// terms are those of an organization now. The data of root's is never deleted,
// as it is never closed either.
func (c *controller) terms(ctx context.Context, organizationID int64) (terms, error) {
	admins, err := c.Repository.ListAdmins(ctx, organizationID)
	if err != nil {
		return terms{}, err
	}
	plans, err := c.Repository.ListPlans(ctx)
	never := slices.Contains(admins, addon.RootAccountID)
	return terms{deletes: c.Deletes && !never, never: never, selling: slices.ContainsFunc(plansOf(plans), sells)}, err
}

// keepCanceled keeps what was told, also by a server that stops: it would be
// told again.
func (c *controller) keepCanceled(ctx context.Context, s entity.Subscription, next time.Time, claim model.Subscription) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTime)
	defer cancel()
	return c.Repository.SaveCanceled(ctx, mapper.CanceledToModel(s, next, c.Now()), claim)
}

// ofThisEnd is s without what its admins were told of another end.
func ofThisEnd(s entity.Subscription) entity.Subscription {
	switch {
	case !s.IsCanceled():
		s.Canceled = entity.Canceled{}
	case !s.Canceled.EndedAt.Equal(s.EndedAt):
		s.Canceled = entity.Canceled{EndedAt: s.EndedAt}
	}
	return s
}

// stepCanceled is s once its admins were told what says tells them, nil for
// nothing, and when to look again, zero for never. No date is ever further back
// than what they were told: whoever is told late has as long as anybody. While
// no plan is on sale they go on working and could not keep their data by
// choosing one: they are told once there is one.
func stepCanceled(s entity.Subscription, now time.Time, t terms) (_ entity.Subscription, says email, next time.Time) {
	is := &s.Canceled
	if !s.IsCanceled() {
		return s, nil, time.Time{}
	}
	if !t.deletes {
		return stepKept(s, now, t)
	}
	dated := is.Told == entity.CanceledToldDate || is.Told == entity.CanceledWarned
	is.WouldDeleteAt, is.ConfirmedAt, is.WouldWarn = time.Time{}, time.Time{}, false
	switch warns := is.DeletesAt.Add(-warningDue); {
	case !t.selling && (!dated || !now.Before(warns)):
		return s, nil, now.Add(day)
	case !dated:
		says, is.Told, is.DeletesAt = ended, entity.CanceledToldDate, fullHour(now.Add(keeps))
		return s, says, is.DeletesAt.Add(-warningDue)
	case is.Told == entity.CanceledToldDate && now.Before(warns):
		return s, nil, warns
	case is.Told == entity.CanceledToldDate, !now.Before(is.DeletesAt.Add(day)):
		// Also when nobody saw to it at its date: the add-on may have been off
		// for long, and they do not think of it any more.
		says, is.Told = deletesSoon, entity.CanceledWarned
		if least := now.Add(warnsAhead); is.DeletesAt.Before(least) {
			is.DeletesAt = fullHour(least)
		}
	}
	return s, says, is.DeletesAt.Add(day)
}

// stepKept is stepCanceled where nothing is deleted. The date on which it would
// have been is kept for the server's admins, and goes the way of one that counts:
// it moves where a warning would have gone out late, and once nobody saw to it.
func stepKept(s entity.Subscription, now time.Time, t terms) (_ entity.Subscription, says email, next time.Time) {
	is := &s.Canceled
	switch is.Told {
	case entity.CanceledUntold:
		if !t.selling {
			return s, nil, now.Add(day)
		}
		says = ended
	case entity.CanceledToldDate, entity.CanceledWarned:
		says = keptAfterAll
	}
	is.Told, is.DeletesAt = entity.CanceledToldEnd, time.Time{}
	if t.never || ofEarlier(is.WouldDeleteAt, is.EndedAt) {
		is.WouldDeleteAt, is.ConfirmedAt, is.WouldWarn = time.Time{}, time.Time{}, false
	}
	none := is.WouldDeleteAt.IsZero()
	switch warns := is.WouldDeleteAt.Add(-warningDue); {
	case t.never || !is.ConfirmedAt.IsZero():
		return s, says, time.Time{}
	case !t.selling && (none || !now.Before(warns)):
		return s, says, now.Add(day)
	case none:
		is.WouldDeleteAt = fullHour(now.Add(keeps))
		return s, says, is.WouldDeleteAt.Add(-warningDue)
	case !is.WouldWarn && now.Before(warns):
		return s, says, warns
	case !is.WouldWarn, !now.Before(is.WouldDeleteAt.Add(day)):
		is.WouldWarn = true
		if least := now.Add(warnsAhead); is.WouldDeleteAt.Before(least) {
			is.WouldDeleteAt = fullHour(least)
		}
	case !now.Before(is.WouldDeleteAt):
		is.ConfirmedAt = now
		return s, says, time.Time{}
	}
	return s, says, is.WouldDeleteAt
}

// ofEarlier is whether a date is of an earlier end: from the one at ended on
// everybody has the full time.
func ofEarlier(date, ended time.Time) bool { return date.Before(ended.Add(keeps)) }
