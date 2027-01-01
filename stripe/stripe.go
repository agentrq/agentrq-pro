// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package stripe is the Stripe add-on: an organization buys a plan through
// Stripe. The sign-in add-on, which it needs, has the organizations. A server
// built with it imports it for its init.
package stripe

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	zlog "github.com/rs/zerolog/log"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/accountid"
	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/stripe/internal/controller"
	"github.com/agentrq/agentrq-pro/stripe/internal/controller/followup"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/handler"
	"github.com/agentrq/agentrq-pro/stripe/internal/mapper"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/repository"
	followuprepo "github.com/agentrq/agentrq-pro/stripe/internal/repository/followup"
	"github.com/agentrq/agentrq-pro/stripe/internal/service"
	"github.com/agentrq/agentrq/backend/addon"
)

// block is the config block the add-on reads.
const block = "stripe"

// codesEnv enables code entry at the next start, like the admin setting.
const codesEnv = "AGENTRQ_STRIPE_PROMOTION_CODES"

// The secrets come from the environment alone. They are not in the block, whose
// settings are stored and shown to the admins.
const (
	accountEnv       = "AGENTRQ_STRIPE_ACCOUNT_ID"
	keyEnv           = "AGENTRQ_STRIPE_ACCOUNT_SECRET"
	webhookSecretEnv = "AGENTRQ_STRIPE_WEBHOOK_SECRET"
	// deletesEnv has the data of an organization be deleted some time after its
	// subscription ended, if it is "true". It is here so that nobody turns it on
	// with a click.
	deletesEnv = "AGENTRQ_STRIPE_DELETE_CANCELED_DATA"
)

// AddOn is the add-on as it registers.
var AddOn = addon.AddOn{
	Name:  "stripe",
	Block: block,
	Defaults: []byte("enabled: false\nallowLiveKey: false\nmanagedPayments: true\npromotionCodes: false\ntermsVersion: \"\"\nsupportEmail: \"\"\n" +
		"followUp: false\nfollowUpReplyTo: \"\"\nfollowUpCompany: \"\"\nfollowUpAddress: \"\"\nfollowUpBcc: \"\"\nfollowUpAlerts: false\nfollowUpAlertsTo: \"\"\n"),
	Telemetry:  []addon.TelemetryAction{{Name: controller.ActionPromotionCheckout}, {Name: controller.ActionCancelFounded}, {Name: controller.ActionFreeDeletion, NotStored: true}, {Name: followup.ActionSend}, {Name: followup.ActionUnsubscribe}},
	EnabledEnv: "AGENTRQ_STRIPE_ENABLED",
	Models:     []any{&model.Subscription{}, &model.Plan{}, &model.Product{}, &model.Price{}, &model.Record{}, &model.Trial{}, &model.Consent{}, &model.Notice{}, &model.Lead{}, &model.LeadTold{}, &model.LeadAlert{}, &model.Unsubscribe{}, &model.MailKey{}, &model.MailPerson{}},
	Sealed:     &addon.Sealed{Columns: []addon.SealedColumn{{Model: &model.MailKey{}, Column: "secret"}}},
	Hooks:      addon.Hooks{AccountDeleted: accountDeleted, AccountIDReset: accountIDReset},
	Check:      check,
	Build:      build,
	License:    "PolyForm Noncommercial License 1.0.0",
	LicenseURL: "https://github.com/agentrq/agentrq-pro/blob/main/LICENSE.md",
	// Whom to ask for a commercial license.
	LicenseEmail:   "license@agentrq.com",
	LicenseSubject: "Commercial License for Stripe Add-on",
}

func init() {
	addon.Register(AddOn)
	limit.HadPlans(hadPlans)
}

// config is the add-on's block.
type config struct {
	// AllowLiveKey allows a key that charges real money.
	AllowLiveKey bool `yaml:"allowLiveKey"`
	// ManagedPayments has Stripe be the seller, which takes care of the taxes.
	ManagedPayments bool `yaml:"managedPayments"`
	// PromotionCodes has Stripe's page take the codes that were made there.
	PromotionCodes bool `yaml:"promotionCodes"`
	// TermsVersion is which of the terms at app.termsUrl whoever subscribes
	// accepts, such as their date; empty for none.
	TermsVersion string `yaml:"termsVersion"`
	// SupportEmail is whom customers write to for their money back, where the
	// law gives it to them; empty for none.
	SupportEmail string `yaml:"supportEmail"`
	// FollowUp has the admins see who has no subscription, and write to them.
	FollowUp bool `yaml:"followUp"`
	// The others are who the emails are from, and where the answers go.
	FollowUpReplyTo string `yaml:"followUpReplyTo"`
	FollowUpCompany string `yaml:"followUpCompany"`
	FollowUpAddress string `yaml:"followUpAddress"`
	// FollowUpBcc is who gets a copy of each.
	FollowUpBcc string `yaml:"followUpBcc"`
	// FollowUpAlerts has FollowUpAlertsTo be told by email of who is new there.
	FollowUpAlerts   bool   `yaml:"followUpAlerts"`
	FollowUpAlertsTo string `yaml:"followUpAlertsTo"`
}

// followUp is what the block says of following up.
func (c config) followUp() entity.FollowUp {
	out := entity.FollowUp{Company: c.FollowUpCompany, Address: c.FollowUpAddress, ReplyTo: c.FollowUpReplyTo, Bcc: c.FollowUpBcc}
	if c.FollowUpAlerts {
		out.AlertTo = c.FollowUpAlertsTo
	}
	return out
}

// These are what a test replaces: whether the sign-in add-on was built in this
// start, and Stripe's address, "" for its own.
var (
	authnBuilt = authn.Built
	stripeURL  = ""
)

// errAuthnOff is Build's answer when the sign-in add-on, which has the
// organizations, does not run. The server then starts, and nobody needs a
// plan. It checks no license itself: any key that covers one covers the other.
var errAuthnOff = fmt.Errorf("stripe: the Sign-in add-on does not run, and it has the organizations; turn it on (authn.enabled, or AGENTRQ_AUTHN_ENABLED=true), with a valid license key. Until then nobody needs a plan: %w", addon.ErrDependencyOff)

// load reads the add-on's block, and where the server has its terms.
func load(c addon.Config) (config, entity.Terms, error) {
	var cfg config
	var app struct {
		TermsURL string `yaml:"termsUrl"`
	}
	if err := errors.Join(c.Populate(block, &cfg), c.Populate("app", &app)); err != nil {
		return cfg, entity.Terms{}, err
	}
	return cfg, entity.Terms{URL: app.TermsURL, Version: cfg.TermsVersion}, errors.Join(entity.CheckVersion(cfg.TermsVersion), entity.CheckSupport(cfg.SupportEmail), entity.CheckFollowUp(cfg.followUp(), cfg.FollowUpAlerts))
}

// check refuses a block that would stop the next start. A key that cannot be
// used does not: the server then starts without the add-on.
func check(c addon.Config) error {
	_, _, err := load(c)
	return err
}

// every is how often what waits for Stripe is looked for. Tests change it.
var every = 5 * time.Minute

func build(h addon.Host) (addon.Parts, error) {
	limit.HavePlans(nil)
	if !authnBuilt() {
		return addon.Parts{}, errAuthnOff
	}
	cfg, terms, err := load(h.Config)
	if err != nil {
		return addon.Parts{}, err
	}
	asked, err := service.New(service.Params{
		Account: os.Getenv(accountEnv), Key: os.Getenv(keyEnv), WebhookSecret: os.Getenv(webhookSecretEnv), AllowLive: cfg.AllowLiveKey, URL: stripeURL,
	})
	if err != nil {
		return addon.Parts{}, fmt.Errorf("stripe: the account in %s and its key in %s cannot be used: %w. Until then nobody needs a plan (a live key needs stripe.allowLiveKey): %w", accountEnv, keyEnv, err, addon.ErrDependencyOff)
	}
	if missing := missingSecret(os.Getenv(webhookSecretEnv)); missing != "" {
		zlog.Warn().Msg(missing)
	}
	if lacks := terms.Lacks(); lacks != "" {
		zlog.Warn().Msg("[stripe] nobody can subscribe, and nobody needs a plan: " + lacks)
	}
	if err := accountid.CatchUp(context.Background(), h, accountIDReset); err != nil {
		return addon.Parts{}, err
	}
	deletes := os.Getenv(deletesEnv) == "true"
	if deletes {
		zlog.Warn().Msg("[stripe] the data of organizations whose subscription ended is deleted, once their admins were told by email and had 14 days (" + deletesEnv + ")")
	}
	c := controller.New(controller.Params{
		Repository: repository.New(h.DB), Service: asked, Now: time.Now, NewID: newID, Origin: h.Origin, Managed: cfg.ManagedPayments,
		Count:          h.Count,
		PromotionCodes: cfg.PromotionCodes || os.Getenv(codesEnv) == "true",
		Terms:          terms,
		Support:        cfg.SupportEmail,
		Allowed:        limit.ValuesOf,
		ActiveAgents: func(ctx context.Context, userID int64) (int64, error) {
			return limit.Count(h.DB(ctx), limit.Agents, userID)
		},
		Email: mailer(h), MailOn: h.MailOn, Contents: h.AccountContents, Deletes: deletes,
		Empty: func(ctx context.Context, accountID int64, still func(context.Context, repository.Repository) error) error {
			return h.EmptyAccount(ctx, accountID, func(tx *gorm.DB) error { return still(repository.In(tx)) })
		},
		UserByEmail: func(ctx context.Context, email string) (int64, error) {
			u, err := h.UserByEmail(ctx, email)
			if errors.Is(err, addon.ErrNotFound) {
				return 0, entity.ErrNobody
			}
			return u.ID, err
		},
		ClosedChanged: h.ClosedAccountsChanged, Inviting: authn.Inviting(),
		Emails: func(ctx context.Context, ids []int64) (map[int64]string, error) { return emails(ctx, h, ids) },
		Names:  func(ctx context.Context, ids []int64) (map[int64]string, error) { return names(ctx, h, ids) },
		Called: authn.Called,
		Every:  every, Pause: 100 * time.Millisecond, Grace: 5 * time.Second, Deleted: deleted,
	})
	// From here on, whoever comes has no plan yet. Those who were there have no
	// row, and stay open until an admin decides on them.
	authn.OnNewOrganization(func(tx *gorm.DB, id int64) error {
		// Without a plan it cannot work: better known before the first page than
		// half a minute after it.
		addon.AfterCommit(tx, c.ReadClosed)
		return organizationMade(tx, id)
	})
	// A deleted organization is to this add-on as a deleted account's: what it
	// bought is cancelled, and nobody is its admin.
	authn.OnOrganizationDeleted(func(tx *gorm.DB, _ int64) error { return organizationDeleted(tx) })
	// The server takes one add-on's closed accounts, and the sign-in add-on has
	// those of the deleted organizations: ours go through it.
	authn.AlsoClose(addon.ClosedAccounts{
		List:  c.ClosedAccounts,
		Pages: []string{"/billing", "/no-plan"},
		// Said of every account on the list, those of deleted organizations too,
		// so it has to be true of each.
		Message: "Nothing runs in this account: it has no plan that is paid for.",
		// The person still answers their invitations, and creates an organization
		// of their own; people still go. They take their teams along, each with
		// its projects: an export of the account has only what those are called.
		Open: slices.Concat([]string{authn.OrganizationRead, authn.OrganizationList, authn.OrganizationDelete, authn.OrganizationCreate, "team:list", "data_file:export"},
			authn.AnswerRoutes(), authn.RemovalRoutes(), handler.BillingRoutes, newsRoutes(cfg)),
	})
	limit.HavePlans(&limit.Plans{Of: planOf(terms), OfEach: plansOf(terms), Member: isMember, All: c.LimitedPlans, Closed: c.ListClosed, Unsubscribed: unsubscribed(terms, asked.Account())})
	send := func(ctx context.Context, m entity.Mail) error { return sent(h.SendMail(ctx, addon.Mail(m))) }
	f := followup.New(followup.Params{
		Repository: followuprepo.New(h.DB), Now: time.Now, Origin: h.Origin, Setting: cfg.followUp(), On: cfg.FollowUp,
		Billing: func(id int64) string { return controller.BillingOf(h.Origin, id) },
		MailOn:  h.MailOn,
		Alert:   send, Send: send,
		Page:     func(m entity.Mail) string { return h.MailPage(addon.Mail(m)) },
		Fill:     h.MailText,
		Contacts: func(ctx context.Context, ids []int64) (map[int64]entity.Contact, error) { return contacts(ctx, h, ids) },
		Called:   authn.Called, Seal: h.Seal, Open: h.Open, Count: h.Count, Every: every, Grace: 5 * time.Second,
		NewsRefused: h.NewsRefused, RefuseNews: h.RefuseNews,
	})
	routes := handler.Params{Controller: c, Request: h.Request, Identity: h.Identity, AccountID: h.AccountID, PersonID: h.PersonID, FollowUp: f, FollowUpOn: cfg.FollowUp}
	return addon.Parts{
		Routes:       handler.Billing(routes),
		AdminRoutes:  handler.Admin(routes),
		PublicRoutes: handler.Public(routes),
		AccountData:  accountData(f),
		News:         news(f, cfg),
		Start:        func(ctx context.Context) error { return errors.Join(c.Start(ctx), f.Start(ctx)) },
		Stop:         func(ctx context.Context) error { return errors.Join(c.Stop(ctx), f.Stop(ctx)) },
	}, nil
}

// newsRoutes is AgentRQ's own, by which a person turns our emails off and on. It
// stays open to an account without a plan: those are who gets them.
func newsRoutes(cfg config) []string {
	if !cfg.FollowUp {
		return nil
	}
	return []string{"account_settings:update"}
}

// news has AgentRQ's news and the admins' emails be one choice of the person's:
// with the admins following up, everybody gets both who has not said no.
func news(f followup.Controller, cfg config) *addon.News {
	var sender, lacks string
	if cfg.FollowUp {
		s := cfg.followUp()
		sender, lacks = s.Sender(), s.NewsLacks()
	}
	return &addon.News{
		Sender:    sender,
		Lacks:     lacks,
		Everybody: f.Offered(),
		Refused: func(db *gorm.DB, people []addon.User) ([]int64, error) {
			emails := make(map[int64]string, len(people))
			for _, p := range people {
				emails[p.ID] = p.Email
			}
			ctx, r := followuprepo.In(db)
			return f.Refused(ctx, r, emails)
		},
		Chose: func(ctx context.Context, p addon.User, on, byLink bool) error {
			return f.Chose(ctx, p.ID, p.Email, on, byLink)
		},
	}
}

// accountData is what is kept of a person for the admins, in the export of their
// account's data. An import brings none of it in: it is another server's.
func accountData(f followup.Controller) *addon.AccountData {
	skips := func(*gorm.DB, addon.AccountDataImport) (addon.AccountDataResult, error) {
		return addon.AccountDataResult{Skipped: []string{"What the other server kept about emails from its team, and its admins' notes about you, is not imported."}}, nil
	}
	return &addon.AccountData{
		Version: mapper.LeadExportVersion,
		Export: func(ctx context.Context, accountID int64) (json.RawMessage, error) {
			kept, err := f.Export(ctx, accountID)
			if err != nil {
				return nil, err
			}
			return mapper.LeadExportToSection(kept), nil
		},
		Check: skips, Write: skips,
	}
}

// sent is the server's answer to an email, where it says that it may have gone.
func sent(err error) error {
	if errors.Is(err, addon.ErrMailUnclear) {
		return errors.Join(entity.ErrMaybeSent, err)
	}
	return err
}

// contacts are what people are called, and their addresses.
func contacts(ctx context.Context, h addon.Host, ids []int64) (map[int64]entity.Contact, error) {
	users, err := h.Users(ctx, ids)
	out := make(map[int64]entity.Contact, len(users))
	for id, u := range users {
		out[id] = entity.Contact{Name: u.Name, Email: u.Email}
	}
	return out, err
}

// names are what people are called: their address without a name.
func names(ctx context.Context, h addon.Host, ids []int64) (map[int64]string, error) {
	users, err := h.Users(ctx, ids)
	out := make(map[int64]string, len(users))
	for id, u := range users {
		out[id] = cmp.Or(u.Name, u.Email)
	}
	return out, err
}

func emails(ctx context.Context, h addon.Host, ids []int64) (map[int64]string, error) {
	users, err := h.Users(ctx, ids)
	out := make(map[int64]string, len(users))
	for id, u := range users {
		out[id] = u.Email
	}
	return out, err
}

// mailer is h.Email, but for who has no address: it sends them nothing and says
// nothing, and here that is ErrNoAddress.
func mailer(h addon.Host) func(ctx context.Context, userID int64, subject, body string) error {
	return func(ctx context.Context, userID int64, subject, body string) error {
		users, err := h.Users(ctx, []int64{userID})
		if err != nil {
			return err
		}
		if users[userID].Email == "" {
			return entity.ErrNoAddress
		}
		return h.Email(ctx, userID, subject, body)
	}
}

// newID is an id for a product in Stripe. The random part keeps the products of
// several servers on one Stripe account apart.
func newID() string { return "agentrq_" + rand.Text() }

// missingSecret is what to say at the start without the webhooks' secret, as
// nothing else shows that they are refused; "" with one.
func missingSecret(secret string) string {
	if secret != "" {
		return ""
	}
	return "[stripe] there is no signing secret in " + webhookSecretEnv + ": every webhook is refused, and what changes in Stripe is only seen once a day"
}

// The server calls these in a transaction of its own.

func organizationMade(tx *gorm.DB, id int64) error {
	ctx, r := repository.In(tx)
	return controller.OrganizationMade(ctx, r, id, time.Now())
}

// planOf has the plan whose limits count for what an account makes, where who
// subscribes accepts terms.
func planOf(terms entity.Terms) func(tx *gorm.DB, account int64) (limit.Plan, error) {
	return func(tx *gorm.DB, account int64) (limit.Plan, error) {
		ctx, r := repository.In(tx)
		return controller.PlanOf(ctx, r, terms, account, time.Now())
	}
}

// plansOf is planOf for each of several accounts.
func plansOf(terms entity.Terms) func(tx *gorm.DB, accounts []int64) (map[int64]limit.Plan, error) {
	return func(tx *gorm.DB, accounts []int64) (map[int64]limit.Plan, error) {
		ctx, r := repository.In(tx)
		return controller.PlansOf(ctx, r, terms, accounts, time.Now())
	}
}

// unsubscribed is whether account's organization has no plan while one can be
// bought, as tx sees it.
func unsubscribed(terms entity.Terms, stripeAccount string) func(tx *gorm.DB, account int64) (bool, error) {
	return func(tx *gorm.DB, account int64) (bool, error) {
		ctx, r := repository.In(tx)
		return controller.Unsubscribed(ctx, r, terms, stripeAccount, account)
	}
}

// isMember is whether whoever's account this is is a member of its
// organization and no admin, as tx sees it.
func isMember(tx *gorm.DB, account int64) (bool, error) {
	ctx, r := repository.In(tx)
	return controller.IsMember(ctx, r, account)
}

// hadPlans is whether any organization's plan is known here, also while the
// add-on does not run.
func hadPlans(tx *gorm.DB) (bool, error) {
	ctx, r := repository.In(tx)
	return r.HasSubscriptions(ctx)
}

func accountIDReset(tx *gorm.DB, oldID, newID int64) error {
	ctx, r := repository.In(tx)
	return controller.AccountIDReset(ctx, r, oldID, newID)
}

// deleted says that an account is gone, to the add-on if it runs.
var deleted = make(chan struct{}, 1)

func accountDeleted(tx *gorm.DB, userID int64, _ time.Time) error {
	lookForGone(tx)
	ctx, r := repository.In(tx)
	_, kept := followuprepo.In(tx)
	return errors.Join(controller.AccountDeleted(ctx, r, userID), followup.Forget(ctx, kept, userID))
}

// organizationDeleted is an organization its founder deleted.
func organizationDeleted(tx *gorm.DB) error {
	lookForGone(tx)
	ctx, r := repository.In(tx)
	_, kept := followuprepo.In(tx)
	return errors.Join(controller.OrganizationGone(ctx, r), followup.OrganizationGone(ctx, kept))
}

// lookForGone has the add-on look for what to cancel, once tx is in.
func lookForGone(tx *gorm.DB) {
	addon.AfterCommit(tx, func(context.Context) {
		select {
		case deleted <- struct{}{}:
		default: // it is about to look anyway
		}
	})
}
