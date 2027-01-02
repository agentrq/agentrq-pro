// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/authn"
	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	repository "github.com/agentrq/agentrq-pro/stripe/internal/repository/followup"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/addontest"
)

var (
	ctx  = context.Background()
	now  = time.Unix(1700000000, 0).UTC()
	down = errors.New("down")
)

const day = 24 * time.Hour

func must(t testing.TB, errs ...error) {
	t.Helper()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
}

// broken is a repository of which the call fails, if it is set, once it went
// well spares times; before is what happens right before a call.
type broken struct {
	repository.Repository
	w *world
}

func (b broken) fails(call string) error {
	if f := b.w.before[call]; f != nil {
		delete(b.w.before, call)
		f()
	}
	if b.w.fails != call {
		return nil
	}
	if b.w.spares > 0 {
		b.w.spares--
		return nil
	}
	return down
}

func (b broken) Transaction(ctx context.Context, steps func(repository.Repository) error) error {
	return b.Repository.Transaction(ctx, func(r repository.Repository) error { return steps(broken{r, b.w}) })
}

func (b broken) ListRows(ctx context.Context, s []model.Status, ids ...int64) ([]model.LeadRow, error) {
	if err := b.fails("ListRows"); err != nil {
		return nil, err
	}
	return b.Repository.ListRows(ctx, s, ids...)
}

func (b broken) ListAgents(ctx context.Context, ids []int64) ([]model.LeadAgents, error) {
	if err := b.fails("ListAgents"); err != nil {
		return nil, err
	}
	return b.Repository.ListAgents(ctx, ids)
}

func (b broken) CountStatus(ctx context.Context, s model.Status) (int64, error) {
	if err := b.fails("CountStatus"); err != nil {
		return 0, err
	}
	return b.Repository.CountStatus(ctx, s)
}

func (b broken) PlanName(ctx context.Context, id int16) (string, error) {
	if err := b.fails("PlanName"); err != nil {
		return "", err
	}
	return b.Repository.PlanName(ctx, id)
}

func (b broken) ListNames(ctx context.Context, ids []int64) (map[int64]string, error) {
	if err := b.fails("ListNames"); err != nil {
		return nil, err
	}
	return b.Repository.ListNames(ctx, ids)
}

func (b broken) ListKept(ctx context.Context, id int64) ([]model.LeadRow, error) {
	if err := b.fails("ListKept"); err != nil {
		return nil, err
	}
	return b.Repository.ListKept(ctx, id)
}

func (b broken) PersonOf(ctx context.Context, id int64) (int64, error) {
	if err := b.fails("PersonOf"); err != nil {
		return 0, err
	}
	return b.Repository.PersonOf(ctx, id)
}

func (b broken) CreateLead(ctx context.Context, id int64, at time.Time) error {
	return errors.Join(b.fails("CreateLead"), b.Repository.CreateLead(ctx, id, at))
}

func (b broken) SaveLead(ctx context.Context, l model.Lead) (bool, error) {
	if err := b.fails("SaveLead"); err != nil {
		return false, err
	}
	if b.w.overtaken {
		return false, nil
	}
	return b.Repository.SaveLead(ctx, l)
}

func (b broken) GetLead(ctx context.Context, id int64) (model.Lead, error) {
	if err := b.fails("GetLead"); err != nil {
		return model.Lead{}, err
	}
	return b.Repository.GetLead(ctx, id)
}

func (b broken) LastContact(ctx context.Context, id int64) (model.Lead, error) {
	if err := b.fails("LastContact"); err != nil {
		return model.Lead{}, err
	}
	return b.Repository.LastContact(ctx, id)
}

func (b broken) HoldPerson(ctx context.Context, id int64) error {
	return errors.Join(b.fails("HoldPerson"), b.Repository.HoldPerson(ctx, id))
}

func (b broken) DeleteGone(ctx context.Context) error {
	return errors.Join(b.fails("DeleteGone"), b.Repository.DeleteGone(ctx))
}

func (b broken) ForgetPerson(ctx context.Context, id int64) error {
	return errors.Join(b.fails("ForgetPerson"), b.Repository.ForgetPerson(ctx, id))
}

func (b broken) StartAlerts(ctx context.Context, at time.Time) (model.LeadAlert, bool, error) {
	if err := b.fails("StartAlerts"); err != nil {
		return model.LeadAlert{}, false, err
	}
	return b.Repository.StartAlerts(ctx, at)
}

func (b broken) ClaimAlert(ctx context.Context, was, next int64) (bool, error) {
	if err := b.fails("ClaimAlert"); err != nil {
		return false, err
	}
	return b.Repository.ClaimAlert(ctx, was, next)
}

func (b broken) ListTold(ctx context.Context) ([]model.LeadTold, error) {
	if err := b.fails("ListTold"); err != nil {
		return nil, err
	}
	return b.Repository.ListTold(ctx)
}

func (b broken) CreateTold(ctx context.Context, rows []model.LeadTold) error {
	if err := b.fails("CreateTold"); err != nil {
		return err
	}
	return b.Repository.CreateTold(ctx, rows)
}

func (b broken) DeleteTold(ctx context.Context, row model.LeadTold) error {
	return errors.Join(b.fails("DeleteTold"), b.Repository.DeleteTold(ctx, row))
}

func (b broken) GetKey(ctx context.Context) (string, error) {
	if err := b.fails("GetKey"); err != nil {
		return "", err
	}
	return b.Repository.GetKey(ctx)
}

func (b broken) CreateKey(ctx context.Context, sealed string, at time.Time) error {
	if err := b.fails("CreateKey"); err != nil {
		return err
	}
	return b.Repository.CreateKey(ctx, sealed, at)
}

func (b broken) ListUnsubscribed(ctx context.Context, hashes []string) (map[string]model.Unsubscribe, error) {
	if err := b.fails("ListUnsubscribed"); err != nil {
		return nil, err
	}
	return b.Repository.ListUnsubscribed(ctx, hashes)
}

func (b broken) ListAddresses(ctx context.Context) (map[int64]string, error) {
	if err := b.fails("ListAddresses"); err != nil {
		return nil, err
	}
	return b.Repository.ListAddresses(ctx)
}

func (b broken) CreateUnsubscribe(ctx context.Context, u model.Unsubscribe) (bool, error) {
	if err := b.fails("CreateUnsubscribe"); err != nil {
		return false, err
	}
	return b.Repository.CreateUnsubscribe(ctx, u)
}

func (b broken) DeleteUnsubscribe(ctx context.Context, hash string) (bool, error) {
	if err := b.fails("DeleteUnsubscribe"); err != nil {
		return false, err
	}
	return b.Repository.DeleteUnsubscribe(ctx, hash)
}

func (b broken) SaveOn(ctx context.Context, p model.MailPerson) error {
	return errors.Join(b.fails("SaveOn"), b.Repository.SaveOn(ctx, p))
}

func (b broken) SaveContact(ctx context.Context, p model.MailPerson) error {
	if err := b.fails("SaveContact"); err != nil {
		return err
	}
	return b.Repository.SaveContact(ctx, p)
}

func (b broken) BeginPeople(ctx context.Context, at time.Time) error {
	return errors.Join(b.fails("BeginPeople"), b.Repository.BeginPeople(ctx, at))
}

func (b broken) ListPeople(ctx context.Context, ids ...int64) (map[int64]model.MailPerson, error) {
	if err := b.fails("ListPeople"); err != nil {
		return nil, err
	}
	return b.Repository.ListPeople(ctx, ids...)
}

func (b broken) ListPersons(ctx context.Context, ids []int64) (map[int64]int64, error) {
	if err := b.fails("ListPersons"); err != nil {
		return nil, err
	}
	return b.Repository.ListPersons(ctx, ids)
}

func (b broken) ListFound(ctx context.Context, ids []int64) ([]model.LeadRow, error) {
	if err := b.fails("ListFound"); err != nil {
		return nil, err
	}
	return b.Repository.ListFound(ctx, ids)
}

func (b broken) ListFounded(ctx context.Context, ids []int64) ([]model.Founded, error) {
	if err := b.fails("ListFounded"); err != nil {
		return nil, err
	}
	return b.Repository.ListFounded(ctx, ids)
}

func (b broken) ListPeopleOf(ctx context.Context, emails []string) ([]int64, error) {
	if err := b.fails("ListPeopleOf"); err != nil {
		return nil, err
	}
	return b.Repository.ListPeopleOf(ctx, emails)
}

func (b broken) FindPeople(ctx context.Context, texts []string, most int) ([]int64, error) {
	if err := b.fails("FindPeople"); err != nil {
		return nil, err
	}
	return b.Repository.FindPeople(ctx, texts, most)
}

func (b broken) FindOrganizations(ctx context.Context, texts []string, most int) ([]int64, error) {
	if err := b.fails("FindOrganizations"); err != nil {
		return nil, err
	}
	return b.Repository.FindOrganizations(ctx, texts, most)
}

// world is a server with the list, and what it sent.
type world struct {
	*controller
	db     *gorm.DB
	params Params
	at     time.Time
	people map[int64]entity.Contact

	fails     string
	spares    int
	before    map[string]func()
	overtaken bool

	mu      sync.Mutex
	noMail  bool
	refuses error
	mails   []entity.Mail
	alerts  []entity.Mail
	counted []string
	// sending is what happens while an email goes out.
	sending func()
	// noCopy are the addresses that no copy reaches.
	noCopy map[string]error
	// unknown has nobody be able to say who people are, and sealed is the
	// server's key being another.
	unknown, sealed error
	// noNews are who turned AgentRQ's news off, and newsDown that nobody can say.
	noNews   []int64
	newsDown error
}

func start(t *testing.T) *world {
	t.Helper()
	db, err := columnstest.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "test.db")+"?_pragma=busy_timeout(10000)&_pragma=synchronous(OFF)"), &gorm.Config{Logger: logger.Discard, TranslateError: true})
	must(t, err)
	conns, err := db.DB()
	must(t, err)
	t.Cleanup(func() { _ = conns.Close() })
	must(t, addontest.Migrate(db), db.AutoMigrate(authn.AddOn.Models...), db.AutoMigrate(&model.Subscription{}, &model.Plan{}, &model.Consent{}, &model.Lead{}, &model.LeadTold{}, &model.LeadAlert{}, &model.Unsubscribe{}, &model.MailKey{}, &model.MailPerson{}),
		db.Create(&model.Plan{ID: entity.PlanFree, Name: "Early"}).Error)
	w := &world{db: db, at: now, before: map[string]func(){}, people: map[int64]entity.Contact{}}
	w.params = Params{
		Repository: broken{repository.New(func(context.Context) *gorm.DB { return db }), w},
		Now:        func() time.Time { return w.at }, Origin: "https://app.example", On: true,
		Billing: func(id int64) string { return fmt.Sprintf("https://app.example/plan/%d", id) },
		Setting: entity.FollowUp{Company: "Example Ltd", Address: "1 Example Street, Exampletown", ReplyTo: "help@example.com", AlertTo: "admin@example.com"},
		MailOn:  func() bool { return !w.noMail },
		Send: func(ctx context.Context, m entity.Mail) error {
			if w.sending != nil {
				w.sending()
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := w.noCopy[m.DeliverTo]; m.DeliverTo != "" && err != nil {
				return err
			}
			if w.refuses == nil {
				w.mails = append(w.mails, m)
			}
			return w.refuses
		},
		// As the server does it, near enough.
		Fill: func(text, name string) (string, error) {
			first, _, _ := strings.Cut(name, " ")
			text = strings.ReplaceAll(strings.ReplaceAll(text, "Hi {{name}}", strings.TrimSpace("Hi "+first)), "{{name}}", first)
			if strings.Contains(text, "{{") {
				return "", errors.New("no such placeholder")
			}
			return text, nil
		},
		Page: func(m entity.Mail) string { return m.Subject + "|" + m.Body + "|" + m.Footer + "|" + m.Unsubscribe },
		Alert: func(_ context.Context, m entity.Mail) error {
			w.mu.Lock()
			defer w.mu.Unlock()
			if w.refuses == nil {
				w.alerts = append(w.alerts, m)
			}
			return w.refuses
		},
		Contacts: func(_ context.Context, ids []int64) (map[int64]entity.Contact, error) {
			out := map[int64]entity.Contact{}
			for _, id := range ids {
				if p, ok := w.people[id]; ok {
					out[id] = p
				}
			}
			return out, w.unknown
		},
		NewsRefused: func(context.Context) ([]int64, error) { return w.noNews, w.newsDown },
		RefuseNews: func(_ context.Context, id int64) error {
			if w.newsDown == nil {
				w.noNews = append(w.noNews, id)
			}
			return w.newsDown
		},
		Called: authn.Called,
		Seal:   func(s string) (string, error) { return "sealed:" + s, w.sealed },
		Open:   func(s string) (string, error) { return strings.TrimPrefix(s, "sealed:"), w.sealed },
		Count:  func(_ context.Context, c addon.Count) { w.counted = append(w.counted, c.Action) },
		Every:  time.Millisecond, Grace: 5 * time.Second,
	}
	w.restart()
	return w
}

// restart is another server on the same database.
func (w *world) restart() { w.controller = New(w.params).(*controller) }

// organization makes one that user founded, called org <id>.
func (w *world) organization(t testing.TB, id, user int64, s model.Subscription) {
	t.Helper()
	account := user
	if _, known := w.people[user]; known {
		account = id + 1000
	}
	w.people[user] = entity.Contact{Name: fmt.Sprintf("Person %d", user), Email: fmt.Sprintf("p%d@example.com", user)}
	s.OrganizationID, s.CreatedAt, s.UpdatedAt = id, w.at, w.at
	must(t, w.db.Exec("INSERT INTO addon_authn_organizations (id, created_at, updated_at, name, plan) VALUES (?, ?, ?, ?, 1)", id, now, now, fmt.Sprintf("org %d", id)).Error,
		w.db.Exec("INSERT INTO addon_authn_members (id, created_at, organization_id, user_id, role, founded) VALUES (?, ?, ?, ?, 1, ?)", account, now, id, user, account != user).Error,
		w.db.Create(&s).Error)
	w.account(t, user)
}

// account is that of somebody called Person <id>.
func (w *world) account(t testing.TB, id int64) {
	t.Helper()
	w.people[id] = entity.Contact{Name: fmt.Sprintf("Person %d", id), Email: fmt.Sprintf("p%d@example.com", id)}
	must(t, w.db.Exec("INSERT INTO addon_authn_users (id, created_at, updated_at, email, name) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING", id, now, now, w.people[id].Email, w.people[id].Name).Error)
}

func (w *world) subscribes(t testing.TB, id int64) {
	t.Helper()
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = ?", model.StatusActive, id).Error)
}

func trial(ends time.Duration) model.Subscription {
	began, until := now.Add(-time.Hour), now.Add(ends)
	return model.Subscription{Status: model.StatusTrial, BeganAt: &began, PaidUntil: &until}
}

func ids(all []entity.Lead) []int64 {
	out := []int64{}
	for _, l := range all {
		out = append(out, l.OrganizationID)
	}
	return out
}

func TestList(t *testing.T) {
	w := start(t)
	if got, err := w.List(ctx, entity.LeadQuery{Page: 1}); err != nil || len(got.Leads) != 0 || got.Page != 1 || got.Count != 0 {
		t.Errorf("an empty list: %+v, %v", got, err)
	}
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.at = now.Add(time.Minute)
	w.organization(t, 11, 111, trial(2*day))
	w.organization(t, 12, 112, trial(30*day))
	w.organization(t, 13, 113, model.Subscription{Status: model.StatusFree})
	w.organization(t, 14, 114, model.Subscription{Status: model.StatusActive})
	// The server knows of an agentless 12, and nothing at all of 11.
	must(t, w.db.Exec("INSERT INTO telemetries (user_id, workspace_id, occurred_at, action, actor, client_id, sub_action_id) VALUES (112, 1, 1, 1, 1, 0, 0)").Error)
	w.people[112] = entity.Contact{Email: "p112@example.com"}

	got, err := w.List(ctx, entity.LeadQuery{Page: 1})
	must(t, err)
	if !slices.Equal(ids(got.Leads), []int64{10, 12, 11}) || got.Count != 3 || got.Free != 1 || got.FreeName != "Early" || got.Lacks != "" {
		t.Fatalf("listed %v of %+v", ids(got.Leads), got)
	}
	if got.Counts[entity.LeadNoPlan] != 1 || got.Counts[entity.LeadTrialEnds] != 1 || got.Counts[entity.LeadTrialIdle] != 1 || got.Counts[entity.LeadPayment] != 0 {
		t.Errorf("counted %v", got.Counts)
	}
	if l := got.Leads[0]; l.Organization != "org 10" || l.Name != "Person 110" || l.Email != "p110@example.com" || l.Unsubscribed {
		t.Errorf("the first is %+v", l)
	}
	if got, err := w.List(ctx, entity.LeadQuery{Page: 9, Reason: entity.LeadTrialIdle}); err != nil || !slices.Equal(ids(got.Leads), []int64{12}) || got.Count != 1 || got.Page != 1 || got.Counts[entity.LeadNoPlan] != 1 {
		t.Errorf("for one reason: %+v, %v", got, err)
	}

	// Whoever subscribes leaves.
	w.subscribes(t, 10)
	if got, err := w.List(ctx, entity.LeadQuery{Page: 1}); err != nil || slices.Contains(ids(got.Leads), 10) {
		t.Errorf("who subscribed is on it: %v, %v", ids(got.Leads), err)
	}
	for _, call := range []string{"ListRows", "ListAgents", "ListNames", "CountStatus", "PlanName"} {
		w.fails = call
		if _, err := w.List(ctx, entity.LeadQuery{Page: 1}); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.fails, w.unknown = "", down
	if _, err := w.List(ctx, entity.LeadQuery{Page: 1}); !errors.Is(err, down) {
		t.Errorf("the people: %v", err)
	}
}

func TestPages(t *testing.T) {
	w := start(t)
	for id := range int64(entity.LeadPage + 2) {
		w.organization(t, 100+id, 1000+id, model.Subscription{Status: model.StatusNone})
	}
	for page, want := range map[int]int{1: entity.LeadPage, 2: 2, 3: 2} {
		if got, err := w.List(ctx, entity.LeadQuery{Page: page}); err != nil || len(got.Leads) != want || got.Page != min(page, 2) || got.Count != entity.LeadPage+2 {
			t.Errorf("page %d: %d on page %d of %d, %v", page, len(got.Leads), got.Page, got.Count, err)
		}
	}
}

func TestSave(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	note, yes, no := " called <b>twice</b>\n", true, false
	l, err := w.Save(ctx, entity.LeadChange{OrganizationID: 10, AdminID: 5, Note: &note, Done: &yes, Contacted: true})
	if err != nil || l.Note != "called <b>twice</b>" || !l.Done() || l.DoneAdminID != 5 || !l.ContactedAt.Equal(now) || l.ContactedAdminID != 5 || l.Revision != 1 || l.Email != "p110@example.com" {
		t.Fatalf("saved %+v, %v", l, err)
	}
	if _, err := w.Save(ctx, entity.LeadChange{OrganizationID: 10, AdminID: 6, Note: new(string)}); !errors.Is(err, entity.ErrLeadChanged) {
		t.Errorf("over another's: %v", err)
	}
	if l, err := w.Save(ctx, entity.LeadChange{OrganizationID: 10, AdminID: 6, Done: &no, Revision: 1}); err != nil || l.Done() || l.DoneAdminID != 0 || l.Note != "called <b>twice</b>" || l.ContactedAdminID != 5 {
		t.Errorf("not done: %+v, %v", l, err)
	}
	long := strings.Repeat("n", entity.LeadNoteMost+1)
	var wrong entity.WrongError
	if _, err := w.Save(ctx, entity.LeadChange{OrganizationID: 10, Note: &long, Revision: 2}); !errors.As(err, &wrong) {
		t.Errorf("a long note: %v", err)
	}
	if _, err := w.Save(ctx, entity.LeadChange{OrganizationID: 99}); !errors.Is(err, entity.ErrNoLead) {
		t.Errorf("one that is not there: %v", err)
	}
	for _, call := range []string{"ListRows", "CreateLead", "GetLead", "SaveLead"} {
		w.fails = call
		if _, err := w.Save(ctx, entity.LeadChange{OrganizationID: 10, Revision: 2}); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.fails, w.overtaken = "", true
	if _, err := w.Save(ctx, entity.LeadChange{OrganizationID: 10, Revision: 2}); !errors.Is(err, entity.ErrLeadChanged) {
		t.Errorf("at the same moment: %v", err)
	}
	w.overtaken = false
	// The note is there once they come back.
	w.subscribes(t, 10)
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET status = ? WHERE organization_id = 10", model.StatusEnded).Error)
	if got, err := w.List(ctx, entity.LeadQuery{Page: 1}); err != nil || got.Leads[0].Note != "called <b>twice</b>" {
		t.Errorf("after a subscription: %+v, %v", got, err)
	}
}

func TestLetter(t *testing.T) {
	w := start(t)
	w.controller.Setting.Bcc = "copy@example.com"
	opened := now.Add(-time.Hour)
	over := opened.Add(time.Minute)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.organization(t, 11, 111, model.Subscription{Status: model.StatusNone, PayableUntil: &over})
	must(t, w.db.Exec("UPDATE addon_stripe_subscriptions SET created_at = ? WHERE organization_id = 11", now.Add(-day)).Error,
		w.db.Create(&model.Consent{CheckoutID: "c", OrganizationID: 11, UserID: 111, CreatedAt: opened}).Error)
	w.organization(t, 12, 112, trial(2*day))
	w.organization(t, 13, 113, trial(30*day))
	must(t, w.db.Exec("INSERT INTO telemetries (user_id, workspace_id, occurred_at, action, actor, client_id, sub_action_id) VALUES (113, 1, 1, 1, 1, 0, 0)").Error)
	for id, want := range map[int64]struct {
		subject, says string
	}{
		10: {"Can we help you choose a plan?", "See the plans: https://app.example/plan/10"},
		11: {"Did something go wrong with the payment?", "See the plans: https://app.example/plan/11"},
		12: {"Your trial ends soon: do you have any questions?", "ends on November 16, 2023."},
		13: {"Can we help you connect your first agent?", "Open AgentRQ: https://app.example/"},
	} {
		l, err := w.Letter(ctx, id, false)
		if err != nil || *l.Bcc != "copy@example.com" || l.Subject != want.subject || !strings.HasPrefix(l.Body, "Hi {{name}},\n\n") || !strings.Contains(l.Body, want.says) || !strings.Contains(l.Body, fmt.Sprintf("\"org %d\"", id)) || l.Check() != nil || !l.ContactedAt.IsZero() {
			t.Errorf("%d: %+v, %v", id, l, err)
		}
	}
	if _, err := w.Letter(ctx, 99, false); !errors.Is(err, entity.ErrNoLead) {
		t.Errorf("to nobody: %v", err)
	}
	w.fails = "LastContact"
	if _, err := w.Letter(ctx, 10, false); !errors.Is(err, down) {
		t.Errorf("last: %v", err)
	}
}

func TestPreview(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	l := entity.Letter{ID: 10, Subject: " Hello ", Body: "Hi,\r\n\r\nhow are you? "}
	got, err := w.Preview(ctx, l)
	if want := "Hello|Hi,\n\nhow are you?\n|Example Ltd, 1 Example Street, Exampletown. You get this email because you have an account on https://app.example.|https://app.example" + UnsubscribePath; err != nil || got != want {
		t.Errorf("got %q, %v", got, err)
	}
	var wrong entity.WrongError
	if _, err := w.Preview(ctx, entity.Letter{}); !errors.As(err, &wrong) {
		t.Errorf("an empty one: %v", err)
	}
	var off entity.ErrWriteOff
	if w.noMail = true; true {
		if _, err := w.Preview(ctx, l); !errors.As(err, &off) || !strings.Contains(off.Lacks, "sends no email") {
			t.Errorf("without a mail server: %v", err)
		}
	}
	w.noMail, w.controller.Setting.Company = false, ""
	if _, err := w.Preview(ctx, l); !errors.As(err, &off) || !strings.Contains(off.Lacks, "company") {
		t.Errorf("without a company: %v", err)
	}
	if _, err := w.Send(ctx, l); !errors.As(err, &off) || len(w.mails) != 0 {
		t.Errorf("sent without a company: %v", err)
	}
}

var hello = entity.Letter{ID: 10, AdminID: 5, Subject: "Hello", Body: "Hi,\n\nhow are you?"}

func TestSend(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.organization(t, 11, 110, model.Subscription{Status: model.StatusNone})
	gone, cancel := context.WithCancel(ctx)
	w.sending = cancel // whoever clicked closes the page
	got, err := w.Send(gone, hello)
	l := got.Lead
	if err != nil || len(got.NoCopy) != 0 || !l.ContactedAt.Equal(now) || l.ContactedAdminID != 5 || len(w.mails) != 1 || !slices.Equal(w.counted, []string{ActionSend}) {
		t.Fatalf("sent %+v, %v: %v", l, err, w.mails)
	}
	m := w.mails[0]
	if m.To != "p110@example.com" || m.Subject != "Hello" || m.Body != "Hi,\n\nhow are you?\n" || m.ReplyTo != "help@example.com" || !strings.HasPrefix(m.Footer, "Example Ltd, 1 Example Street") || !strings.HasPrefix(m.Unsubscribe, "https://app.example"+UnsubscribePath+"?token=") {
		t.Errorf("the email is %+v", m)
	}
	// A second click, also for another organization of theirs, sends nothing.
	again := hello
	again.ID = 11
	for _, l := range []entity.Letter{hello, again} {
		if _, err := w.Send(ctx, l); !errors.Is(err, entity.ErrContacted) || len(w.mails) != 1 {
			t.Errorf("a second time for %d: %v, %d emails", l.ID, err, len(w.mails))
		}
	}
	// Whoever saw that they were written to may do so again.
	w.at = now.Add(time.Hour)
	seen, err := w.Letter(ctx, 11, false)
	if err != nil || !seen.ContactedAt.Equal(now) || seen.ContactedAdminID != 5 {
		t.Errorf("another admin sees %+v, %v", seen, err)
	}
	again.ContactedAt = seen.ContactedAt
	if _, err := w.Send(ctx, again); err != nil || len(w.mails) != 2 {
		t.Errorf("again: %v", err)
	}
}

func TestSendRefuses(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	var wrong entity.WrongError
	if _, err := w.Send(ctx, entity.Letter{ID: 10}); !errors.As(err, &wrong) {
		t.Errorf("an empty one: %v", err)
	}
	if _, err := w.Send(ctx, entity.Letter{ID: 99, Subject: "s", Body: "b"}); !errors.Is(err, entity.ErrNoLead) {
		t.Errorf("to nobody: %v", err)
	}
	w.people[110] = entity.Contact{}
	if _, err := w.Send(ctx, hello); !errors.Is(err, entity.ErrNoLead) {
		t.Errorf("without an address: %v", err)
	}
	w.people[110] = entity.Contact{Email: "p110@example.com"}
	for _, call := range []string{"HoldPerson", "LastContact", "SaveLead"} {
		w.fails = call
		if _, err := w.Send(ctx, hello); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.fails = ""
	if l, err := w.Letter(ctx, 10, false); err != nil || !l.ContactedAt.IsZero() || len(w.mails) != 0 {
		t.Errorf("it is written down that one was sent: %+v, %v", l, err)
	}

	// What the mail server does not take was not sent, and can be tried again.
	w.refuses = down
	if _, err := w.Send(ctx, hello); !errors.Is(err, entity.ErrNotSent) {
		t.Errorf("a mail server that is down: %v", err)
	}
	if l, err := w.Letter(ctx, 10, false); err != nil || !l.ContactedAt.IsZero() {
		t.Errorf("it is written down as sent: %+v, %v", l, err)
	}
	// That it cannot be taken back is only logged.
	w.fails, w.spares = "SaveLead", 1
	if _, err := w.Send(ctx, hello); !errors.Is(err, entity.ErrNotSent) {
		t.Errorf("and the database too: %v", err)
	}

	// An email that went is never answered with an error.
	seen := hello
	seen.ContactedAt = now
	w.refuses, w.fails, w.spares = nil, "ListRows", 1
	w.at = now.Add(time.Hour)
	got, err := w.Send(ctx, seen)
	if l := got.Lead; err != nil || len(w.mails) != 1 || !l.ContactedAt.Equal(w.at) || l.ContactedAdminID != 5 {
		t.Errorf("read no more after: %+v, %v", got, err)
	}
}

// A mail server that answers nothing takes all the time there is, and what is
// written down of the email is put right all the same.
func TestSendTimesOut(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	was := mailTime
	t.Cleanup(func() { mailTime = was })
	mailTime = 20 * time.Millisecond
	w.sending = func() { time.Sleep(2 * mailTime) }
	if _, err := w.Send(ctx, hello); !errors.Is(err, entity.ErrNotSent) {
		t.Errorf("answered %v", err)
	}
	if l, err := w.Letter(ctx, 10, false); err != nil || !l.ContactedAt.IsZero() {
		t.Errorf("it is written down as sent: %+v, %v", l, err)
	}
}

// One that may have gone stays written down, so that the next one is warned of.
func TestMaybeSent(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.refuses = errors.Join(entity.ErrMaybeSent, down)
	if _, err := w.Send(ctx, hello); !errors.Is(err, entity.ErrMaybeSent) {
		t.Errorf("answered %v", err)
	}
	w.refuses = nil
	if _, err := w.Send(ctx, hello); !errors.Is(err, entity.ErrContacted) || len(w.mails) != 0 {
		t.Errorf("sent again: %v", err)
	}
	if l, err := w.Letter(ctx, 10, false); err != nil || !l.ContactedAt.Equal(now) {
		t.Errorf("nobody is told: %+v, %v", l, err)
	}
}

func TestReason(t *testing.T) {
	for want, err := range map[string]error{
		"invalid": entity.WrongError{}, "off": entity.ErrWriteOff{}, "not_listed": entity.ErrNoLead, "unsubscribed": entity.ErrUnsubscribed,
		"contacted_since": entity.ErrContacted, "mail_server": entity.ErrNotSent, "unclear": entity.ErrMaybeSent, "error": down,
	} {
		if got := reason(err); got != want {
			t.Errorf("%v is %q, want %q", err, got, want)
		}
	}
}

// token is the one in the link of the last email.
func (w *world) token(t testing.TB) string {
	t.Helper()
	link, err := url.Parse(w.mails[len(w.mails)-1].Unsubscribe)
	must(t, err)
	return link.Query().Get("token")
}

func TestUnsubscribe(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	w.organization(t, 11, 110, model.Subscription{Status: model.StatusNone})
	// Before the first email there is no link of ours.
	if err := w.KnowsLink(ctx, "AAAA"); !errors.Is(err, entity.ErrBadLink) {
		t.Errorf("before the first: %v", err)
	}
	_, err := w.Send(ctx, hello)
	must(t, err)
	token := w.token(t)
	if raw, _ := base64.RawURLEncoding.DecodeString(token); strings.Contains(string(raw), "p110") || len(raw) != 48 {
		t.Errorf("the link says who it is: %q", raw)
	}
	flipped := "A" + token[1:]
	if token[0] == 'A' {
		flipped = "B" + token[1:]
	}
	for _, bad := range []string{"", "no token", token[:20], flipped, token + "AAAA"} {
		if err := errors.Join(w.KnowsLink(ctx, bad), w.Unsubscribe(ctx, bad)); !errors.Is(err, entity.ErrBadLink) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// To open it changes nothing.
	must(t, w.KnowsLink(ctx, token))
	if got, err := w.List(ctx, entity.LeadQuery{Page: 1}); err != nil || got.Leads[0].Unsubscribed {
		t.Errorf("opening it unsubscribed them: %v", err)
	}
	// Another server knows the link too, and a second click is fine.
	w.restart()
	must(t, w.Unsubscribe(ctx, token), w.Unsubscribe(ctx, token))
	if !slices.Equal(w.counted, []string{ActionSend, ActionUnsubscribe}) {
		t.Errorf("counted %v", w.counted)
	}
	// For every organization of theirs, and however the address is written.
	w.people[110] = entity.Contact{Email: "P110@Example.com"}
	got, err := w.List(ctx, entity.LeadQuery{Page: 1})
	must(t, err)
	if len(got.Leads) != 2 || !got.Leads[0].Unsubscribed || !got.Leads[1].Unsubscribed {
		t.Errorf("listed %+v", got.Leads)
	}
	// Nor after the account was deleted and somebody signed up with it again.
	must(t, w.db.Exec("DELETE FROM addon_authn_members").Error, Forget(ctx, w.Repository, 110))
	w.organization(t, 20, 220, model.Subscription{Status: model.StatusNone})
	w.people[220] = entity.Contact{Email: "p110@example.com"}
	to := hello
	to.ID = 20
	if _, err := w.Send(ctx, to); !errors.Is(err, entity.ErrUnsubscribed) || len(w.mails) != 1 {
		t.Errorf("written to all the same: %v", err)
	}
	if l, err := w.Letter(ctx, 20, false); err != nil || !l.Unsubscribed {
		t.Errorf("an admin sees %+v, %v", l, err)
	}
	var rows []model.Unsubscribe
	if must(t, w.db.Find(&rows).Error); len(rows) != 1 || strings.Contains(rows[0].Hash, "@") || len(rows[0].Hash) != 64 {
		t.Errorf("kept %+v", rows)
	}
	for _, call := range []string{"CreateUnsubscribe", "ListUnsubscribed"} {
		w.fails = call
		if err := w.Unsubscribe(ctx, token); call == "CreateUnsubscribe" && !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
		if _, err := w.Send(ctx, to); call == "ListUnsubscribed" && !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
}

// Without the key nobody knows who unsubscribed, and nobody is written to.
func TestKey(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	for call, spares := range map[string]int{"GetKey": 0, "CreateKey": 0} {
		w.fails, w.spares = call, spares
		if _, err := w.Send(ctx, hello); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.fails = ""
	w.sealed = down
	if _, err := w.Send(ctx, hello); !errors.Is(err, down) {
		t.Errorf("sealing: %v", err)
	}
	w.sealed, w.fails, w.spares = nil, "GetKey", 1
	if _, err := w.Send(ctx, hello); !errors.Is(err, down) {
		t.Errorf("reading it back: %v", err)
	}
	// There is one now, which cannot be opened.
	w.fails, w.sealed = "", down
	if _, err := w.Send(ctx, hello); !errors.Is(err, down) || len(w.mails) != 0 {
		t.Errorf("opening: %v", err)
	}
	if _, err := w.List(ctx, entity.LeadQuery{Page: 1}); !errors.Is(err, down) {
		t.Errorf("the list: %v", err)
	}
	if err := w.KnowsLink(ctx, "AAAA"); !errors.Is(err, down) {
		t.Errorf("a link: %v", err)
	}
	// Two servers that begin at once share the one that was first.
	w.sealed = nil
	must(t, w.db.Exec("DELETE FROM addon_stripe_mail_keys").Error)
	w.restart()
	w.before["CreateKey"] = func() {
		must(t, w.db.Create(&model.MailKey{ID: model.MailKeyID, CreatedAt: now, Secret: "sealed:theirs"}).Error)
	}
	if key, err := w.secret(ctx, true); err != nil || key != "theirs" {
		t.Errorf("the key is %q, %v", key, err)
	}
}

func TestExport(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	if got, err := w.Export(ctx, 110); err != nil || len(got.Leads) != 0 || !got.UnsubscribedAt.IsZero() {
		t.Errorf("of somebody nothing is kept of: %+v, %v", got, err)
	}
	note := "called"
	_, err := w.Save(ctx, entity.LeadChange{OrganizationID: 10, AdminID: 5, Note: &note})
	must(t, err)
	_, err = w.Send(ctx, hello)
	must(t, err, w.Unsubscribe(ctx, w.token(t)))
	w.subscribes(t, 10)
	if got, err := w.Export(ctx, 110); err != nil || len(got.Leads) != 1 || got.Leads[0].Note != "called" || !got.Leads[0].ContactedAt.Equal(now) || !got.UnsubscribedAt.Equal(now) {
		t.Errorf("exported %+v, %v", got, err)
	}
	if got, err := w.Export(ctx, 999); err != nil || len(got.Leads) != 0 {
		t.Errorf("of nobody: %+v, %v", got, err)
	}
	for _, call := range []string{"ListKept", "PersonOf", "ListUnsubscribed"} {
		w.fails = call
		if _, err := w.Export(ctx, 110); !errors.Is(err, down) {
			t.Errorf("%s: %v", call, err)
		}
	}
	w.fails, w.unknown = "", down
	if _, err := w.Export(ctx, 110); !errors.Is(err, down) {
		t.Errorf("the address: %v", err)
	}
}

func TestForget(t *testing.T) {
	w := start(t)
	w.organization(t, 10, 110, model.Subscription{Status: model.StatusNone})
	_, err := w.Send(ctx, hello)
	must(t, err)
	must(t, w.db.Exec("UPDATE addon_authn_organizations SET deleted_at = ? WHERE id = 10", now).Error)
	w.fails = "ForgetPerson"
	if err := Forget(ctx, w.Repository, 110); !errors.Is(err, down) {
		t.Error(err)
	}
	w.fails = ""
	must(t, OrganizationGone(ctx, w.Repository))
	if l, err := w.Repository.GetLead(ctx, 10); err != nil || l.OrganizationID != 0 {
		t.Errorf("kept %+v, %v", l, err)
	}
}
