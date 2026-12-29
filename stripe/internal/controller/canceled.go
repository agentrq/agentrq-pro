// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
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
	// mostDeleted is of how many organizations the data is deleted in a day, on
	// all servers together: a mistake is then seen before it is one for all.
	mostDeleted = 10
	// clocks is how far the servers' clocks and Stripe's may be apart: a page
	// can still be paid for that long after its time.
	clocks = 10 * time.Minute
	// outage is how long Stripe has not answered before it counts as away, and
	// not as a request that failed. Whoever fails is asked about again after
	// later, by which time a second one that fails is to show it.
	outage = later - clocks
)

// errNotDue is that the data is not to be deleted after all.
var errNotDue = errors.New("not to be deleted any more")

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
		if this := o.ToldOf.Equal(o.EndedAt); !this {
			out.Organizations[i].DeletedAt = time.Time{}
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
	counts, err := c.contents(ctx, organizationID)
	return mapper.ContentsToEntity(counts), err
}

// contents counts what would be deleted of an organization whose subscription
// ended, by the names of the tables; entity.ErrNotFound for any other.
func (c *controller) contents(ctx context.Context, organizationID int64) (map[string]int64, error) {
	row, err := c.Repository.GetByOrganization(ctx, organizationID)
	if errors.Is(err, repository.ErrNotFound) || err == nil && !mapper.SubscriptionToEntity(row).IsCanceled() {
		return nil, entity.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	accounts, err := c.accounts(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	var counts map[string]int64
	for _, account := range accounts {
		of, err := c.Contents(ctx, account)
		if errors.Is(err, addon.ErrNotFound) {
			continue // Deleted just now.
		}
		if err != nil {
			return nil, err
		}
		if counts == nil {
			counts = map[string]int64{}
		}
		for name, n := range of {
			counts[name] += n
		}
	}
	if counts == nil {
		// Deleted just now: its organization goes a little later.
		return nil, entity.ErrNotFound
	}
	return counts, nil
}

// accounts are those whose data goes with the organization's: every one of it,
// the frozen ones too, the founder's last. There are none where the founder's is
// not there, or is root's, which is never emptied.
func (c *controller) accounts(ctx context.Context, organizationID int64) ([]int64, error) {
	founder, err := c.Repository.AccountOf(ctx, organizationID)
	if err != nil || founder == 0 || founder == addon.RootAccountID {
		return nil, err
	}
	return c.Repository.ListAccountsIn(ctx, organizationID)
}

// hasData is whether an organization has anything that somebody made. That a
// person signed in is counted too, and a browser that wants notifications: both
// come from a closed account as well.
func (c *controller) hasData(ctx context.Context, organizationID int64) (bool, error) {
	counts, err := c.contents(ctx, organizationID)
	if errors.Is(err, entity.ErrNotFound) {
		return false, nil
	}
	for name, n := range counts {
		if n > 0 && name != "push_subscriptions" && !strings.HasSuffix(name, "telemetries") {
			return true, err
		}
	}
	return false, err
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
	told, now := []entity.CanceledTold{entity.CanceledUntold, entity.CanceledToldEnd}, c.Now()
	var err error
	if !c.Deletes {
		told = []entity.CanceledTold{entity.CanceledUntold, entity.CanceledToldDate, entity.CanceledWarned}
		// No date outlives the setting, also where no email goes that says so:
		// once it is on again they have the full time. They hear of it a little
		// later: a server that has yet to restart with the setting would write
		// a new date to whoever has none.
		err = c.Repository.SaveCanceledUndated(ctx, now.Add(later))
	}
	// A claim is never further ahead than later, by the clock of the server that
	// made it.
	if err = errors.Join(err, c.Repository.SaveCanceledDue(ctx, mapper.CanceledToldToModel(told...), now, now.Add(later+clocks))); err != nil {
		zlog.Warn().Err(err).Msg("[stripe] whom to tell of a subscription that ended could not be looked up; it is tried again in a day")
	}
}

// seeToCanceled tells the admins of the organizations whose subscription ended.
func (c *controller) seeToCanceled(ctx context.Context) error {
	var this *round
	err := c.seeToDue(ctx, c.Repository.ListCanceledDue, func(row model.Subscription, claimed time.Time, r *round) error {
		this = r
		s := ofThisEnd(mapper.SubscriptionToEntity(row))
		// Whoever set out is not at it any more. Left there, it would hold up
		// all others until this one is deleted.
		s.Canceled.DeletingAt = time.Time{}
		claim := mapper.CanceledToModel(s, claimed, c.Now())
		mine, err := c.Repository.ClaimCanceled(ctx, row, claim)
		if err != nil || !mine {
			return err
		}
		err = c.tellCanceled(ctx, s, claim, r)
		if r.away > 1 {
			return err // the others wait too
		}
		if err != nil {
			zlog.Warn().Err(err).Int64("organization_id", row.OrganizationID).Msg("[stripe] an organization whose subscription ended could not be seen to, so nothing of it is deleted; it is tried again in an hour")
		}
		return nil
	})
	if this != nil && this.waiting > 0 {
		zlog.Info().Int("organizations", this.waiting).Int("most_a_day", mostDeleted).Msg("[stripe] the data of these organizations is to be deleted, and waits: it is one at a time, and no more than that in a day")
	}
	return err
}

// tellCanceled does what is due for s, which this server claimed.
func (c *controller) tellCanceled(ctx context.Context, s entity.Subscription, claim model.Subscription, r *round) error {
	if s.IsCanceled() && !c.readable(s) {
		// Of another account in Stripe, which cannot be asked: they are told
		// nothing, and nothing happens.
		return nil
	}
	t, err := c.terms(ctx, c.Repository, s.OrganizationID)
	if err != nil {
		return err
	}
	now := c.Now()
	if !s.Canceled.DeletedAt.IsZero() && s.Canceled.Told != entity.CanceledDeleted {
		// They could work again since it was deleted.
		has, err := c.hasData(ctx, s.OrganizationID)
		if err != nil {
			return errors.Join(err, c.keepCanceled(ctx, s, now.Add(later), claim))
		}
		if !has && !t.selling {
			// They work, and may have some until there is a plan to choose.
			return c.keepCanceled(ctx, s, now.Add(day), claim)
		}
		if !has {
			s.Canceled.Told = entity.CanceledDeleted
			return c.keepCanceled(ctx, s, time.Time{}, claim)
		}
		s.Canceled.DeletedAt = time.Time{}
	}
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
		// There is data again, as was seen above.
		s.Canceled.DeletedAt = time.Time{}
		is, says, next = stepCanceled(s, now, t)
	}
	if now.Equal(is.Canceled.DueAt) {
		if !c.MailOn() {
			// They could not be told of anything that changed.
			return c.keepCanceled(ctx, s, now.Add(day), claim)
		}
		return c.deleteData(ctx, is, claim, r)
	}
	if says != nil {
		err := c.tell(ctx, s.OrganizationID, letter{EndsAt: s.EndedAt, DeletesAt: is.Canceled.DeletesAt}, says, time.Unix(claim.CanceledNoticeAt, 0), r)
		if errors.Is(err, entity.ErrNoAddress) {
			// Nobody was told, so there is no date.
			return c.keepCanceled(ctx, s, now.Add(day), claim)
		}
		if errors.Is(err, errSilent) {
			// It may have gone all the same: not again each hour.
			return errors.Join(err, c.keepCanceled(ctx, s, now.Add(day), claim))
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

// deleteData deletes the data of s, which is due, for good, if it is its turn
// and Stripe names this very end again. That it is about to is written down
// first, so that no other server begins, and that it did in the transaction
// that empties the last of its accounts, the founder's: a server that is stopped
// in the middle has that one as it was, and begins again with what is left.
// The first account emptied is the point of no return (SaveEmptying).
func (c *controller) deleteData(ctx context.Context, s entity.Subscription, claim model.Subscription, r *round) error {
	accounts, err := c.accounts(ctx, s.OrganizationID)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		return c.keepCanceled(ctx, s, c.Now().Add(day), claim)
	}
	mine, err := c.beginDeletion(ctx, s, claim)
	if err != nil {
		return err
	}
	s.Canceled.DeletingAt = time.Time{}
	// Also for one that waits for its turn.
	is, b, err := c.readCanceled(ctx, s.OrganizationID, r)
	if err != nil {
		// As before the claim, which stands: it is tried again once that is
		// over. Whether they are warned again is for heard to say.
		s.Canceled = mapper.SubscriptionToEntity(claim).Canceled
		return errors.Join(err, c.keepCanceled(ctx, s, time.Unix(claim.CanceledNoticeAt, 0), claim))
	}
	is.Canceled.DeletingAt = time.Time{}
	now := c.Now()
	switch {
	case !is.IsCanceled():
		return c.keepCanceled(ctx, is, time.Time{}, claim)
	case !is.EndedAt.Equal(s.EndedAt):
		// Another end, which is seen to at once by whoever claims it.
		return nil
	case !mine:
		r.waiting++
		is.Canceled.DueAt = s.Canceled.DueAt
		return c.keepCanceled(ctx, is, now.Add(later), claim)
	case b.Status != entity.StatusEnded || b.ID != is.SubscriptionID || !b.EndedAt.Equal(s.EndedAt) || b.OthersOpen:
		// Also when Stripe knows of none any more, or of another one that may
		// yet be paid, such as one made there by hand.
		zlog.Warn().Int64("organization_id", s.OrganizationID).Msg("[stripe] Stripe does not say clearly that the subscription of this organization is over, so its data is not deleted; it is asked again in an hour")
		return c.keepCanceled(ctx, is, now.Add(later), claim)
	case !is.PayableUntil.Add(clocks).Before(now):
		// Somebody may be paying.
		return c.keepCanceled(ctx, is, is.PayableUntil.Add(clocks+time.Minute), claim)
	}
	done, at := is, now
	done.Canceled = entity.Canceled{EndedAt: is.EndedAt, Told: entity.CanceledDeleted, DeletedAt: at}
	last := len(accounts) - 1
	for i, account := range accounts {
		err = c.Empty(ctx, account, func(ctx context.Context, r repository.Repository) error {
			// Asking Stripe took a while. Nothing is held for it: this can take
			// long, and whoever buys a plan would wait.
			if t, err := c.terms(ctx, r, s.OrganizationID); err != nil || !t.deletes || !t.selling {
				return cmp.Or(err, errNotDue)
			}
			var due bool
			var err error
			if i < last {
				due, err = r.SaveEmptying(ctx, claim, is.Readings, at)
			} else {
				due, err = r.SaveDeleted(ctx, mapper.CanceledToModel(done, time.Time{}, at), claim, is.Readings)
			}
			if err == nil && !due {
				err = errNotDue
			}
			return err
		})
		if i < last && errors.Is(err, addon.ErrNotFound) {
			continue // Deleted meanwhile.
		}
		if err != nil {
			break
		}
	}
	switch {
	case errors.Is(err, errNotDue), errors.Is(err, addon.ErrNotFound):
		// Read or paid just now, or the account was deleted.
		return c.keepCanceled(ctx, is, now.Add(later), claim)
	case err != nil:
		return errors.Join(err, c.keepCanceled(ctx, is, now.Add(later), claim))
	}
	audit.SuccessFromContext(ctx, AuditDelete).Int64("organization_id", s.OrganizationID).Int64("account_id", accounts[last]).Int("accounts", len(accounts)).Time("ended_at", s.EndedAt).Msg("the data of an organization whose subscription is over was deleted")
	return nil
}

// beginDeletion writes down that this server is about to delete the data of s,
// and is false if another one is at it, or enough was deleted today.
func (c *controller) beginDeletion(ctx context.Context, s entity.Subscription, claim model.Subscription) (mine bool, _ error) {
	err := c.Repository.Transaction(ctx, func(r repository.Repository) error {
		mine = false
		if err := r.HoldDeletions(ctx, entity.PlanFree); err != nil {
			return err
		}
		now := c.Now()
		n, err := r.CountDeletions(ctx, s.OrganizationID, now.Add(-day), now)
		if err != nil || n.Running > 0 || n.Done >= mostDeleted {
			return err
		}
		mine, s.Canceled.DeletingAt = true, now
		return r.SaveCanceled(ctx, mapper.CanceledToModel(s, time.Unix(claim.CanceledNoticeAt, 0), now), claim)
	})
	return mine && err == nil, err
}

// heard writes down whether Stripe answered, with err. Once it has not for
// longer than outage, whoever's data was to be deleted meanwhile is warned again:
// they could not subscribe to keep it. So are they with the answer that ends it,
// as a date may have come after the last request that failed. One that fails
// says nothing yet, and one that this server broke off itself, as it stops,
// nothing at all.
func (c *controller) heard(ctx context.Context, err error) error {
	answers, now := !errors.Is(err, service.ErrAway), c.Now()
	if !answers {
		if ctx.Err() != nil {
			return nil
		}
		// Long after the one before, nobody knows what was in between.
		if err := c.Repository.SaveAway(ctx, entity.PlanFree, now, now.Add(-2*later)); err != nil {
			return err
		}
	}
	away, err := c.Repository.GetAway(ctx, entity.PlanFree)
	if err != nil || away.AwaySince == 0 {
		return err
	}
	return c.Repository.Transaction(ctx, func(r repository.Repository) error {
		if time.Duration(away.AwayAt-away.AwaySince)*time.Second >= outage {
			if err := r.SaveCanceledMissed(ctx, now, true); err != nil {
				return err
			}
		}
		if !answers {
			return nil
		}
		return r.SaveAnswered(ctx, entity.PlanFree)
	})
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
func (c *controller) terms(ctx context.Context, r repository.Repository, organizationID int64) (terms, error) {
	admins, err := r.ListAdmins(ctx, organizationID)
	if err != nil {
		return terms{}, err
	}
	plans, err := r.ListPlans(ctx)
	never := slices.Contains(admins, addon.RootAccountID)
	return terms{deletes: c.Deletes && !never, never: never, selling: c.selling(plans)}, err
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
	if is.Told == entity.CanceledDeleted {
		return s, nil, time.Time{}
	}
	if !t.deletes {
		return stepKept(s, now, t)
	}
	dated := !is.DeletesAt.IsZero() && (is.Told == entity.CanceledToldDate || is.Told == entity.CanceledWarned)
	is.WouldDeleteAt, is.ConfirmedAt, is.WouldWarn = time.Time{}, time.Time{}, false
	switch warns := is.DeletesAt.Add(-warningDue); {
	case !t.selling && (!dated || !now.Before(warns)):
		return s, nil, now.Add(day)
	case !dated:
		is.DueAt = time.Time{}
		says, is.Told, is.DeletesAt = ended, entity.CanceledToldDate, fullHour(now.Add(keeps))
		return s, says, is.DeletesAt.Add(-warningDue)
	case is.Told == entity.CanceledToldDate && now.Before(warns):
		return s, nil, warns
	case is.Told == entity.CanceledToldDate, is.EmptiedAt.IsZero() && !now.Before(is.DeletesAt.Add(day)) && !now.Before(is.DueAt.Add(day)):
		// Also when nobody saw to it for a day since its date: the add-on may
		// have been off for long, and they do not think of it any more. One
		// that waits for its turn is seen each hour. Not once an account is
		// emptied: it would say that all is still there.
		says, is.Told, is.DueAt = deletesSoon, entity.CanceledWarned, time.Time{}
		if least := now.Add(warnsAhead); is.DeletesAt.Before(least) {
			is.DeletesAt = fullHour(least)
		}
	case !now.Before(is.DeletesAt):
		is.DueAt = now
	}
	return s, says, is.DeletesAt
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
	is.Told, is.DeletesAt, is.DueAt, is.DeletingAt = entity.CanceledToldEnd, time.Time{}, time.Time{}, time.Time{}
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
