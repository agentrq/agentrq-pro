// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package controller keeps what the organizations bought as Stripe has it.
package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/addon"
)

const (
	// nightly is how long a reading stands before Stripe is asked again,
	// and later when after one that failed.
	nightly, later = 24 * time.Hour, time.Hour
	// soon is when it is asked again while a payment is waited for.
	soon = 5 * time.Minute
	// tries is how often a reading that another one overtook is done again.
	tries = 3
)

type (
	// Params are what New makes a Controller from.
	Params struct {
		Repository repository.Repository
		Service    service.Service
		Now        func() time.Time
		// NewID is an id for a product in Stripe that nobody else has.
		NewID func() string
		// Origin is the web app's address, where Stripe's pages lead back to.
		Origin string
		// Allowed is what a plan allows of each kind of limit, by its key: -1
		// for all there are, and nothing at all while nothing is limited.
		// ActiveAgents is how many agents of a person's run or start, -1 where
		// nothing counts them.
		Allowed      func(ctx context.Context, plan int16) (map[string]int64, error)
		ActiveAgents func(ctx context.Context, userID int64) (int64, error)
		// Email writes to an account, and does nothing for one without an
		// address. MailOn is whether the server sends email. UserByEmail is
		// the account with an address, ErrNobody for none.
		Email       func(ctx context.Context, userID int64, subject, body string) error
		MailOn      func() bool
		UserByEmail func(ctx context.Context, email string) (int64, error)
		// Emails are the addresses of accounts, without those that have none.
		Emails func(ctx context.Context, ids []int64) (map[int64]string, error)
		// Names are what their people are called, and Called is what an
		// organization of that name is called, whose account is of owner.
		Names  func(ctx context.Context, ids []int64) (map[int64]string, error)
		Called func(name, owner string) string
		// Managed is whether Stripe is the seller, with Managed Payments.
		Managed bool
		// PromotionCodes has Stripe's page take a code, and Count counts those
		// pages for the telemetry.
		PromotionCodes bool
		Count          func(context.Context, addon.Count)
		// Support is the email address that whoever wants their money back is to
		// write to; "" for none.
		Support string
		// Terms are what whoever subscribes has to accept.
		Terms entity.Terms
		// Deletes is whether the data of an organization is deleted some time
		// after its subscription ended. Its admins are told a date only then.
		Deletes bool
		// Contents counts what an account has that would be deleted, by the
		// names of the tables, and "files".
		Contents func(ctx context.Context, accountID int64) (map[string]int64, error)
		// Empty deletes the data of an account, for good, in one transaction
		// that begins with still: after an error of it nothing is deleted.
		// addon.ErrNotFound for an account that is not there any more.
		Empty func(ctx context.Context, accountID int64, still func(context.Context, repository.Repository) error) error
		// Every is how often a server looks for readings that are due, and
		// Pause how long it waits after each, so Stripe's limit of requests
		// is left to people.
		Every, Pause time.Duration
		// Inviting is whether people can be invited. While they cannot, open
		// invitations hold no seats: nobody can take them back either.
		Inviting bool
		// ClosedChanged has every server read ClosedAccounts at once.
		ClosedChanged func(ctx context.Context) error
		// Deleted says that an account was deleted just now, and may be nil.
		Deleted <-chan struct{}
		// Grace is how long a server that stops waits for a reading.
		Grace time.Duration
	}

	// Controller keeps what the organizations bought as Stripe has it.
	Controller interface {
		// LimitedPlans are the plans that limits can be set for.
		LimitedPlans(ctx context.Context) ([]limit.NamedPlan, error)
		// Webhook reads the subscription anew that a webhook tells of. The
		// webhook's own words are not used: they come late, twice and in any
		// order. ErrForged for one that Stripe did not sign; after any other
		// error, Stripe is to send it again.
		Webhook(ctx context.Context, w entity.Webhook) error
		// Refresh reads an organization's subscription from Stripe and saves
		// it. Without a clear answer nothing changes, and the error says so.
		Refresh(ctx context.Context, organizationID int64) (entity.Subscription, error)
		// Billing is what an organization has and can buy, for an admin of it,
		// and RefreshBilling the same once Stripe was asked: whoever comes
		// back from Stripe waits for no webhook.
		Billing(ctx context.Context, who entity.Buyer) (entity.Billing, error)
		RefreshBilling(ctx context.Context, who entity.Buyer) (entity.Billing, error)
		// Checkout is the address of Stripe's page to subscribe on, and
		// Portal the one to manage the subscription: how it is paid, its
		// invoices and cancelling.
		Checkout(ctx context.Context, who entity.Buyer, o entity.Order) (string, error)
		Portal(ctx context.Context, who entity.Buyer) (string, error)
		// Quote is what a change of the subscription costs, and Change makes it
		// at that price. payURL is Stripe's page for a payment that did not go
		// through: the change is made once it is paid there. TakeBack has a
		// change that waits not be made.
		Quote(ctx context.Context, who entity.Buyer, ch entity.Change) (entity.Quote, error)
		Change(ctx context.Context, who entity.Buyer, ch entity.Change, q entity.Quote) (payURL string, _ error)
		TakeBack(ctx context.Context, who entity.Buyer, shown entity.Waiting) error
		// NextPayment is what is paid at PaidUntil; 0 for nothing.
		NextPayment(ctx context.Context, who entity.Buyer) (entity.Payment, error)
		// Founded are the subscriptions of the organizations that a person
		// founded, by what was last read from Stripe: each ends at once when its
		// organization or their account is deleted. CancelFounded has one end
		// once the time paid for is over instead, and is when that is. shown is
		// the end that they saw: ErrOtherDate if it is another by now. One that
		// is cancelled already stays so.
		Founded(ctx context.Context, who entity.Buyer) ([]entity.Founded, error)
		CancelFounded(ctx context.Context, who entity.Buyer, organizationID int64, shown time.Time) (until time.Time, _ error)
		// ClosedAccounts are the accounts that cannot work until their
		// organization has a plan, by what was last read from Stripe: Stripe
		// itself is not asked, so that its silence closes nobody.
		ClosedAccounts(ctx context.Context) ([]int64, error)
		// ListClosed are the same, for whoever is not the server: what it was
		// told last stays as it is.
		ListClosed(ctx context.Context) ([]int64, error)
		// ReadClosed has the servers read them now, after one more or one less.
		// They do so by themselves too, a little later.
		ReadClosed(ctx context.Context)
		// Undecided is how many organizations no admin has decided on: they
		// were there before the add-on was turned on. reopened of them had no
		// plan, and worked while it was off.
		Undecided(ctx context.Context) (all, reopened int64, err error)
		// Decide gives each of those the Free plan, or no plan, and is how
		// many. It is all of them or, with an error, none.
		Decide(ctx context.Context, d entity.Decision) (int, error)
		// FreePlan is who has the Free plan, and when it ends. FindFree are the
		// organizations on it that the person with an email address is an
		// admin of; ErrNobody for no such person. EndFree has it end, or go on
		// after all, and is for how many organizations. Their admins are told
		// by email, at once and 7 days and 1 day before.
		FreePlan(ctx context.Context) (entity.FreePlan, error)
		// With a date for that, the data of whoever has no plan by then is
		// deleted: only where the emails named the date.
		FindFree(ctx context.Context, email string) ([]entity.FreeOrganization, error)
		EndFree(ctx context.Context, e entity.EndFree) (int64, error)
		// FreeOrganizations are those that have the Free plan or had it, those
		// whose data is deleted first, up to most, 0 for a hundred. DeleteFree sets the date for
		// the data of those whose plan has ended, or takes it back, and is for how
		// many. KeepFree exempts one from it all, and is whether that is new.
		FreeOrganizations(ctx context.Context, most int) (entity.FreeOrganizations, error)
		DeleteFree(ctx context.Context, d entity.DeleteFree) (int64, error)
		KeepFree(ctx context.Context, k entity.KeepFree) (bool, error)
		// Canceled is whose subscription ended, and when their data is deleted.
		// Their admins are told by email, at once and 3 days before that.
		Canceled(ctx context.Context) (entity.CanceledPlan, error)
		// CanceledContents counts what would be deleted of one of them now, and
		// deletes nothing. ErrNotFound for one that is not among them, and for
		// root's, of which nothing ever is.
		CanceledContents(ctx context.Context, organizationID int64) (entity.Contents, error)
		// Plans are those that are not deleted, in their order, without Free
		// once nobody has it or can get it.
		Plans(ctx context.Context) (entity.Plans, error)
		// CreatePlan adds a draft, which is not in Stripe. SavePlan changes a
		// plan, and has Stripe make the product and the prices of one on sale:
		// a new price is for new customers, who bought keeps theirs.
		// Where Stripe does not do its part, nothing is saved. DeletePlan
		// deletes one that no organization has or had last, as it was at
		// revision: ErrChanged for one saved since. WrongError says
		// which field cannot be saved so.
		CreatePlan(ctx context.Context, p entity.Plan) error
		SavePlan(ctx context.Context, p entity.Plan) error
		DeletePlan(ctx context.Context, id int16, revision int64) error
		// Start makes the first plans where there are none yet. Then, until ctx
		// ends, it reads every subscription once a day, ends what the
		// organizations that are gone bought, and the Free plans at their date. Stop waits for the step in
		// progress.
		Start(ctx context.Context) error
		Stop(ctx context.Context) error
	}

	controller struct {
		Params
		done chan struct{}
		// notices says that somebody may be to be told of an end.
		notices chan struct{}
		// mailTime is how long one email can take.
		mailTime time.Duration
		// tried is the last organization that endGone could not end: it goes
		// on after it.
		tried int64
		// dropped is whether dropDates is done.
		dropped bool
		// said are the closed accounts that this server was told last.
		said atomic.Pointer[[]int64]
	}
)

// New is a Controller on p.
func New(p Params) Controller {
	// In UTC, as SQLite compares the text of times.
	local := p.Now
	p.Now = func() time.Time { return local().UTC() }
	return &controller{Params: p, mailTime: time.Minute, done: make(chan struct{}), notices: make(chan struct{}, 1)}
}

func (c *controller) Webhook(ctx context.Context, w entity.Webhook) error {
	customer, err := c.Service.Customer(w.Body, w.Signature)
	if err != nil {
		return entity.ErrForged
	}
	if customer == "" {
		return nil
	}
	row, err := c.Repository.GetByCustomer(ctx, customer)
	if errors.Is(err, repository.ErrNotFound) {
		// Somebody else's in the same Stripe account.
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = c.Refresh(ctx, row.OrganizationID); unclear(err) {
		// Sent again it would be no clearer, and Stripe turns off an address
		// that keeps failing, for everybody. The daily reading goes on.
		zlog.Warn().Err(err).Int64("organization_id", row.OrganizationID).Msg("[stripe] a webhook told of a subscription that is not clear; the last known state stands")
		return nil
	}
	return err
}

// unclear is whether err is about the one that Stripe was asked about, and says
// nothing of the others.
func unclear(err error) bool {
	return errors.Is(err, entity.ErrNoAnswer) && !errors.Is(err, service.ErrAway)
}

func (c *controller) Refresh(ctx context.Context, organizationID int64) (entity.Subscription, error) {
	s, _, err := c.refresh(ctx, organizationID, checkout{})
	return s, err
}

// checkout is a page of Stripe's for a plan, which can be paid until a time.
type checkout struct {
	planID int16
	seats  int64
	until  time.Time
	// userID is who has the trial if it is paid; 0 for a page with none.
	userID int64
	// seen is the order that was written down when it was begun: its page is
	// over by now. Another one is of somebody who orders at the same time.
	seen order
	// refused is that nobody got the address of the page: it is forgotten.
	refused bool
}

// order is what is written down of a checkout; zero for none.
type order struct {
	planID       int16
	seats, until int64
}

func orderOf(s entity.Subscription) order {
	if s.CheckoutPlanID == entity.PlanNone {
		return order{}
	}
	return order{s.CheckoutPlanID, s.CheckoutSeats, s.PayableUntil.Unix()}
}

// theirs is whether o was written down by somebody else since made was begun.
func (made checkout) theirs(o order) bool {
	return o != (order{}) && o != made.seen && o != (order{made.planID, made.seats, made.until.Unix()})
}

// refresh is Refresh, after made was made, or, with none, as any other time. It
// is also the subscription in Stripe that counts, if there is one.
func (c *controller) refresh(ctx context.Context, organizationID int64, made checkout) (entity.Subscription, entity.Bought, error) {
	for range tries {
		row, err := c.Repository.GetByOrganization(ctx, organizationID)
		if errors.Is(err, repository.ErrNotFound) {
			return entity.Subscription{}, entity.Bought{}, entity.ErrNotFound
		}
		if err != nil {
			return entity.Subscription{}, entity.Bought{}, err
		}
		was := mapper.SubscriptionToEntity(row)
		stored := was
		if !c.readable(was) {
			return was, entity.Bought{}, nil
		}
		theirs := made.theirs(orderOf(was))
		if made.planID != entity.PlanNone && !made.refused && theirs {
			return was, entity.Bought{}, entity.ErrBusy
		}
		asked := c.Now()
		subs, err := c.Service.Subscriptions(ctx, was.CustomerID)
		heard := c.heard(ctx, err)
		if err != nil {
			err = fmt.Errorf("%w: %w", entity.ErrNoAnswer, err)
		}
		if err = errors.Join(err, heard); err != nil {
			return was, entity.Bought{}, err
		}
		bought := mapper.BoughtToEntity(subs)
		prices, err := c.Repository.ListPrices(ctx, append(priceIDs(bought), was.PriceID, was.AgentPriceID))
		if err != nil {
			return was, entity.Bought{}, err
		}
		if made.planID != entity.PlanNone && !made.refused {
			was.CheckoutPlanID, was.CheckoutSeats, was.PayableUntil, was.CheckoutUserID = made.planID, made.seats, made.until, made.userID
		}
		now := c.Now()
		known := mapper.PricesToEntity(prices)
		before := known[was.PriceID].Period
		is, b, err := apply(was, bought, known, now)
		if err != nil {
			return was, entity.Bought{}, err
		}
		if asked.After(is.PayableUntil) || made.refused && !theirs {
			// One whose first payment did not go through can still be paid, on a
			// page of its own.
			is.CheckoutPlanID, is.CheckoutSeats = is.Unfinished.PlanID, is.Unfinished.Seats
			if is.CheckoutPlanID == entity.PlanNone {
				is.CheckoutUserID = 0
			}
		}
		var ordered, claim int64
		if made.planID != entity.PlanNone && !made.refused {
			claim = made.userID
			if is.CanSubscribe() {
				ordered = made.seats
			}
		}
		userID := began(stored, is)
		if userID != 0 && is.Status == entity.StatusTrial {
			// Two got through: the first page's payment was not heard of while
			// it could have been. Nothing is paid in a trial, so the second is
			// cancelled, and read as never bought.
			had, err := c.Repository.HasTrial(ctx, userID)
			if err != nil {
				return was, entity.Bought{}, err
			}
			if had {
				// Unless it is this one, stored by another reading since this
				// one began: it is read again.
				latest, err := c.Repository.GetByOrganization(ctx, organizationID)
				if err != nil {
					return was, entity.Bought{}, err
				}
				if latest.Readings != row.Readings {
					continue
				}
				if err := c.Service.Refuse(ctx, is.SubscriptionID); err != nil {
					return was, entity.Bought{}, noAnswer(err)
				}
				zlog.Warn().Int64("organization_id", organizationID).Msg("[stripe] a second free trial of one person was cancelled; nothing was paid, and the organization can subscribe without one")
				continue
			}
		}
		saved, err := c.saveReading(ctx, is, userID, claim, !stored.EndsAt.IsZero() && is.EndsAt.IsZero(), ordered, now)
		if err != nil {
			return was, entity.Bought{}, err
		}
		if saved {
			if is.UnknownPrice {
				zlog.Warn().Int64("organization_id", organizationID).Msg("[stripe] a subscription is at a price that was not made here; the last known state stands")
			}
			if is.Status != was.Status {
				zlog.Info().Int64("organization_id", organizationID).Uint8("from", uint8(was.Status)).Uint8("to", uint8(is.Status)).Msg("[stripe] a subscription changed")
			}
			if stops(was) && !stops(is) {
				c.ReadClosed(ctx)
			}
			if is.IsCanceled() && !is.EndedAt.Equal(was.EndedAt) || !is.BeganAt.Equal(was.BeganAt) || !is.RenewedAt.Equal(was.RenewedAt) {
				// Somebody is to be told today.
				c.look()
			}
			c.warnOfUntold(ctx, was, is, before)
			if anotherPrice(was, is, known) {
				zlog.Warn().Int64("organization_id", organizationID).Str("from", was.PriceID).Str("to", is.PriceID).Str("agents_from", was.AgentPriceID).Str("agents_to", is.AgentPriceID).Msg("[stripe] the price of a subscription was changed in Stripe: who pays is told 30 days before a new price, as the page to subscribe promises, and nobody but you can tell them")
			}
			is.Readings++
			return is, b, nil
		}
		// Another reading was saved since: this answer may be the older one.
	}
	return entity.Subscription{}, entity.Bought{}, entity.ErrBusy
}

// began is who has the trial that is new with is, a reading of stored: who made
// the page that was paid; 0 for nobody.
func began(stored, is entity.Subscription) int64 {
	if stored.TrialUsed || !is.TrialUsed {
		return 0
	}
	return stored.CheckoutUserID
}

// saveReading stores s, read at now, and that the trial was userID's, unless
// that is 0. claim is who a page just made has a trial for, 0 for none: it is
// ErrAmount, with nothing stored, when their trial was taken meanwhile. resumed is that it was cancelled and is not any more: whoever
// cancels again is told again. It is false, and nothing is stored, if another
// was saved since. ordered are the seats of an order made just now, 0 for none:
// with more people than that it is ErrAmount, and nothing is stored.
func (c *controller) saveReading(ctx context.Context, s entity.Subscription, userID, claim int64, resumed bool, ordered int64, now time.Time) (saved bool, _ error) {
	if s.TrialUsed {
		// There is no other for them: nobody has to be named any more.
		s.CheckoutUserID = 0
	}
	row := mapper.ReadingToModel(s, nextReading(s, now))
	// They go on with a subscription that was made in Stripe by hand. Once that
	// is over the end before it counts again, and nothing told of it may.
	goesOn := (s.Status == entity.StatusEnded || s.Status == entity.StatusFreeEnded) && s.UnknownPrice && !s.Canceled.EndedAt.IsZero()
	if userID == 0 && claim == 0 && !resumed && !goesOn && ordered == 0 {
		return c.Repository.SaveReading(ctx, row)
	}
	err := c.Repository.Transaction(ctx, func(r repository.Repository) (err error) {
		// First, so that of two who take the person's trial one waits, and
		// finds it taken.
		if person := cmp.Or(claim, userID); person != 0 {
			if err := r.HoldPerson(ctx, person); err != nil {
				return err
			}
		}
		if userID != 0 && s.Status == entity.StatusTrial {
			// Stored since it was asked: it is read again, and refused.
			if had, err := r.HasTrial(ctx, userID); err != nil || had {
				return err
			}
		}
		if saved, err = r.SaveReading(ctx, row); err != nil || !saved {
			return err
		}
		if claim != 0 {
			if taken, err := trialTaken(ctx, r, claim, s.OrganizationID, now); err != nil || taken {
				return cmp.Or(err, error(entity.ErrAmount))
			}
		}
		if ordered > 0 {
			// Whoever joined is in by now, and nobody else before this is over.
			if people, _, err := r.CountPlaces(ctx, s.OrganizationID); err != nil || people > ordered {
				return cmp.Or(err, error(entity.ErrAmount))
			}
		}
		if resumed {
			err = r.DeleteNoticesOf(ctx, s.OrganizationID, model.NoticeCanceled)
		}
		if goesOn {
			err = errors.Join(err, r.ForgetCanceled(ctx, s.OrganizationID, now))
		}
		if err != nil || userID == 0 {
			return err
		}
		return r.CreateTrial(ctx, mapper.TrialToModel(userID, now))
	})
	return saved && err == nil, err
}

// readable is whether Stripe can be asked about s: it has a customer, of the
// Stripe account that is asked now, and this release knows its status. A later
// release's row is left to that release.
func (c *controller) readable(s entity.Subscription) bool {
	return s.CustomerID != "" && s.StripeAccount == c.Service.Account() && s.Status != entity.StatusUnknown
}

func (c *controller) Start(ctx context.Context) error {
	if err := c.firstPlans(ctx); err != nil {
		return err
	}
	if err := c.reopen(ctx); err != nil {
		return err
	}
	if n, _, err := c.Undecided(ctx); err != nil {
		zlog.Warn().Err(err).Msg("[stripe] the organizations that no admin has decided on could not be counted")
	} else if n > 0 {
		zlog.Warn().Int64("organizations", n).Msg("[stripe] no admin has decided on these organizations yet: they stay open until one does, on the Plans page")
	}
	if c.Support == "" && !c.Managed {
		zlog.Warn().Msg("[stripe] supportEmail is not set, so buyers in the United Kingdom are not told an address to write to when they want their money back")
	}
	if err := c.warnOfMissing(ctx); err != nil {
		zlog.Warn().Err(err).Msg("[stripe] whether the plans on sale can be bought is not known")
	}
	if n, err := c.Repository.CountOfOtherAccounts(ctx, c.Service.Account()); err != nil {
		zlog.Warn().Err(err).Msg("[stripe] the organizations of another Stripe account could not be counted")
	} else if n > 0 {
		zlog.Warn().Int64("organizations", n).Msg("[stripe] these organizations subscribed in another Stripe account, or in a sandbox: they cannot be read with this key, and keep the last known state")
	}
	go func() {
		defer close(c.done)
		var both sync.WaitGroup
		both.Go(func() { c.runNotices(ctx) })
		both.Go(func() { c.rename(ctx) })
		c.run(ctx)
		both.Wait()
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

func (c *controller) run(ctx context.Context) {
	t := time.NewTicker(c.Every)
	defer t.Stop()
	for {
		c.keepUp(ctx)
		if !c.rest(ctx, t.C) {
			return
		}
	}
}

// keepUp is one round of run.
func (c *controller) keepUp(ctx context.Context) {
	end, ok := addon.Round(ctx)
	if !ok {
		return
	}
	defer end()
	c.endAll(ctx)
	c.dropRecords(ctx)
	if err := c.readDue(ctx); err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[stripe] keeping up with Stripe failed; everybody goes on with the last known state, and it is tried again")
	}
}

// recordYears is how many years after its subscription ended the record of an
// organization that is gone is deleted: as long as tax law generally asks for
// it. Whoever changes it changes the README and the terms too.
const recordYears = 7

// dropRecords deletes the records that nobody has to keep any more, and with the
// last of an organization what its people agreed to.
func (c *controller) dropRecords(ctx context.Context) {
	n, err := c.Repository.DeleteRecords(ctx, c.Now().AddDate(-recordYears, 0, 0))
	if err == nil {
		err = errors.Join(c.Repository.DeleteConsents(ctx), c.Repository.DeleteNotices(ctx))
	}
	switch {
	case err != nil && ctx.Err() == nil:
		zlog.Warn().Err(err).Msg("[stripe] the records whose time is over could not be deleted; it is tried again")
	case n > 0:
		zlog.Info().Int64("records", n).Int("years", recordYears).Msg("[stripe] the years that the records of deleted organizations are kept are over: they were deleted")
	}
}

func (c *controller) endAll(ctx context.Context) {
	if err := c.endGone(ctx); err != nil && ctx.Err() == nil {
		zlog.Warn().Err(err).Msg("[stripe] what deleted accounts bought could not be cancelled yet; it is tried again")
	}
}

// rest waits for tick, and is false once ctx ends. What a deleted account
// bought is ended meanwhile, at once.
func (c *controller) rest(ctx context.Context, tick <-chan time.Time) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-tick:
			return true
		case <-c.Deleted:
			inRound(ctx, func() { c.endAll(ctx) })
		}
	}
}

// nextReading is when Stripe is asked again after a reading at the time at: a
// day later, or right after what changes by itself: a payment, which some are told
// of on that day, an end, a planned change, a checkout that can no longer be paid, for who pays there and does not come
// back, and a change being made, for one that cannot be read when it is. While a
// change waits for its payment, or what was to come is late, it is asked soon.
func nextReading(s entity.Subscription, at time.Time) time.Time {
	next := at.Add(nightly)
	paid := time.Time{}
	if runs(s.Status) && !s.UnknownPrice && s.PaidUntil.After(at.Add(-day)) {
		paid = s.PaidUntil // of a price not made here it is not known any more
	}
	if s.PendingUntil.After(at) || cameSince(s, at) || !paid.IsZero() && !paid.After(at) {
		next = at.Add(soon)
	}
	for _, comes := range []time.Time{paid, s.Next.From, s.EndsAt, s.PayableUntil, s.ChangingUntil} {
		if after := comes.Add(time.Minute); after.After(at) && after.Before(next) {
			next = after
		}
	}
	return next
}

func wait(ctx context.Context, c <-chan time.Time) bool {
	select {
	case <-ctx.Done():
		return false
	case <-c:
		return true
	}
}

// readDue reads the subscriptions that nobody read for a day. One that Stripe
// says nothing clear of waits for an hour and holds up no other, however many
// there are; once two in a row fail as Stripe is away, the others wait too.
func (c *controller) readDue(ctx context.Context) error {
	failed, start := 0, c.Now()
	for {
		// Each time, as a round can take long.
		if err := c.seen(ctx); err != nil && ctx.Err() == nil {
			zlog.Warn().Err(err).Msg("[stripe] that the add-on runs could not be written down; it is tried again")
		}
		// Those that are due again by then are of the next round: this one ends.
		rows, err := c.Repository.ListDue(ctx, c.Service.Account(), start, page)
		if err != nil || len(rows) == 0 {
			return err
		}
		for _, row := range rows {
			// A round can take long, and a deleted account must not be charged
			// meanwhile.
			select {
			case <-c.Deleted:
				c.endAll(ctx)
			default:
			}
			// The server that moves it is the one that reads it.
			mine, err := c.Repository.SaveNextSync(ctx, row, c.Now().Add(later))
			if err != nil {
				return err
			}
			if !mine {
				continue
			}
			err = guard("reading a subscription", func() error {
				_, err := c.Refresh(ctx, row.OrganizationID)
				return err
			})
			if err == nil || unclear(err) || errors.Is(err, errPanicked) {
				failed = 0
			} else if failed++; failed > 1 {
				return err
			}
			if err != nil {
				zlog.Warn().Err(err).Int64("organization_id", row.OrganizationID).Msg("[stripe] a subscription could not be read; the last known state stands, and it is tried again")
			}
			if !wait(ctx, time.After(c.Pause)) {
				return ctx.Err()
			}
		}
	}
}
