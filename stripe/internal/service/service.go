// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package service asks Stripe. Its types are its own: nobody else sees
// Stripe's.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/stripe/stripe-go/v87"
)

const (
	// patience is how long one request to Stripe may take, and retries how
	// often it is sent again.
	patience, retries = 10 * time.Second, 2
	// page is how many subscriptions are read at once. A customer with more
	// than most is no clear answer.
	page, most = 100, 1000
)

type (
	// Params are what New makes a Service from.
	Params struct {
		// Account is the id of the account that Key is of.
		Account string
		// Key is the secret key, and WebhookSecret what webhooks are signed
		// with. Neither is ever part of an error.
		Key, WebhookSecret string
		// AllowLive allows a live key.
		AllowLive bool
		// URL is another address than Stripe's, for a test.
		URL string
	}

	// Service asks Stripe.
	Service interface {
		// Account names the account that is asked, and whether it is live: a
		// customer or a price of one is not known to another.
		Account() string
		// Subscriptions are the customer's, the newest first, also those that
		// ended. ErrNoAnswer when Stripe did not say, and ErrAway when it
		// could not be asked at all.
		Subscriptions(ctx context.Context, customerID string) ([]Subscription, error)
		// Owes is whether any invoice of the customer is still open, also one
		// of a subscription that is over. Its errors are Subscriptions'.
		Owes(ctx context.Context, customerID string) (bool, error)
		// Customer is whose event a webhook tells of, once its signature is
		// checked; "" for one that is about no customer. ErrForged for one
		// that Stripe did not sign, or that is not of this key's mode.
		Customer(body []byte, signature string) (string, error)
		// SaveProduct has Stripe hold p, new or as it is now, and can be done
		// again. ArchiveProduct has nobody buy it any more.
		SaveProduct(ctx context.Context, p Product) error
		// RenameProduct changes what Stripe calls a product and what it counts,
		// and nothing else; one that is not there is left so.
		RenameProduct(ctx context.Context, id, name, unit string) error
		ArchiveProduct(ctx context.Context, id string) error
		// Price is Stripe's id of p. It is made if it is not there; the same p
		// is the same price, however often and whenever it is asked for.
		Price(ctx context.Context, p Price) (string, error)
		// CreateCustomer makes one, and is Stripe's id of it.
		CreateCustomer(ctx context.Context, c Customer) (string, error)
		// SaveCustomerEmail has Stripe write to email, to nobody with "". It
		// is ErrGone for a customer that was deleted in Stripe.
		SaveCustomerEmail(ctx context.Context, id, email string) error
		// CreateCheckout makes a page of Stripe's to subscribe on. It is
		// ErrGone for a customer that was deleted in Stripe, as Portal is.
		CreateCheckout(ctx context.Context, c Checkout) (CheckoutPage, error)
		// EndCheckouts has nobody pay on the customer's pages any more that
		// were made before the page before, or on any with "". One that is
		// paid already is in Subscriptions from then on. It is ErrReplaced if
		// before is not the newest, or cannot be paid any more itself.
		EndCheckouts(ctx context.Context, customerID, before string) error
		// Due is what a change costs now: not to be
		// asked in a trial, where Stripe names the first payment. Recurring is
		// what the subscription costs from then on for each period, whatever
		// credit the customer has.
		Due(ctx context.Context, c Change) (Amount, error)
		Recurring(ctx context.Context, c Change) (Amount, error)
		// ChangeNow makes a change and has it paid at once. Where the payment
		// does not go through, nothing changes, and payURL is Stripe's page to
		// pay or confirm it on, which makes the change after all.
		ChangeNow(ctx context.Context, c Change) (payURL string, _ error)
		// ChangeLater makes a change once the paid period is over, for a
		// subscription without a schedule. It is ErrMoved if that is not at
		// c.From, and ErrEnds if the subscription ends then. TakeBack has the changes to come not
		// be made, and Drop the one, or the subscription, that waits for the payment of
		// an invoice: it does nothing to one that is paid.
		ChangeLater(ctx context.Context, c Change, yearly bool) error
		TakeBack(ctx context.Context, scheduleID string) error
		Drop(ctx context.Context, invoiceID string) error
		// CheckoutOf is the page that a subscription was bought on, without an
		// id for one that Stripe has none of: it was made in Stripe itself, or
		// Stripe does not have the two together yet.
		CheckoutOf(ctx context.Context, subscriptionID string) (Ordered, error)
		// EndCheckout has nobody pay on this page any more. It does nothing to
		// one that was paid, or is over.
		EndCheckout(ctx context.Context, id string) error
		// NextPayment is what is paid next.
		NextPayment(ctx context.Context, subscriptionID string) (Amount, error)
		// Payer is who pays a subscription whose period began at from; zero for
		// one that nothing is paid for yet. With ErrRefused the key may not read
		// where they live now, and the rest is right.
		Payer(ctx context.Context, subscriptionID string, from time.Time) (Payer, error)
		// Cancel ends a subscription at once, and pays nothing back.
		Cancel(ctx context.Context, subscriptionID string) error
		// CancelAtEnd has one end once the time paid for is over, or its trial,
		// with nothing charged after that. Stripe refuses one with a schedule.
		CancelAtEnd(ctx context.Context, subscriptionID string) error
		// Refuse cancels one in its trial that is not to have been: it is read
		// as never bought (Subscription.Refused).
		Refuse(ctx context.Context, subscriptionID string) error
		// Portal is the address of Stripe's page to manage the customer's
		// subscription: how it is paid, its invoices and cancelling.
		Portal(ctx context.Context, customerID, returnURL string) (string, error)
		// Endpoints are those that have the webhooks sent to url. CreateEndpoint
		// makes one, and is with the secret that it signs with, which Stripe
		// tells only then. SaveEndpoint has it send all that is needed.
		Endpoints(ctx context.Context, url string) ([]Endpoint, error)
		CreateEndpoint(ctx context.Context, url string) (Endpoint, string, error)
		SaveEndpoint(ctx context.Context, id string) error
		DeleteEndpoint(ctx context.Context, id string) error
	}

	service struct {
		client  *stripe.Client
		account string
		secret  string
		live    bool
		id      string      // the account's in Stripe
		owned   atomic.Bool // the key is of it
	}
)

const sandbox = " sandbox"

// CheckKey is whether key may be used: a sandbox's, or a live one if allowed.
func CheckKey(key string, allowLive bool) (live bool, _ error) {
	switch {
	case key == "":
		return false, ErrNoKey
	case strings.HasPrefix(key, "sk_test_"), strings.HasPrefix(key, "rk_test_"):
		return false, nil
	case !strings.HasPrefix(key, "sk_live_") && !strings.HasPrefix(key, "rk_live_"):
		return false, ErrNotAKey
	case !allowLive:
		return true, ErrLiveKey
	}
	return true, nil
}

// New is a Service on p, or why its key may not be used.
func New(p Params) (Service, error) {
	live, err := CheckKey(p.Key, p.AllowLive)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(p.Account, "acct_") {
		return nil, ErrNoAccount
	}
	account := p.Account + sandbox
	if live {
		account = p.Account + " live"
	}
	config := &stripe.BackendConfig{
		HTTPClient:        &http.Client{Timeout: patience},
		MaxNetworkRetries: stripe.Int64(retries),
		EnableTelemetry:   stripe.Bool(false),
		// Stripe's error texts can hold a part of the key.
		LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelNull},
	}
	if p.URL != "" {
		config.URL = stripe.String(p.URL)
	}
	return &service{
		client:  stripe.NewClient(p.Key, stripe.WithBackends(stripe.NewBackendsWithConfig(config))),
		account: account, secret: p.WebhookSecret, live: live, id: p.Account,
	}, nil
}

// Sandbox is whether account, as Account names it, is one where nobody pays.
func Sandbox(account string) bool { return strings.HasSuffix(account, sandbox) }

func (s *service) Account() string { return s.account }

// own refuses a key of another account than the one that is set. It is asked
// before the first thing is made in Stripe, and before anybody is taken for
// gone there.
func (s *service) own(ctx context.Context) error {
	if s.owned.Load() {
		return nil
	}
	is, err := s.client.V1Accounts.Retrieve(ctx, nil)
	if err != nil {
		return refused(err)
	}
	if is.ID != s.id {
		return ErrOtherAccount
	}
	s.owned.Store(true)
	return nil
}

// gone is ErrGone for a customer that Stripe does not know, or why that says
// nothing.
func (s *service) gone(ctx context.Context) error {
	if err := s.own(ctx); err != nil {
		return err
	}
	return ErrGone
}

func (s *service) Subscriptions(ctx context.Context, customerID string) ([]Subscription, error) {
	params := &stripe.SubscriptionListParams{Customer: stripe.String(customerID), Status: stripe.String("all")}
	params.Limit = stripe.Int64(page)
	params.AddExpand("data.schedule")
	params.AddExpand("data.latest_invoice")
	var out []Subscription
	for sub, err := range s.client.V1Subscriptions.List(ctx, params).All(ctx) {
		if is(err, stripe.ErrorCodeResourceMissing) {
			return nil, s.gone(ctx)
		}
		if err != nil {
			return nil, noAnswer(err)
		}
		if sub.Livemode != s.live {
			return nil, fmt.Errorf("%w: a subscription of the other mode", ErrNoAnswer)
		}
		if len(out) == most {
			return nil, fmt.Errorf("%w: a customer with more than %d subscriptions", ErrNoAnswer, most)
		}
		out = append(out, subscription(sub))
	}
	return out, nil
}

func (s *service) Owes(ctx context.Context, customerID string) (bool, error) {
	params := &stripe.InvoiceListParams{Customer: stripe.String(customerID), Status: stripe.String(string(stripe.InvoiceStatusOpen))}
	params.Limit = stripe.Int64(1)
	for _, err := range s.client.V1Invoices.List(ctx, params).All(ctx) {
		if err != nil {
			return false, noAnswer(err)
		}
		return true, nil
	}
	return false, nil
}

// statuses are Stripe's that this release knows.
var statuses = map[stripe.SubscriptionStatus]Status{
	stripe.SubscriptionStatusIncomplete:        StatusNotBegun,
	stripe.SubscriptionStatusIncompleteExpired: StatusNotBegun,
	stripe.SubscriptionStatusTrialing:          StatusTrialing,
	stripe.SubscriptionStatusActive:            StatusActive,
	stripe.SubscriptionStatusPastDue:           StatusPastDue,
	stripe.SubscriptionStatusUnpaid:            StatusUnpaid,
	stripe.SubscriptionStatusPaused:            StatusUnpaid,
	stripe.SubscriptionStatusCanceled:          StatusEnded,
}

func subscription(sub *stripe.Subscription) Subscription {
	out := Subscription{
		ID: sub.ID, Status: statuses[sub.Status], Trial: sub.TrialStart > 0, BeganAt: unix(sub.StartDate), EndedAt: unix(sub.EndedAt),
		Over:   sub.Status == stripe.SubscriptionStatusCanceled || sub.Status == stripe.SubscriptionStatusIncompleteExpired,
		EndsAt: unix(sub.CancelAt), TrialEnded: unix(sub.TrialEnd), Discounted: len(sub.Discounts) > 0, Managed: sub.ManagedPayments != nil && sub.ManagedPayments.Enabled,
		Refused: sub.CancellationDetails != nil && sub.CancellationDetails.Comment == refusedTrial,
	}
	if theirs := sub.PresentmentDetails; theirs != nil && theirs.PresentmentCurrency != sub.Currency {
		out.Currency = strings.ToUpper(string(theirs.PresentmentCurrency))
	}
	if sub.Status == stripe.SubscriptionStatusIncomplete && sub.LatestInvoice != nil {
		out.InvoiceID = sub.LatestInvoice.ID
	}
	if sub.Items != nil {
		for _, item := range sub.Items.Data {
			paid := Item{ID: item.ID, Quantity: item.Quantity}
			// They all end together: one subscription is by the month or year.
			out.PaidFrom, out.PaidUntil = unix(item.CurrentPeriodStart), unix(item.CurrentPeriodEnd)
			if item.Price != nil {
				paid.PriceID = item.Price.ID
			}
			out.Items = append(out.Items, paid)
		}
	}
	if sub.CancelAtPeriodEnd && out.EndsAt.IsZero() {
		out.EndsAt = out.PaidUntil
	}
	// While a change waits for its payment, that is told of it. An invoice that
	// Stripe emails is open until somebody pays it.
	out.OnItsWay = sub.Status == stripe.SubscriptionStatusActive && sub.CollectionMethod == stripe.SubscriptionCollectionMethodChargeAutomatically && sub.PendingUpdate == nil && sub.LatestInvoice != nil && sub.LatestInvoice.Status == stripe.InvoiceStatusOpen
	if sub.PendingUpdate != nil && sub.LatestInvoice != nil {
		out.PendingUntil, out.InvoiceID = unix(sub.PendingUpdate.ExpiresAt), sub.LatestInvoice.ID
	}
	if !out.Over {
		scheduled(&out, sub.Schedule)
	}
	return out
}

// scheduled has out be what schedule makes of it, if it is one that still does.
func scheduled(out *Subscription, schedule *stripe.SubscriptionSchedule) {
	if schedule == nil || schedule.Status != stripe.SubscriptionScheduleStatusActive && schedule.Status != stripe.SubscriptionScheduleStatusNotStarted {
		return
	}
	out.ScheduleID, out.ScheduleMade = schedule.ID, unix(schedule.Created)
	var now int64 // the end of the phase that runs; 0 while none does yet
	if schedule.CurrentPhase != nil {
		now = schedule.CurrentPhase.EndDate
	}
	for _, phase := range schedule.Phases {
		if from := unix(phase.StartDate); phase.StartDate >= now && out.NextFrom.IsZero() {
			out.NextFrom = from
			for _, item := range phase.Items {
				next := Item{Quantity: item.Quantity}
				if item.Price != nil {
					next.PriceID = item.Price.ID
				}
				out.Next = append(out.Next, next)
			}
		}
		if schedule.EndBehavior == stripe.SubscriptionScheduleEndBehaviorCancel && out.EndsAt.IsZero() {
			out.EndsAt = unix(schedule.Phases[len(schedule.Phases)-1].EndDate)
		}
	}
	out.Ours = schedule.Metadata[changeKey] != "" || out.NextFrom.IsZero() && schedule.EndBehavior == stripe.SubscriptionScheduleEndBehaviorRelease
}

// noAnswer is ErrNoAnswer, or ErrAway, with what may be said of why.
func noAnswer(err error) error {
	var said *stripe.Error
	if errors.As(err, &said) {
		why := ErrNoAnswer
		switch code := said.HTTPStatusCode; {
		case code == http.StatusUnauthorized, code == http.StatusForbidden, code == http.StatusTooManyRequests, code >= http.StatusInternalServerError:
			why = ErrAway
		}
		err := fmt.Errorf("%w: status %d, type %s, code %s, request %s", why, said.HTTPStatusCode, said.Type, said.Code, said.RequestID)
		if said.HTTPStatusCode >= http.StatusInternalServerError || said.HTTPStatusCode == http.StatusConflict {
			err = fmt.Errorf("%w, %w", err, ErrUnsure)
		}
		return err
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %w, %w", ErrAway, context.Canceled, ErrUnsure)
	}
	return fmt.Errorf("%w: no connection, %w", ErrAway, ErrUnsure)
}

func (s *service) Customer(body []byte, signature string) (string, error) {
	// Only the customer is read, which every version of the API writes alike.
	event, err := s.client.ConstructEvent(body, signature, s.secret, stripe.WithIgnoreAPIVersionMismatch())
	if err != nil || event.Livemode != s.live {
		return "", ErrForged
	}
	if event.Data == nil {
		return "", nil
	}
	var about struct {
		ID, Object string
		Customer   json.RawMessage
	}
	if json.Unmarshal(event.Data.Raw, &about) != nil {
		return "", nil
	}
	if about.Object == "customer" {
		return about.ID, nil
	}
	var id string
	if json.Unmarshal(about.Customer, &id) == nil {
		return id, nil
	}
	var whole struct{ ID string }
	_ = json.Unmarshal(about.Customer, &whole)
	return whole.ID, nil
}
