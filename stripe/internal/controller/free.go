// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/recovered"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

const (
	// AuditEndFree is the audit line of an admin's date for the end of the Free
	// plan, set or taken back, and AuditFreeEnded that of the end itself.
	AuditEndFree   audit.Action = "admin.free.end"
	AuditFreeEnded audit.Action = "organization.free.ended"
	// AuditDeleteFree is the audit line of an admin's date for the data of those
	// whose Free plan has ended, set or taken back, and AuditKeepFree that of an
	// organization being exempted, or not any more.
	AuditDeleteFree audit.Action = "admin.free.deletion"
	AuditKeepFree   audit.Action = "admin.free.keep"
)

const (
	day, week = 24 * time.Hour, 7 * 24 * time.Hour
	// saveTime is how long a server that stops takes to keep what it told.
	saveTime = 2 * time.Second
	// leastFree is how many of those that have or had the Free plan an admin sees
	// at first, and mostFree at most.
	leastFree, mostFree = 100, 10_000
)

var (
	// errSilent is a mail server that does not answer.
	errSilent = errors.New("the mail server does not answer")
	// errWaits is an email that was not tried, as it did not for others.
	errWaits = errors.New("the mail server did not answer for others, so this waits")
	// errLate is a claim that is over, or as good as: another server may have it.
	errLate = errors.New("this server was held up, and another one may be telling them")
	// errPanicked is a step that panicked, which is in the log.
	errPanicked = errors.New("it panicked")
)

// guard is what step answers, and errPanicked when it panics: what, in the
// background, ends neither the server nor what comes after it.
func guard(what string, step func() error) (err error) {
	err = errPanicked
	defer recovered.Log("[stripe] " + what)
	return step()
}

func (c *controller) FreePlan(ctx context.Context) (entity.FreePlan, error) {
	rows, err := c.Repository.ListFreeEndings(ctx)
	if err != nil {
		return entity.FreePlan{}, err
	}
	over, err := c.Repository.ListFreeDeletions(ctx)
	if err != nil {
		return entity.FreePlan{}, err
	}
	plans, err := c.Repository.ListPlans(ctx)
	if err != nil {
		return entity.FreePlan{}, err
	}
	out := entity.FreePlan{Mail: c.MailOn(), Selling: c.selling(plans)}
	out.Organizations, out.Kept, out.Endings = mapper.FreeEndingsToEntity(rows)
	out.Deleted, out.Ended = mapper.FreeDeletionsToEntity(over)
	return out, nil
}

func (c *controller) FreeOrganizations(ctx context.Context, most int) (entity.FreeOrganizations, error) {
	rows, n, err := c.Repository.ListFree(ctx, min(cmp.Or(most, leastFree), mostFree))
	if err != nil {
		return entity.FreeOrganizations{}, err
	}
	out := entity.FreeOrganizations{Organizations: mapper.FreeOrganizationsToEntity(rows), Count: n}
	ids, called := make([]int64, len(rows)), map[int64]*string{}
	for i, o := range out.Organizations {
		ids[i], called[o.ID] = o.ID, &out.Organizations[i].Name
	}
	admins, err := c.adminsOf(ctx, ids)
	for i, o := range out.Organizations {
		out.Organizations[i].Admins = admins[o.ID]
	}
	return out, errors.Join(err, c.call(ctx, called))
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
	out := mapper.FreeOrganizationsToEntity(rows)
	called := map[int64]*string{}
	for i, o := range out {
		called[o.ID] = &out[i].Name
	}
	return out, c.call(ctx, called)
}

// call has each organization's name be what it is called. It is asked for all of
// them at once.
func (c *controller) call(ctx context.Context, of map[int64]*string) error {
	accounts, err := c.Repository.ListAccountsOf(ctx, slices.Collect(maps.Keys(of)))
	if err != nil {
		return err
	}
	owners := make([]int64, len(accounts))
	for i, a := range accounts {
		owners[i] = a.ID
	}
	names, err := c.Names(ctx, owners)
	for _, a := range accounts {
		*of[a.OrganizationID] = c.Called(*of[a.OrganizationID], names[a.ID])
	}
	return err
}

func (c *controller) EndFree(ctx context.Context, e entity.EndFree) (int64, error) {
	now := c.Now()
	// To the second, as the pages send it back to name those that end then.
	e.EndsAt, e.DeletesAt, e.Was, e.WasDeletes = e.EndsAt.UTC().Truncate(time.Second), e.DeletesAt.UTC().Truncate(time.Second), e.Was.UTC(), e.WasDeletes.UTC()
	if e.EndsAt.IsZero() {
		e.DeletesAt = time.Time{}
	}
	// An end that is near already may stay where only the other date changes.
	if !e.EndsAt.IsZero() && !e.EndsAt.Equal(e.Was) && e.EndsAt.Before(now.Add(week)) {
		return 0, entity.WrongError{Field: "endsAt", Text: "Pick a time at least 7 days from now, so that everybody hears of it before."}
	}
	// So may a date for the data that stays where only the end changes: it is of
	// those alone that have it.
	if e.Was.IsZero() || !e.DeletesAt.Equal(e.WasDeletes) {
		if err := c.checkDeletion(ctx, e.DeletesAt, now); err != nil {
			return 0, err
		}
	}
	if !e.DeletesAt.IsZero() && e.DeletesAt.Before(e.EndsAt) {
		return 0, entity.WrongError{Field: "deletesAt", Text: "Pick a time that is not before the end of the plan."}
	}
	which, dates := mapper.EndFreeToModel(e)
	n, err := c.Repository.SaveFreeEnd(ctx, which, dates, now)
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
	if !e.DeletesAt.IsZero() {
		line = line.Time("deletes_at", e.DeletesAt)
	}
	if e.EndsAt.IsZero() {
		line.Msg("the Free plan stays after all")
	} else {
		line.Time("ends_at", e.EndsAt).Msg("the Free plan gets an end")
	}
	c.look()
	return n, nil
}

// checkDeletion is why no data can be deleted at the time at, nil for zero.
func (c *controller) checkDeletion(ctx context.Context, at, now time.Time) error {
	wrong := func(text string) error { return entity.WrongError{Field: "deletesAt", Text: text} }
	switch {
	case at.IsZero():
		return nil
	case at.Before(now.Add(keeps)):
		return wrong("Pick a time at least 14 days from now, so that everybody can act on it.")
	case !c.MailOn():
		return wrong("This server sends no email, and nothing is deleted that nobody was told of.")
	}
	plans, err := c.Repository.ListPlans(ctx)
	if err == nil && !c.selling(plans) {
		err = wrong("Put a plan on sale first: until then nobody could keep their data by choosing one.")
	}
	return err
}

func (c *controller) DeleteFree(ctx context.Context, d entity.DeleteFree) (int64, error) {
	now := c.Now()
	d.DeletesAt, d.Was = d.DeletesAt.UTC().Truncate(time.Second), d.Was.UTC()
	if d.DeletesAt.Equal(d.Was) {
		return 0, nil
	}
	if err := c.checkDeletion(ctx, d.DeletesAt, now); err != nil {
		return 0, err
	}
	n, err := c.Repository.SaveFreeDeletion(ctx, mapper.TimeToModel(d.Was), mapper.TimeToModel(d.DeletesAt), now)
	if err != nil || n == 0 {
		return 0, err
	}
	line := audit.SuccessFromContext(ctx, AuditDeleteFree).Int64("organizations", n)
	if !d.Was.IsZero() {
		line = line.Time("before", d.Was)
	}
	if d.DeletesAt.IsZero() {
		line.Msg("the data of those whose Free plan ended stays after all")
	} else {
		line.Time("deletes_at", d.DeletesAt).Msg("the data of those whose Free plan ended gets a date for its deletion")
	}
	c.look()
	return n, nil
}

func (c *controller) KeepFree(ctx context.Context, k entity.KeepFree) (bool, error) {
	changed, now := false, c.Now()
	err := c.Repository.Transaction(ctx, func(r repository.Repository) (err error) {
		given := false
		if !k.Keep {
			changed, err = r.SaveFreeKept(ctx, k.OrganizationID, false, now)
			return err
		}
		row, err := r.GetByOrganization(ctx, k.OrganizationID)
		if errors.Is(err, repository.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if s := mapper.SubscriptionToEntity(row); slices.Contains(planless, s.Status) && !s.UnknownPrice {
			free := mapper.NewToModel([]int64{k.OrganizationID}, entity.StatusFree, entity.PlanFree, now)[0]
			given, err = r.SaveFreeGiven(ctx, k.OrganizationID, free, now)
			if err == nil && !given {
				err = entity.ErrEmptying
			}
			if err != nil {
				return err
			}
			// Nothing that they were told of an end counts any more.
			if err := r.ForgetCanceled(ctx, k.OrganizationID, now); err != nil {
				return err
			}
		} else if _, err := r.SaveFreeEnd(ctx, model.FreeWhich{OrganizationID: k.OrganizationID}, model.FreeDates{}, now); err != nil {
			return err
		}
		changed, err = r.SaveFreeKept(ctx, k.OrganizationID, true, now)
		// It may have been exempt already, and without a plan.
		changed = changed || given
		return err
	})
	if err != nil || !changed {
		return false, err
	}
	audit.SuccessFromContext(ctx, AuditKeepFree).Str("organization_id", mapper.IDToView(k.OrganizationID)).Bool("keep", k.Keep).Msg("an organization was exempted from the end of the Free plan, or not any more")
	c.ReadClosed(ctx)
	c.look()
	return true, nil
}

// look has runNotices look now.
func (c *controller) look() {
	select {
	case c.notices <- struct{}{}:
	default: // it is about to look anyway
	}
}

// runNotices sees to the Free plans that end, to the subscriptions that did and
// to those that are paid soon or were cancelled, until ctx ends.
func (c *controller) runNotices(ctx context.Context) {
	if now := c.Now(); c.MailOn() {
		// Email may have been off when a date was set. What may have gone waits
		// for up to a day (afterSilence), and is left to that: a restart would
		// send it again.
		if err := c.Repository.SaveFreeUntoldDue(ctx, now, now.Add(day+clocks)); err != nil {
			zlog.Warn().Err(err).Msg("[stripe] whom nobody told of the end of the Free plan could not be looked up; they are at the date")
		}
	}
	t := time.NewTicker(c.Every)
	defer t.Stop()
	var anew time.Time
	for {
		c.see(ctx, &anew)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-c.notices:
		}
	}
}

// inRound does work as a round of the server's jobs, which waits while the
// server is in maintenance, and not at all once it stops.
func inRound(ctx context.Context, work func()) {
	if end, ok := addon.Round(ctx); ok {
		defer end()
		work()
	}
}

// see is one time of runNotices. anew is when what ended is looked at again.
// Each organization is seen to in a round of its own (seeToDue). seen comes
// first, and again before anything is deleted: maintenance may have lasted
// hours by then, and whoever could not act meanwhile gets that time back.
func (c *controller) see(ctx context.Context, anew *time.Time) {
	var err error
	inRound(ctx, func() {
		// Again each day: an older server that still ran may have written over it.
		if now := c.Now(); !now.Before(*anew) {
			c.canceledAnew(ctx)
			*anew = now.Add(day)
		}
		// First, as a date that nobody could act on does not count.
		err = c.seen(ctx)
	})
	if err == nil {
		err = c.seeToFree(ctx)
	}
	if err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[stripe] the Free plans that end could not be seen to; it is tried again")
	}
	err = nil
	inRound(ctx, func() { err = errors.Join(c.seen(ctx), c.dropDates(ctx)) })
	if err == nil {
		err = c.seeToCanceled(ctx)
	}
	if err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[stripe] those whose subscription ended could not all be seen to, and nothing of theirs is deleted; it is tried again")
	}
	if err := c.seeToPayments(ctx); err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[stripe] not everybody could be told of their next payment, or of the end of their subscription; it is tried again")
	}
	inRound(ctx, func() {
		if err := c.endFormerAdmins(ctx); err != nil && ctx.Err() == nil {
			zlog.Warn().Err(err).Msg("[stripe] a payment page that a former admin opened could not be closed; it is tried again")
		}
	})
}

// seeToFree sends the emails that are due, and ends the plans that are.
func (c *controller) seeToFree(ctx context.Context) error {
	return c.seeToDue(ctx, c.Repository.ListFreeDue, func(row model.Subscription, claimed time.Time, r *round) error {
		mine, err := c.Repository.ClaimFree(ctx, row, claimed)
		if err != nil || !mine {
			return err
		}
		if err := c.seeTo(ctx, mapper.SubscriptionToEntity(row), claimed, r); err != nil {
			zlog.Warn().Err(err).Int64("organization_id", row.OrganizationID).Msg("[stripe] the end of an organization's Free plan could not be seen to, and waits; it is tried again in an hour")
		}
		return nil
	})
}

// seeToDue has one see to each row that due lists, until none is left. One
// claims the row first, until claimed: the server that moves it is the one that
// sees to it, and what fails waits until then. Each is a round of the server's
// jobs. After longer than later between two, as in maintenance, it ends: what
// comes next is decided once seen has given that time back.
func (c *controller) seeToDue(ctx context.Context, due func(ctx context.Context, now time.Time, most int) ([]model.Subscription, error), one func(row model.Subscription, claimed time.Time, r *round) error) error {
	r, start := &round{}, c.Now()
	last := start.Round(0) // by the clock on the wall, as below
	for {
		// Those of the start alone: what waits for a claim is of the next round,
		// however long this one takes.
		rows, err := due(ctx, start, page)
		if err != nil || len(rows) == 0 {
			return err
		}
		broke := false
		for _, row := range rows {
			end, ok := addon.Round(ctx)
			if !ok {
				return ctx.Err()
			}
			now := c.Now().Round(0)
			if now.Sub(last) > later {
				end()
				return nil
			}
			last = now
			wait := later
			if r.silent() {
				// Before those that hang, in the next round.
				wait = soon
			}
			// By the clock on the wall, without Go's other one: that stands
			// still while the machine is suspended.
			claimed := c.Now().Add(wait).Round(0)
			finished := false
			func() {
				defer end()
				defer recovered.Log("[stripe] seeing to an organization")
				err = one(row, claimed, r)
				finished = true
			}()
			if err != nil {
				return err
			}
			broke = broke || !finished
		}
		if broke {
			// It may not be claimed, and would be listed for good.
			return nil
		}
	}
}

// round is one time of seeing to all that are due. hung counts the addresses
// that the mail server gave no answer for, and away the readings in a row that
// failed as Stripe is away. waiting counts those whose data is deleted later, as
// enough was deleted for now, and queued those of them after the end of Free.
type round struct{ hung, away, waiting, queued int }

// silent is whether no other email is to wait for the mail server in this
// round. One that hangs may be the address: the others still get theirs.
func (r *round) silent() bool { return r.hung >= 2 }

// seeTo does what is due for s, which this server claimed.
func (c *controller) seeTo(ctx context.Context, was entity.Subscription, claimed time.Time, r *round) error {
	if was.Status == entity.StatusUnknown || was.Status == entity.StatusFree && was.UnknownPrice {
		// A later release's is left to that release. Who pays a price of
		// Stripe's own works on, and the date waits: it counts once that is over.
		return nil
	}
	if !was.FreeDeletesAt.IsZero() {
		// Root's organization is never closed, so nothing of it is deleted.
		admins, err := c.Repository.ListAdmins(ctx, was.OrganizationID)
		if err != nil {
			return err
		}
		if slices.Contains(admins, addon.RootAccountID) {
			was.FreeDeletesAt = time.Time{}
		}
	}
	now, mail := c.Now(), c.MailOn()
	s, says, next := stepFree(was, now, mail)
	if s.Status == entity.StatusFreeEnded && was.CheckoutPlanID != entity.PlanNone {
		// Somebody may have paid on Stripe's page, or still can.
		read, err := c.readCheckout(ctx, was.OrganizationID)
		if err != nil {
			return err
		}
		if read.Status != entity.StatusFree || read.UnknownPrice || read.CheckoutPlanID != entity.PlanNone {
			return nil // seen to again once the claim is over
		}
		read.FreeDeletesAt = was.FreeDeletesAt
		s, says, next = stepFree(read, now, mail)
	}
	if says != nil && mail {
		l := letter{EndsAt: s.FreeEndsAt, DeletesAt: s.FreeDeletesAt, Kept: s.FreeDeletesAt.IsZero() && !was.FreeDeletesTold.IsZero(), Free: true, ToldAt: was.FreeToldAt}
		if err := c.tell(ctx, s.OrganizationID, l, says, claimed, r); err != nil && (untold(was) || undated(was) || !errors.Is(err, entity.ErrNoAddress)) {
			again := claimed
			if errors.Is(err, errSilent) {
				again = afterSilence(now, s.FreeEndsAt, claimed)
				// It may have gone, with the name that the plan has now.
				was.FreeToldAt = s.FreeToldAt
			}
			unheard := was.FreeTold == entity.ToldNothing || was.FreeTold == entity.ToldNobody
			if unheard {
				was.FreeTold = entity.ToldNobody
			}
			if unheard || !again.Equal(claimed) {
				err = errors.Join(err, c.keepTold(ctx, was, again, now, claimed))
			}
			return err
		}
	}
	if s.Status != entity.StatusFreeEnded {
		return c.keepTold(ctx, s, next, now, claimed)
	}
	saved, err := c.Repository.SaveFreeEnded(ctx, mapper.FreeEndedToModel(s, next, now), claimed)
	if err != nil {
		return err
	}
	if saved {
		audit.SuccessFromContext(ctx, AuditFreeEnded).Str("organization_id", mapper.IDToView(s.OrganizationID)).Msg("the Free plan of an organization ended")
	}
	return nil
}

// afterSilence is when to send an email again that the mail server took without
// an answer. It may have gone all the same, so that is not each hour but a day
// later, or halfway to before, the time that it tells of, if that is sooner:
// they are to hear of it before. Never sooner than claimed.
func afterSilence(now, before, claimed time.Time) time.Time {
	wait := day
	if half := before.Sub(now) / 2; half > 0 {
		wait = min(wait, half)
	}
	if at := now.Add(wait); at.After(claimed) {
		return at
	}
	return claimed
}

// readCheckout reads whether an organization paid for the checkout it opened,
// which is gone from what it returns once nobody can have. One that can never be
// read again would keep Free for good.
func (c *controller) readCheckout(ctx context.Context, organizationID int64) (entity.Subscription, error) {
	s, err := c.Refresh(ctx, organizationID)
	elsewhere := s.CustomerID != "" && s.StripeAccount != c.Service.Account()
	switch {
	case err != nil && !errors.Is(err, service.ErrGone):
		return s, err
	case err == nil && elsewhere && !service.Sandbox(s.StripeAccount):
		// It may have paid there, and can buy nothing here until that is known.
		return s, entity.ErrElsewhere
	case (err != nil || elsewhere || s.CustomerID == "") && c.Now().After(s.PayableUntil):
		s.CheckoutPlanID = entity.PlanNone
	}
	return s, nil
}

// saving is ctx for writing down what was told. A server that stops has saveTime
// for it, and one that runs has no limit: in maintenance the write waits until
// that is over, and lost, it would have them told again.
func saving(ctx context.Context) (context.Context, func()) {
	out, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(saveTime, cancel) })
	return out, func() { stop(); cancel() }
}

// keepTold keeps what was told, also by a server that stops: it would be told
// again.
func (c *controller) keepTold(ctx context.Context, s entity.Subscription, next, now, claimed time.Time) error {
	ctx, cancel := saving(ctx)
	defer cancel()
	return c.Repository.SaveFreeTold(ctx, mapper.FreeToModel(s, next, now), claimed)
}

// untold is whether the Free plan of s has a date that no admin was told of.
func untold(s entity.Subscription) bool {
	switch s.FreeTold {
	case entity.ToldNothing, entity.ToldEarlier, entity.ToldNobody:
		return !s.FreeEndsAt.IsZero()
	}
	return false
}

// undated is whether the admins of s, which has the Free plan, were told of
// another date for their data than there is now, or of one while there is none.
func undated(s entity.Subscription) bool { return !s.FreeDeletesAt.Equal(s.FreeDeletesTold) }

// dateData is s once its admins are told at now of the date for their data: it
// is the one that an admin set, or later. Nobody has less time than after a
// subscription that ended.
func dateData(s entity.Subscription, now time.Time) entity.Subscription {
	if !s.FreeDeletesAt.IsZero() {
		if least := fullHour(now.Add(keeps)); undated(s) && s.FreeDeletesAt.Before(least) {
			s.FreeDeletesAt = least
		}
		if s.FreeDeletesAt.Before(s.FreeEndsAt) {
			s.FreeDeletesAt = s.FreeEndsAt
		}
	}
	s.FreeDeletesTold = s.FreeDeletesAt
	return s
}

// afterFree is what is to become of the data of s, whose Free plan ends now: the
// date counts that its admins were told, and they are told of one that they were
// not.
func afterFree(s entity.Subscription, now time.Time) (is entity.Canceled, next time.Time) {
	is = entity.Canceled{EndedAt: now, DeletedAt: s.Canceled.DeletedAt}
	switch stays := s.FreeDeletesAt.IsZero(); {
	case stays && undated(s):
		is.Told, next = entity.CanceledToldDate, now // They are yet to hear that it stays.
	case undated(s):
		next = now
	case !stays:
		is.Told, is.DeletesAt = entity.CanceledToldDate, s.FreeDeletesAt
		next = is.DeletesAt.Add(-warningDue)
	}
	if !is.DeletedAt.IsZero() {
		next = now // It was deleted once: whether there is any is looked at.
	}
	return is, next
}

// stepFree is s after what is due at now, the email that is to go before, nil
// for none, and when to look again, zero for never; for a plan that ends now it
// is when to see to the data after it. Without email nobody is told, and the
// date stands. With it, the plan ends a week after the first email went, or
// later.
func stepFree(s entity.Subscription, now time.Time, mail bool) (_ entity.Subscription, says email, next time.Time) {
	switch {
	case s.Status != entity.StatusFree:
		// It subscribed, and has no Free plan that could end.
		s.FreeEndsAt, s.FreeTold, s.FreeToldAt = time.Time{}, entity.ToldNothing, time.Time{}
		s.FreeDeletesAt, s.FreeDeletesTold = time.Time{}, time.Time{}
		return s, nil, time.Time{}
	case s.FreeEndsAt.IsZero():
		if s.FreeTold != entity.ToldNothing && s.FreeTold != entity.ToldNobody {
			says = staysFree
		}
		s.FreeTold = entity.ToldNothing
		s.FreeDeletesAt, s.FreeDeletesTold = time.Time{}, time.Time{}
		return s, says, time.Time{}
	case mail && untold(s):
		says, s.FreeTold = endsFirst, entity.ToldFirst
		if s.FreeToldAt.IsZero() {
			s.FreeToldAt = now
		}
		if least := now.Add(week); s.FreeEndsAt.Before(least) {
			// To the full hour, so that those who waited together end together.
			s.FreeEndsAt = fullHour(least)
		}
		if !s.FreeEndsAt.After(now.Add(week + day)) {
			// The next one would come right after it.
			s.FreeTold = entity.ToldWeek
		}
	case !s.FreeEndsAt.After(now):
		s.Status, s.EndedAt = entity.StatusFreeEnded, now
		s.Canceled, next = afterFree(s, now)
		s.FreeEndsAt, s.FreeTold = time.Time{}, entity.ToldNothing
		return s, nil, next
	case (s.FreeTold == entity.ToldFirst || s.FreeTold == entity.ToldWeek) && !s.FreeEndsAt.After(now.Add(day)):
		says, s.FreeTold = endsSoon, entity.ToldDay
	case s.FreeTold == entity.ToldFirst && !s.FreeEndsAt.After(now.Add(week)):
		says, s.FreeTold = endsSoon, entity.ToldWeek
	case s.FreeTold == entity.ToldNothing:
		s.FreeTold = entity.ToldNobody // without email
	}
	if says == nil && mail && undated(s) {
		says = endsFirst // It names both dates.
	}
	if says != nil && mail {
		// Without email nobody hears of the date, and it stays untold.
		s = dateData(s, now)
	}
	switch s.FreeTold {
	case entity.ToldFirst:
		return s, says, s.FreeEndsAt.Add(-week)
	case entity.ToldWeek:
		return s, says, s.FreeEndsAt.Add(-day)
	}
	return s, says, s.FreeEndsAt
}

// send sends one email, and waits no longer than mailTime for it: the server's
// own sender knows no limit. A server that stops waits a moment, as the email
// is most likely on its way.
func (c *controller) send(ctx context.Context, userID int64, subject, body string) error {
	sent, email := make(chan error, 1), c.Email
	mail, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.mailTime)
	go func() {
		defer cancel()
		sent <- guard("sending an email", func() error { return email(mail, userID, subject, body) })
	}()
	limit := time.NewTimer(c.mailTime)
	defer limit.Stop()
	stopping := ctx.Done()
	for {
		select {
		case err := <-sent:
			return err
		case <-limit.C:
			return errSilent
		case <-stopping:
			stopping = nil
			limit.Reset(c.Grace / 2)
		}
	}
}

// tell sends says of l to every admin of an organization. It is told once
// anybody was: the others are not told twice for one whose address fails.
// ErrNoAddress when there is nobody to send it to. What one of them agreed to is
// for that one: the others get it only if they are no admin any more, or have no
// address. That data is deleted is told to whose account it is first, and to
// nobody while that fails: it must not go because somebody else heard of it.
// claimed is until when the email is this server's to send: one that was frozen
// meanwhile sends nothing, as another has sent it.
func (c *controller) tell(ctx context.Context, organizationID int64, l letter, says email, claimed time.Time, r *round) error {
	admins, err := c.Repository.ListAdmins(ctx, organizationID)
	if err != nil {
		return err
	}
	if l.Organization, err = c.Repository.OrganizationName(ctx, organizationID); err != nil {
		return err
	}
	if err := c.call(ctx, map[int64]*string{organizationID: &l.Organization}); err != nil {
		return err
	}
	if l.Free {
		plan, err := c.Repository.GetPlan(ctx, entity.PlanFree)
		if err != nil {
			return err
		}
		// What it was called before is not kept, only when it was last saved. A
		// server that never named it anew says nothing of names.
		l.Plan, l.Renamed = plan.Name, !l.ToldAt.IsZero() && plan.Name != free.Name && plan.UpdatedAt.After(l.ToldAt)
	}
	account, err := c.Repository.AccountOf(ctx, organizationID)
	if err != nil {
		return err
	}
	_, founder, err := c.Repository.OrganizationOf(ctx, account)
	if err != nil {
		return err
	}
	first := l.UserID
	if !l.DeletesAt.IsZero() {
		first = founder
	}
	if i := slices.Index(admins, first); i > 0 {
		admins[0], admins[i] = admins[i], admins[0]
	}
	l.Origin, l.Billing = c.Origin, c.billingOf(organizationID)
	subject, body := says(l)
	var failed error
	told := 0
	for _, id := range admins {
		if r.silent() {
			failed = errors.Join(failed, errWaits)
			break
		}
		if !c.Now().Add(time.Minute).Before(claimed) {
			failed = errors.Join(failed, errLate)
			break
		}
		err := c.send(ctx, id, subject, body)
		switch {
		case err == nil:
			told++
		case errors.Is(err, entity.ErrNoAddress):
		default:
			if errors.Is(err, errSilent) {
				r.hung++
			}
			failed = errors.Join(failed, err)
		}
		if failed != nil && id == founder && !l.DeletesAt.IsZero() {
			break
		}
		if id == l.UserID && !errors.Is(err, entity.ErrNoAddress) {
			break
		}
		if told > 0 && ctx.Err() != nil {
			break // the server stops: what went is to be kept first
		}
	}
	switch {
	case told == 0 && failed == nil:
		return entity.ErrNoAddress
	case told == 0:
		return fmt.Errorf("no admin could be told: %w", failed)
	case failed != nil:
		zlog.Warn().Err(failed).Int64("organization_id", organizationID).Msg("[stripe] not every admin could be told by email that their plan ends, or ended")
	}
	return nil
}

// fullHour is t, or the next full hour: those who waited together end together.
func fullHour(t time.Time) time.Time { return t.Add(time.Hour - 1).Truncate(time.Hour) }
