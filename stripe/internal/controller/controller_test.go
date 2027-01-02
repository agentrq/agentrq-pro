// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
)

var (
	ctx  = context.Background()
	now  = time.Unix(1700000000, 0).UTC()
	down = errors.New("down")
)

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// broken is a repository whose named call fails, as with the database away.
type broken struct {
	repository.Repository
	fails string
	// failed is how often it did.
	failed *atomic.Int32
	// spares is how many calls of it go well before.
	spares *int
	// overtaken is how many readings another one was saved before.
	overtaken int
	claimed   bool
	// creates counts the calls of Create, whose first never fails.
	creates int
	// taken is a plan's id that somebody else took.
	taken bool
	// stale is a plan that somebody else saved since it was read.
	stale bool
	// moves has a plan be saved by somebody else after every look.
	moves bool
	looks int64
	// between is what somebody else does right after the plans were counted.
	between func()
	// telling is what happens right before an organization is told of anything.
	telling func()
	// anew is from when on a claim of the end of Free was taken for none.
	anew time.Time
	// reading is what happens right before the row of an organization is read.
	reading func()
	// asking is what happens once, right before a person's trial is looked for.
	asking func()
}

func (b *broken) fail(call string) error {
	if b.fails != call {
		return nil
	}
	if b.spares != nil && *b.spares > 0 {
		*b.spares--
		return nil
	}
	b.failed.Add(1)
	return down
}

// twice waits until it failed twice more.
func (b *broken) twice(t *testing.T) {
	t.Helper()
	for want, until := b.failed.Load()+2, time.Now().Add(20*time.Second); b.failed.Load() < want; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("it is not tried again")
		}
	}
}

func (b *broken) DeleteAsRead(ctx context.Context, s model.Subscription) (bool, error) {
	if err := b.fail("DeleteAsRead"); err != nil {
		return false, err
	}
	if b.overtaken > 0 {
		b.overtaken--
		return false, nil
	}
	return b.Repository.DeleteAsRead(ctx, s)
}

func (b *broken) CreateConsent(ctx context.Context, c model.Consent) error {
	if err := b.fail("CreateConsent"); err != nil {
		return err
	}
	return b.Repository.CreateConsent(ctx, c)
}

func (b *broken) ListNoticesDue(ctx context.Context, d model.NoticesDue) ([]model.Subscription, error) {
	if err := b.fail("ListNoticesDue"); err != nil {
		return nil, err
	}
	return b.Repository.ListNoticesDue(ctx, d)
}

func (b *broken) DeleteNoticesOf(ctx context.Context, organizationID int64, kind model.NoticeKind) error {
	if err := b.fail("DeleteNoticesOf"); err != nil {
		return err
	}
	return b.Repository.DeleteNoticesOf(ctx, organizationID, kind)
}

func (b *broken) ListAccountsOf(ctx context.Context, organizations []int64) ([]model.Account, error) {
	if err := b.fail("ListAccountsOf"); err != nil {
		return nil, err
	}
	return b.Repository.ListAccountsOf(ctx, organizations)
}

func (b *broken) ListFounded(ctx context.Context, userID int64) ([]model.Subscription, error) {
	if err := b.fail("ListFounded"); err != nil {
		return nil, err
	}
	return b.Repository.ListFounded(ctx, userID)
}

func (b *broken) AccountOf(ctx context.Context, organizationID int64) (int64, error) {
	if err := b.fail("AccountOf"); err != nil {
		return 0, err
	}
	return b.Repository.AccountOf(ctx, organizationID)
}

func (b *broken) ClaimNotice(ctx context.Context, n model.Notice, now time.Time) (bool, error) {
	if err := b.fail("ClaimNotice"); err != nil {
		return false, err
	}
	return b.Repository.ClaimNotice(ctx, n, now)
}

func (b *broken) IsNoticeOver(ctx context.Context, id int64, kind model.NoticeKind, about time.Time) (bool, error) {
	if err := b.fail("IsNoticeOver"); err != nil {
		return false, err
	}
	return b.Repository.IsNoticeOver(ctx, id, kind, about)
}

func (b *broken) SaveNotice(ctx context.Context, n model.Notice) error {
	if err := b.fail("SaveNotice"); err != nil {
		return err
	}
	return b.Repository.SaveNotice(ctx, n)
}

func (b *broken) HasConsent(ctx context.Context, organizationID int64) (bool, error) {
	if err := b.fail("HasConsent"); err != nil {
		return false, err
	}
	return b.Repository.HasConsent(ctx, organizationID)
}

func (b *broken) ListConsentsOfNoAdmin(ctx context.Context, since time.Time) ([]model.Consent, error) {
	if err := b.fail("ListConsentsOfNoAdmin"); err != nil {
		return nil, err
	}
	return b.Repository.ListConsentsOfNoAdmin(ctx, since)
}

func (b *broken) CreateRecord(ctx context.Context, rec model.Record) error {
	if err := b.fail("CreateRecord"); err != nil {
		return err
	}
	return b.Repository.CreateRecord(ctx, rec)
}

func (b *broken) DeleteRecords(ctx context.Context, before time.Time) (int64, error) {
	if err := b.fail("DeleteRecords"); err != nil {
		return 0, err
	}
	return b.Repository.DeleteRecords(ctx, before)
}

func (b *broken) CreateTrial(ctx context.Context, row model.Trial) error {
	if err := b.fail("CreateTrial"); err != nil {
		return err
	}
	return b.Repository.CreateTrial(ctx, row)
}

func (b *broken) HoldPerson(ctx context.Context, userID int64) error {
	if err := b.fail("HoldPerson"); err != nil {
		return err
	}
	return b.Repository.HoldPerson(ctx, userID)
}

func (b *broken) HasTrial(ctx context.Context, userID int64) (bool, error) {
	if err := b.fail("HasTrial"); err != nil {
		return false, err
	}
	if asking := b.asking; asking != nil {
		b.asking = nil
		asking()
	}
	return b.Repository.HasTrial(ctx, userID)
}

func (b *broken) ForgetPerson(ctx context.Context, userID int64) error {
	if err := b.fail("ForgetPerson"); err != nil {
		return err
	}
	return b.Repository.ForgetPerson(ctx, userID)
}

func (b *broken) LastPlanID(ctx context.Context) (int16, error) {
	if err := b.fail("LastPlanID"); err != nil {
		return 0, err
	}
	return b.Repository.LastPlanID(ctx)
}

func (b *broken) ListPlans(ctx context.Context) ([]model.Plan, error) {
	if err := b.fail("ListPlans"); err != nil {
		return nil, err
	}
	return b.Repository.ListPlans(ctx)
}

func (b *broken) GetConsent(ctx context.Context, id int64, page string) (model.Consent, bool, error) {
	if err := b.fail("GetConsent"); err != nil {
		return model.Consent{}, false, err
	}
	return b.Repository.GetConsent(ctx, id, page)
}

func (b *broken) GetPlan(ctx context.Context, id int16) (model.Plan, error) {
	if err := b.fail("GetPlan"); err != nil {
		return model.Plan{}, err
	}
	row, err := b.Repository.GetPlan(ctx, id)
	if b.moves {
		row.Revision += b.looks
		b.looks++
	}
	return row, err
}

func (b *broken) CountOfUnknownPrice(ctx context.Context) (int64, error) {
	if err := b.fail("CountOfUnknownPrice"); err != nil {
		return 0, err
	}
	return b.Repository.CountOfUnknownPrice(ctx)
}

func (b *broken) ListPlanCounts(ctx context.Context, statuses []model.Status) ([]model.PlanCount, error) {
	if err := b.fail("ListPlanCounts"); err != nil {
		return nil, err
	}
	if b.between != nil {
		defer b.between()
	}
	return b.Repository.ListPlanCounts(ctx, statuses)
}

func (b *broken) HoldPlan(ctx context.Context, id int16) error {
	if err := b.fail("HoldPlan"); err != nil {
		return err
	}
	return b.Repository.HoldPlan(ctx, id)
}

func (b *broken) SavePlan(ctx context.Context, p model.Plan) (bool, error) {
	if b.stale {
		return false, nil
	}
	return b.Repository.SavePlan(ctx, p)
}

func (b *broken) CountOfPlan(ctx context.Context, id int16) (int64, error) {
	if err := b.fail("CountOfPlan"); err != nil {
		return 0, err
	}
	return b.Repository.CountOfPlan(ctx, id)
}

func (b *broken) CreateProducts(ctx context.Context, rows []model.Product) error {
	if err := b.fail("CreateProducts"); err != nil {
		return err
	}
	return b.Repository.CreateProducts(ctx, rows)
}

func (b *broken) ListProducts(ctx context.Context, account string, id int16) ([]model.Product, error) {
	if err := b.fail("ListProducts"); err != nil {
		return nil, err
	}
	return b.Repository.ListProducts(ctx, account, id)
}

func (b *broken) SavePrice(ctx context.Context, p model.Price) error {
	if err := b.fail("SavePrice"); err != nil {
		return err
	}
	return b.Repository.SavePrice(ctx, p)
}

func (b *broken) ListPricesOfPlan(ctx context.Context, account string, id int16) ([]model.Price, error) {
	if err := b.fail("ListPricesOfPlan"); err != nil {
		return nil, err
	}
	return b.Repository.ListPricesOfPlan(ctx, account, id)
}

func (b *broken) HoldChange(ctx context.Context, id int64, clock func() time.Time, length time.Duration) (repository.Hold, bool, error) {
	if err := b.fail("HoldChange"); err != nil {
		return repository.Hold{}, false, err
	}
	return b.Repository.HoldChange(ctx, id, clock, length)
}

func (b *broken) EndHold(ctx context.Context, id int64, h repository.Hold) error {
	if err := b.fail("EndHold"); err != nil {
		return err
	}
	return b.Repository.EndHold(ctx, id, h)
}

func (b *broken) Transaction(ctx context.Context, steps func(repository.Repository) error) error {
	if err := b.fail("Transaction"); err != nil {
		return err
	}
	return b.Repository.Transaction(ctx, func(r repository.Repository) error {
		in := *b
		in.Repository = r
		defer func() { b.overtaken = in.overtaken }()
		return steps(&in)
	})
}

func (b *broken) CreatePlan(ctx context.Context, p model.Plan) (bool, error) {
	if b.fails == "CreatePlan "+p.Name {
		return false, down
	}
	if b.taken {
		return false, nil
	}
	return b.Repository.CreatePlan(ctx, p)
}

func (b *broken) ListPrices(ctx context.Context, ids []string) ([]model.Price, error) {
	if err := b.fail("ListPrices"); err != nil {
		return nil, err
	}
	return b.Repository.ListPrices(ctx, ids)
}

func (b *broken) CountOrganizationsWithoutRow(ctx context.Context) (int64, error) {
	if err := b.fail("CountOrganizationsWithoutRow"); err != nil {
		return 0, err
	}
	return b.Repository.CountOrganizationsWithoutRow(ctx)
}

func (b *broken) ListOrganizationsWithoutRow(ctx context.Context, after int64, most int) ([]int64, error) {
	if err := b.fail("ListOrganizationsWithoutRow"); err != nil {
		return nil, err
	}
	return b.Repository.ListOrganizationsWithoutRow(ctx, after, most)
}

func (b *broken) ListWithoutOrganization(ctx context.Context) ([]model.Subscription, error) {
	if err := b.fail("ListWithoutOrganization"); err != nil {
		return nil, err
	}
	return b.Repository.ListWithoutOrganization(ctx)
}

func (b *broken) Create(ctx context.Context, rows []model.Subscription) (int, error) {
	if b.creates++; b.fail("Create") != nil && b.creates > 1 {
		return 0, down
	}
	return b.Repository.Create(ctx, rows)
}

func (b *broken) GetByOrganization(ctx context.Context, id int64) (model.Subscription, error) {
	if b.reading != nil {
		b.reading()
	}
	if err := b.fail("GetByOrganization"); err != nil {
		return model.Subscription{}, err
	}
	return b.Repository.GetByOrganization(ctx, id)
}

func (b *broken) GetByCustomer(ctx context.Context, id string) (model.Subscription, error) {
	if err := b.fail("GetByCustomer"); err != nil {
		return model.Subscription{}, err
	}
	return b.Repository.GetByCustomer(ctx, id)
}

func (b *broken) SaveReading(ctx context.Context, s model.Subscription) (bool, error) {
	if err := b.fail("SaveReading"); err != nil {
		return false, err
	}
	if b.overtaken > 0 {
		b.overtaken--
		return false, nil
	}
	return b.Repository.SaveReading(ctx, s)
}

func (b *broken) SaveCustomer(ctx context.Context, s model.Subscription) (bool, error) {
	if err := b.fail("SaveCustomer"); err != nil {
		return false, err
	}
	return b.Repository.SaveCustomer(ctx, s)
}

func (b *broken) OrganizationOf(ctx context.Context, account int64) (organization, person int64, err error) {
	if err := b.fail("OrganizationOf"); err != nil {
		return 0, 0, err
	}
	return b.Repository.OrganizationOf(ctx, account)
}

func (b *broken) ListAccountsIn(ctx context.Context, organizationID int64) ([]int64, error) {
	if err := b.fail("ListAccountsIn"); err != nil {
		return nil, err
	}
	return b.Repository.ListAccountsIn(ctx, organizationID)
}

func (b *broken) CountPeople(ctx context.Context, organizationID int64) (int64, error) {
	if err := b.fail("CountPeople"); err != nil {
		return 0, err
	}
	return b.Repository.CountPeople(ctx, organizationID)
}

func (b *broken) ListPlaces(ctx context.Context, accounts []int64) (map[int64]model.Place, error) {
	if err := b.fail("ListPlaces"); err != nil {
		return nil, err
	}
	return b.Repository.ListPlaces(ctx, accounts)
}

func (b *broken) ListByOrganizations(ctx context.Context, organizations []int64) (map[int64]model.Subscription, error) {
	if err := b.fail("ListByOrganizations"); err != nil {
		return nil, err
	}
	return b.Repository.ListByOrganizations(ctx, organizations)
}

func (b *broken) ListFounders(ctx context.Context, organizations []int64) (map[int64]int64, error) {
	if err := b.fail("ListFounders"); err != nil {
		return nil, err
	}
	return b.Repository.ListFounders(ctx, organizations)
}

func (b *broken) CountPeopleIn(ctx context.Context, organizations []int64) (map[int64]int64, error) {
	if err := b.fail("CountPeopleIn"); err != nil {
		return nil, err
	}
	return b.Repository.CountPeopleIn(ctx, organizations)
}

func (b *broken) CountPlaces(ctx context.Context, organizationID int64) (in, invited int64, err error) {
	if err := b.fail("CountPlaces"); err != nil {
		return 0, 0, err
	}
	return b.Repository.CountPlaces(ctx, organizationID)
}

func (b *broken) CountOfOtherAccounts(ctx context.Context, account string) (int64, error) {
	if err := b.fail("CountOfOtherAccounts"); err != nil {
		return 0, err
	}
	return b.Repository.CountOfOtherAccounts(ctx, account)
}

func (b *broken) ListDue(ctx context.Context, account string, now time.Time, most int) ([]model.Subscription, error) {
	if err := b.fail("ListDue"); err != nil {
		return nil, err
	}
	return b.Repository.ListDue(ctx, account, now, most)
}

func (b *broken) SaveBritish(ctx context.Context, organizationID int64, british bool) error {
	if err := b.fail("SaveBritish"); err != nil {
		return err
	}
	return b.Repository.SaveBritish(ctx, organizationID, british)
}

func (b *broken) SaveNextSync(ctx context.Context, s model.Subscription, next time.Time) (bool, error) {
	if err := b.fail("SaveNextSync"); err != nil {
		return false, err
	}
	mine, err := b.Repository.SaveNextSync(ctx, s, next)
	return mine && !b.claimed, err
}

type world struct {
	*controller
	// agents are how many each plan allows an organization; -1 for no limit.
	agents map[int16]int64
	db     *gorm.DB
	stripe *stripetest.Stripe
	repo   *broken
	// limits and count fail what is asked of the limits.
	limits, count error
	// mails are the emails that went, as "to: subject", bodies what they said,
	// and noMail that the server sends none. An address in unreachable fails.
	mails, bodies []string
	noMail        bool
	// uncounted is why the server does not count what is in an account.
	uncounted error
	// nothing is whether the accounts are empty.
	nothing     bool
	unreachable map[int64]bool
	// emptied are the accounts whose data was deleted, emptying is called as
	// that begins, and unemptied is why it fails at its end.
	emptied   []int64
	emptying  func()
	unemptied error
	// homeless have no address.
	homeless map[int64]bool
	// opened is how often the server was asked to read who is closed, and
	// notOpened its answer.
	opened    int
	notOpened error
	// nobody fails what is asked of the addresses.
	nobody error
	// nameless fails what is asked of the names.
	nameless error
	at       time.Time
}

func start(t *testing.T) *world {
	t.Helper()
	return startOn(t, sqlite.Open("file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=busy_timeout(10000)&_pragma=synchronous(OFF)"))
}

// startOn is start on the database that d opens.
func startOn(t *testing.T, d gorm.Dialector) *world {
	t.Helper()
	db, err := columnstest.Open(d, &gorm.Config{Logger: logger.Discard, TranslateError: true})
	must(t, err)
	conns, err := db.DB()
	must(t, err)
	t.Cleanup(func() { _ = conns.Close() })
	must(t, db.AutoMigrate(authn.AddOn.Models...), db.AutoMigrate(&model.Subscription{}, &model.Plan{}, &model.Product{}, &model.Price{}, &model.Record{}, &model.Trial{}, &model.Consent{}, &model.Notice{}, &model.MailPerson{}, &model.Lead{}),
		db.Create(&[]model.Price{
			{ID: stripetest.SeatPrice, PlanID: entity.PlanPro, Item: model.ItemSeat}, {ID: stripetest.AgentPrice, PlanID: entity.PlanPro, Item: model.ItemAgent},
		}).Error)
	w := &world{db: db, stripe: stripetest.New(t), repo: &broken{failed: new(atomic.Int32), Repository: repository.New(func(context.Context) *gorm.DB { return db })}, at: now}
	asked, err := service.New(service.Params{Account: stripetest.Account, Key: stripetest.Key, WebhookSecret: stripetest.Secret, URL: w.stripe.URL})
	must(t, err)
	w.controller = New(Params{
		Count:      func(context.Context, addon.Count) {},
		Inviting:   true,
		Repository: w.repo, Service: asked, Now: func() time.Time { return w.at }, NewID: rand.Text, Origin: "https://app.example", Managed: true, Terms: accepted,
		Every: time.Hour, Grace: 5 * time.Second,
		Allowed: func(_ context.Context, plan int16) (map[string]int64, error) {
			values := map[string]int64{"data": int64(plan) * 100, "machines": -1}
			if n, set := w.agents[plan]; set {
				values["agents"] = n
			}
			return values, w.limits
		},
		ActiveAgents:  func(_ context.Context, userID int64) (int64, error) { return userID, w.count },
		ClosedChanged: func(context.Context) error { w.opened++; return w.notOpened },
		MailOn:        func() bool { return !w.noMail },
		Contents: func(_ context.Context, account int64) (map[string]int64, error) {
			if w.uncounted != nil {
				return nil, w.uncounted
			}
			if w.nothing {
				return map[string]int64{"workspaces": 0, "telemetries": 1, "daily_telemetries": 1, "push_subscriptions": 1}, nil
			}
			return map[string]int64{"workspaces": account, "tasks": 2, "files": 3, "messages": 4, "events": 5}, nil
		},
		Empty: func(ctx context.Context, account int64, still func(context.Context, repository.Repository) error) error {
			if w.emptying != nil {
				w.emptying()
			}
			err := w.repo.Transaction(ctx, func(r repository.Repository) error { return errors.Join(still(ctx, r), w.unemptied) })
			if err == nil {
				w.emptied = append(w.emptied, account)
			}
			return err
		},
		Email: func(_ context.Context, userID int64, subject, body string) error {
			if w.unreachable[userID] {
				return down
			}
			if w.homeless[userID] {
				return entity.ErrNoAddress
			}
			w.mails, w.bodies = append(w.mails, fmt.Sprintf("%d: %s", userID, subject)), append(w.bodies, body)
			return nil
		},
		UserByEmail: func(_ context.Context, email string) (int64, error) {
			if email != "ada@example.com" {
				return 0, entity.ErrNobody
			}
			return ada.UserID, nil
		},
		Emails: func(_ context.Context, ids []int64) (map[int64]string, error) {
			out := map[int64]string{}
			for _, id := range ids {
				if !w.homeless[id] {
					out[id] = fmt.Sprintf("%d@example.com", id)
				}
			}
			return out, w.nobody
		},
		Names: func(_ context.Context, ids []int64) (map[int64]string, error) {
			out := map[int64]string{}
			for _, id := range ids {
				out[id] = fmt.Sprintf("Person %d", id)
			}
			return out, w.nameless
		},
		Called: authn.Called,
	}).(*controller)
	return w
}

// customer has an organization with a customer, due to be read, that stands
// where status says.
func (w *world) customer(t *testing.T, id int64, customer string, status model.Status) {
	t.Helper()
	must(t, w.db.Create(&model.Subscription{OrganizationID: id, CreatedAt: now, UpdatedAt: now, StripeAccount: stripetest.Account + " sandbox", CustomerID: &customer, Status: status}).Error)
}

func (w *world) status(t *testing.T, id int64) entity.Status {
	t.Helper()
	var row model.Subscription
	must(t, w.db.Take(&row, id).Error)
	switch row.Status {
	case model.StatusFree:
		return entity.StatusFree
	case model.StatusTrial:
		return entity.StatusTrial
	case model.StatusActive:
		return entity.StatusActive
	case model.StatusEnded:
		return entity.StatusEnded
	}
	return entity.StatusUnknown
}

func sub(status string) stripetest.Subscription {
	s := stripetest.Subscription{ID: "sub_1", Status: status, Seats: 1}
	if status == "canceled" {
		s.Ended = 5
	}
	return s
}

func (w *world) webhook(t *testing.T, customer string) error {
	t.Helper()
	body, signature := stripetest.Changed(customer)
	return w.Webhook(ctx, entity.Webhook{Body: body, Signature: signature})
}

// How somebody pays is Stripe's to know. It comes with webhooks, with what is
// read after them and with a refusal, and none of it stays here: not in the
// database, not in the log and not in what the page is told.
func TestNothingOfThePayerIsKept(t *testing.T) {
	log := logged(t)
	w := subscribed(t, entity.PeriodMonth)
	customer := w.stripe.Customers()[0].ID
	for _, object := range []string{
		`{"object":"payment_method","id":"pm_payer","customer":%q,"card":%s}`,
		`{"object":"invoice","id":"in_1","customer":%q,"default_payment_method":%s}`,
		`{"object":"charge","id":"ch_1","customer":%q,"payment_method_details":%s}`,
		`{"object":"customer","id":%q,"invoice_settings":{"default_payment_method":%s}}`,
		`{"object":"subscription","id":"sub_1","customer":%q,"default_payment_method":%s}`,
	} {
		body, signature := stripetest.Event(fmt.Sprintf(object, customer, stripetest.Payer), false)
		must(t, w.Webhook(ctx, entity.Webhook{Body: body, Signature: signature}))
		_ = w.Webhook(ctx, entity.Webhook{Body: body, Signature: "t=1,v1=00"})
	}
	_, b := w.make(t, pro(2))
	w.hold(t, func(s *stripetest.Subscription) { s.Status = "past_due" })
	late, err := w.RefreshBilling(ctx, ada)
	must(t, err)
	if late.Status != entity.StatusPastDue {
		t.Errorf("%+v", late)
	}
	_, err = w.Portal(ctx, ada)
	must(t, err)
	w.stripe.Fail(http.StatusPaymentRequired)
	_, refused := w.Portal(ctx, ada)
	must(t, w.webhook(t, customer))
	if refused == nil {
		t.Error("nothing was refused")
	}
	shown, err := json.Marshal([]any{mapper.BillingToView(b), mapper.BillingToView(late), fmt.Sprint(refused)})
	must(t, err)

	// Every column of every table, whatever the models know of.
	conns, err := w.db.DB()
	must(t, err)
	var tables []string
	must(t, w.db.Table("sqlite_master").Where("type = ?", "table").Pluck("name", &tables).Error)
	stored := ""
	for _, table := range tables {
		rows, err := conns.Query("SELECT * FROM " + table) //nolint:gosec // The database's own names.
		must(t, err)
		names, err := rows.Columns()
		must(t, err)
		for rows.Next() {
			row := make([]any, len(names))
			for i := range row {
				row[i] = new(sql.RawBytes)
			}
			must(t, rows.Scan(row...))
			for _, v := range row {
				stored += string(*v.(*sql.RawBytes)) + "\n"
			}
		}
		must(t, rows.Err(), rows.Close())
	}
	for where, text := range map[string]string{"the database": stored, "the log": log.String(), "the page": string(shown)} {
		if !strings.Contains(text, "sub_of_cs_1") && where == "the database" || text == "" {
			t.Errorf("nothing was read of %s", where)
		}
		for _, of := range stripetest.OfPayer {
			if strings.Contains(text, of) {
				t.Errorf("%s has %q of the payer", where, of)
			}
		}
	}
}

// Webhooks come twice and in any order: what counts is what Stripe has now.
func TestWebhook(t *testing.T) {
	w := start(t)
	w.customer(t, 1, "cus_1", model.StatusFree)
	w.stripe.Hold("cus_1", sub("active"))
	for range 2 {
		must(t, w.webhook(t, "cus_1"))
	}
	if s := w.status(t, 1); s != entity.StatusActive {
		t.Errorf("after two: %d", s)
	}
	// The one that says it began comes after it has ended.
	w.stripe.Hold("cus_1", sub("canceled"))
	must(t, w.webhook(t, "cus_1"))
	if s := w.status(t, 1); s != entity.StatusEnded {
		t.Errorf("after the end: %d", s)
	}

	asked := w.stripe.Asked()
	must(t, w.webhook(t, "cus_of_another_app"))
	body, signature := stripetest.Event(`{"id":"price_1","object":"price"}`, false)
	must(t, w.Webhook(ctx, entity.Webhook{Body: body, Signature: signature}))
	if err := w.Webhook(ctx, entity.Webhook{Body: body, Signature: "t=1,v1=00"}); err != entity.ErrForged {
		t.Errorf("forged: %v", err)
	}
	if w.stripe.Asked() != asked {
		t.Error("Stripe was asked for a webhook about nobody here")
	}

	// Stripe is to send it again.
	w.stripe.Fail(http.StatusInternalServerError)
	if err := w.webhook(t, "cus_1"); !errors.Is(err, entity.ErrNoAnswer) || w.status(t, 1) != entity.StatusEnded {
		t.Errorf("no answer: %v, now %d", err, w.status(t, 1))
	}
	w.stripe.Fail(0)
	// What is not clear about one customer is no clearer when it is sent again.
	w.customer(t, 2, "cus_gone", model.StatusActive)
	w.customer(t, 3, "cus_new", model.StatusActive)
	w.stripe.Hold("cus_new", sub("a status of tomorrow"))
	must(t, w.webhook(t, "cus_gone"), w.webhook(t, "cus_new"))
	if a, b := w.status(t, 2), w.status(t, 3); a != entity.StatusActive || b != entity.StatusActive {
		t.Errorf("not clear: now %d and %d", a, b)
	}
	w.repo.fails = "GetByCustomer"
	if err := w.webhook(t, "cus_1"); !errors.Is(err, down) {
		t.Errorf("no database: %v", err)
	}
}

// An answer that is on its way while a newer one is saved is thrown away.
func TestALateAnswer(t *testing.T) {
	w := start(t)
	w.customer(t, 1, "cus_1", model.StatusFree)
	w.stripe.Hold("cus_1", sub("active"))
	w.stripe.BeforeAnswer(func() {
		w.stripe.Hold("cus_1", sub("canceled"))
		if _, err := w.Refresh(ctx, 1); err != nil {
			t.Error(err)
		}
	})
	s, err := w.Refresh(ctx, 1)
	if err != nil || s.Status != entity.StatusEnded || s.Readings != 2 || w.status(t, 1) != entity.StatusEnded || w.stripe.Asked() != 3 {
		t.Errorf("%+v, %v, stored %d, asked %d times", s, err, w.status(t, 1), w.stripe.Asked())
	}
	w.repo.overtaken = tries
	if _, err := w.Refresh(ctx, 1); err != entity.ErrBusy {
		t.Errorf("always overtaken: %v", err)
	}
}

func TestRefresh(t *testing.T) {
	w := start(t)
	must(t, w.db.Create(&model.Subscription{OrganizationID: 2, Status: model.StatusFree}).Error)
	if s, err := w.Refresh(ctx, 2); err != nil || s.Status != entity.StatusFree || w.stripe.Asked() != 0 {
		t.Errorf("no customer: %+v, %v", s, err)
	}
	if _, err := w.Refresh(ctx, 3); err != entity.ErrNotFound {
		t.Errorf("no row: %v", err)
	}
	w.customer(t, 1, "cus_1", model.StatusActive)
	// Whatever Stripe does not say clearly leaves the last known state.
	if s, err := w.Refresh(ctx, 1); !errors.Is(err, entity.ErrNoAnswer) || s.Status != entity.StatusActive || w.status(t, 1) != entity.StatusActive {
		t.Errorf("a customer Stripe does not know: %+v, %v", s, err)
	}
	w.stripe.Hold("cus_1", sub("a status of tomorrow"))
	if s, err := w.Refresh(ctx, 1); !errors.Is(err, entity.ErrNoAnswer) || s.Status != entity.StatusActive || w.status(t, 1) != entity.StatusActive {
		t.Errorf("a status of tomorrow: %+v, %v", s, err)
	}
	// So does a subscription at another's price. It is marked until it is
	// clear again, and Stripe need not send its webhook again.
	foreign := sub("canceled")
	foreign.Foreign = true
	w.stripe.Hold("cus_1", foreign)
	if s, err := w.Refresh(ctx, 1); err != nil || !s.UnknownPrice || s.Status != entity.StatusActive || w.status(t, 1) != entity.StatusActive {
		t.Errorf("another's price: %+v, %v", s, err)
	}
	w.stripe.Hold("cus_1", sub("active"))
	if s, err := w.Refresh(ctx, 1); err != nil || s.UnknownPrice || s.PlanID != entity.PlanPro || s.Seats != 1 {
		t.Errorf("clear again: %+v, %v", s, err)
	}
	for _, call := range []string{"GetByOrganization", "ListPrices", "SaveReading"} {
		w.repo.fails = call
		if _, err := w.Refresh(ctx, 1); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
}

// What this server cannot read is left as it is: a customer of another account
// in Stripe, and a status that a later release wrote.
func TestNotReadable(t *testing.T) {
	w := start(t)
	for id, customer := range map[int64]string{1: "cus_1", 2: "cus_2"} {
		w.customer(t, id, customer, model.StatusActive)
		w.stripe.Hold(customer, sub("canceled"))
	}
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = 'acct_old live' WHERE organization_id = 1").Error,
		w.db.Exec("UPDATE addon_stripe_subscriptions SET status = 99 WHERE organization_id = 2").Error)
	must(t, w.webhook(t, "cus_1"), w.webhook(t, "cus_2"), w.readDue(ctx))
	if rows := w.rows(t); rows[1][0] != int16(model.StatusActive) || rows[2][0] != 99 || w.stripe.Asked() != 0 {
		t.Errorf("now %v, asked %d times", rows, w.stripe.Asked())
	}
}

// However many there are that Stripe says nothing clear of, the others are read
// in the same round.
func TestReadDueBehindMany(t *testing.T) {
	w := start(t)
	for id := int64(1); id <= 9; id++ {
		w.customer(t, id, fmt.Sprint("cus_", id), model.StatusActive)
	}
	w.stripe.Hold("cus_9", sub("canceled"))
	if err := w.readDue(ctx); err != nil || w.status(t, 9) != entity.StatusEnded || w.status(t, 1) != entity.StatusActive {
		t.Errorf("%v, now %d", err, w.status(t, 9))
	}
}

// Two in a row, and Stripe is taken to be away.
func TestReadDue(t *testing.T) {
	w := start(t)
	for id, customer := range map[int64]string{1: "cus_1", 2: "cus_2", 3: "cus_3", 4: "cus_4"} {
		w.customer(t, id, customer, model.StatusActive)
	}
	w.stripe.Hold("cus_1", sub("active"))
	w.stripe.Hold("cus_3", sub("canceled"))
	w.stripe.Hold("cus_4", sub("trialing"))
	must(t, w.readDue(ctx))
	if a, b, c := w.status(t, 2), w.status(t, 3), w.status(t, 4); a != entity.StatusActive || b != entity.StatusEnded || c != entity.StatusTrial {
		t.Errorf("read: %d, %d and %d", a, b, c)
	}
	next := func(id int64) time.Duration {
		var row model.Subscription
		must(t, w.db.Take(&row, id).Error)
		return time.Unix(row.NextSyncAt, 0).Sub(now)
	}
	if next(1) != nightly || next(2) != later {
		t.Errorf("read again after %v, and %v after no answer", next(1), next(2))
	}
	asked := w.stripe.Asked()
	must(t, w.readDue(ctx))
	if w.stripe.Asked() != asked {
		t.Error("one that is not due was read")
	}

	due := func() { must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET next_sync_at = 0").Error) }
	due()
	w.stripe.Fail(http.StatusInternalServerError)
	asked = w.stripe.Asked()
	if err := w.readDue(ctx); !errors.Is(err, entity.ErrNoAnswer) || w.stripe.Asked() != asked+2 || w.status(t, 1) != entity.StatusActive {
		t.Errorf("Stripe away: %v, asked %d times", err, w.stripe.Asked()-asked)
	}
	w.stripe.Fail(0)
	for _, call := range []string{"ListDue", "SaveNextSync"} {
		due()
		w.repo.fails = call
		if err := w.readDue(ctx); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.repo.fails, w.repo.claimed = "", true
	due()
	asked = w.stripe.Asked()
	must(t, w.readDue(ctx))
	if w.stripe.Asked() != asked {
		t.Error("one that another server had claimed was read")
	}
	w.repo.claimed = false
	due()
	stopped, cancel := context.WithCancel(ctx)
	w.stripe.BeforeAnswer(cancel)
	w.Pause = time.Hour
	if err := w.readDue(stopped); !errors.Is(err, context.Canceled) {
		t.Errorf("a server that stops: %v", err)
	}
}

// A start says how many no admin has decided on, or that it cannot tell, and
// reads what is due.
func TestStart(t *testing.T) {
	for _, fails := range []string{"", "CountOrganizationsWithoutRow", "CountOfOtherAccounts"} {
		w := start(t)
		w.repo.fails = fails
		must(t, w.db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (1, ?, ?, 'Personal', 1)", now, now).Error)
		w.organizations(t, 2, 3)
		w.customer(t, 2, "cus_2", model.StatusFree)
		w.customer(t, 3, "cus_3", model.StatusFree)
		must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET stripe_account = 'acct_old live' WHERE organization_id = 3").Error)
		w.stripe.Hold("cus_2", sub("active"))
		running, stop := context.WithCancel(ctx)
		must(t, w.Start(running))
		for i := 0; w.status(t, 2) != entity.StatusActive; i++ {
			if i > 500 {
				t.Fatal("the daily reading never came")
			}
			time.Sleep(10 * time.Millisecond)
		}
		w.Grace = time.Millisecond
		if err := w.Stop(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("stopped while it runs: %v", err)
		}
		w.Grace = 5 * time.Second
		stop()
		must(t, w.Stop(ctx))
	}
}

// Without its plans the add-on does not start.
func TestStartWithoutPlans(t *testing.T) {
	w := start(t)
	w.repo.fails = "CreatePlan Free"
	if err := w.Start(ctx); !errors.Is(err, down) {
		t.Errorf("started: %v", err)
	}
}

// What a deleted account bought is ended at once, between two rounds.
func TestDeletedMeanwhile(t *testing.T) {
	log := logged(t)
	w := start(t)
	deleted := make(chan struct{})
	w.Deleted = deleted
	w.customer(t, 1, "cus_1", model.StatusActive)
	w.stripe.Hold("cus_1", sub("active"))
	w.repo.fails = "ListWithoutOrganization"
	running, stop := context.WithCancel(ctx)
	ended := make(chan bool)
	go func() { ended <- w.rest(running, nil) }()
	deleted <- struct{}{}
	deleted <- struct{}{} // it is through with the first
	stop()
	if <-ended {
		t.Error("a tick that never came")
	}
	if !strings.Contains(log.String(), "could not be cancelled yet") || len(w.rows(t)) != 1 {
		t.Errorf("no database: %s", log)
	}
	w.repo.fails = ""
	tick := make(chan time.Time)
	go func() { ended <- w.rest(ctx, tick) }()
	deleted <- struct{}{}
	tick <- now
	if !<-ended || len(w.rows(t)) != 0 || w.stripe.Held("cus_1")[0].Status != "canceled" {
		t.Errorf("left %v, %+v", w.rows(t), w.stripe.Held("cus_1"))
	}
}

// The round is done again and again.
func TestRun(t *testing.T) {
	w := start(t)
	w.repo.fails = "ListDue"
	w.organizations(t, 2)
	w.customer(t, 1, "cus_1", model.StatusActive) // deleted, and Stripe is away
	w.stripe.Fail(http.StatusInternalServerError)
	w.Every = time.Millisecond
	running, stop := context.WithCancel(ctx)
	var rounds atomic.Int32
	w.Now = func() time.Time {
		if rounds.Add(1) > 5 {
			stop()
		}
		return now
	}
	w.run(running)
	if rounds.Load() < 5 {
		t.Errorf("%d rounds", rounds.Load())
	}
}

// Nobody who deletes their account waits for a long round to end.
func TestDeletedDuringARound(t *testing.T) {
	w := start(t)
	deleted := make(chan struct{}, 1)
	w.Deleted = deleted
	w.organizations(t, 2, 3)
	for id, customer := range map[int64]string{1: "cus_1", 2: "cus_2", 3: "cus_3"} {
		w.customer(t, id, customer, model.StatusActive)
		theirs := sub("active")
		theirs.ID = "sub_of_" + customer
		w.stripe.Hold(customer, theirs)
	}
	deleted <- struct{}{}
	w.repo.fails = "SaveNextSync" // the round ends at its first
	if err := w.readDue(ctx); !errors.Is(err, down) {
		t.Fatal(err)
	}
	if is := w.stripe.Held("cus_1")[0].Status; is != "canceled" || len(w.rows(t)) != 2 {
		t.Errorf("%s, %v", is, w.rows(t))
	}
}
