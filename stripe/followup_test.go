// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripe

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"
	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/stripe/internal/controller/followup"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/addon/servertest"
)

// mailbox is a mail server of the test's own, on this machine: nothing it takes
// goes any further.
type mailbox struct {
	port  int
	mu    sync.Mutex
	mails []string
	// hangsUp has it take an email and say nothing of it.
	hangsUp atomic.Bool
}

func newMailbox(t *testing.T) *mailbox {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = l.Close() })
	m := &mailbox{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go m.talk(conn)
		}
	}()
	return m
}

func (m *mailbox) talk(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	in := bufio.NewReader(conn)
	say := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
	say("220 test")
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		switch verb, _, _ := strings.Cut(strings.TrimSpace(line), " "); strings.ToUpper(verb) {
		case "EHLO":
			say("250-test\r\n250 AUTH PLAIN")
		case "AUTH":
			say("235 ok")
		case "DATA":
			say("354 go on")
			var text strings.Builder
			for line, err = in.ReadString('\n'); err == nil && line != ".\r\n"; line, err = in.ReadString('\n') {
				text.WriteString(line)
			}
			m.mu.Lock()
			m.mails = append(m.mails, text.String())
			m.mu.Unlock()
			if m.hangsUp.Load() {
				return
			}
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (m *mailbox) got() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.mails...)
}

// open asks the server as somebody who is not signed in.
func open(s *servertest.Server, method, path, body string) (int, string) {
	rq := httptest.NewRequest(method, "http://localhost:3000"+path, strings.NewReader(body))
	if body != "" {
		rq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	rc := httptest.NewRecorder()
	s.ServeHTTP(rc, rq)
	return rc.Code, rc.Body.String()
}

// An admin writes to Ada, who has no plan. She unsubscribes, which outlives her
// account.
// contacted is when the person was last written to, as the next email says it saw.
func contacted(t *testing.T, s *servertest.Server, path string) string {
	t.Helper()
	var l struct{ ContactedAt string }
	_, body := s.CallAdmin("GET", path+"/letter", "")
	must(t, json.Unmarshal([]byte(body), &l))
	return l.ContactedAt
}

func TestFollowingUp(t *testing.T) {
	t.Cleanup(func() { following = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		box := newMailbox(t)
		config["smtp"] = fmt.Sprintf("enabled: true\nhost: 127.0.0.1\nport: %d\nusername: u\npassword: p\nfrom: no-reply@example.com\n", box.port)
		following = ""
		s := start(t, config, true, stripetest.Key)
		comes(t, s, ada, "Ada")
		// Off for everybody who does not turn it on.
		if status, _ := s.CallAdmin("GET", "/addons/stripe/follow-up", ""); status != 404 {
			t.Errorf("it is on by itself: %d", status)
		}

		following = "followUp: true\nfollowUpReplyTo: help@example.com\nfollowUpCompany: Example Ltd\nfollowUpAddress: 1 Example Street\n"
		s = start(t, config, true, stripetest.Key)
		if status, body := s.Call(ada, "GET", "/addons/stripe/follow-up", ""); status == 200 {
			t.Errorf("who is no admin reads it: %s", body)
		}
		var list struct {
			Lacks         string
			Organizations []struct {
				ID, Name, Email string
				Unsubscribed    bool
			}
		}
		read := func() {
			t.Helper()
			list.Organizations = nil
			status, body := s.CallAdmin("GET", "/addons/stripe/follow-up", "")
			if must(t, json.Unmarshal([]byte(body), &list)); status != 200 {
				t.Fatalf("%d %s", status, body)
			}
		}
		if read(); len(list.Organizations) != 1 || list.Organizations[0].Name != "Ada" || list.Lacks != "" {
			t.Fatalf("listed %+v", list)
		}
		lead := list.Organizations[0]
		path := "/addons/stripe/follow-up/" + lead.ID
		if status, body := s.CallAdmin("PUT", path, `{"note":"a secret note"}`); status != 200 || !strings.Contains(body, "a secret note") {
			t.Errorf("the note: %d %s", status, body)
		}
		if status, body := s.CallAdmin("GET", path+"/letter", ""); status != 200 || !strings.Contains(body, "/settings?tab=addon-stripe-billing\\u0026organization="+lead.ID) {
			t.Errorf("the words to begin with: %d %s", status, body)
		}
		const letter = `{"subject":"A private subject","body":"Hi,\n\na private question"}`
		if status, body := s.CallAdmin("POST", path+"/letter/preview", letter); status != 200 || !strings.Contains(body, "a private question") || !strings.Contains(body, "Example Ltd, 1 Example Street") || strings.Contains(body, "token=") {
			t.Errorf("the preview: %d %s", status, body)
		}
		if len(box.got()) != 0 {
			t.Error("something was sent without a click on Send")
		}
		if status, body := s.CallAdmin("POST", path+"/letter", letter); status != 200 || strings.Contains(body, `"contactedAt":null`) {
			t.Fatalf("sent: %d %s", status, body)
		}
		// A mail server that hangs up at the end may have it.
		box.hangsUp.Store(true)
		if status, body := s.CallAdmin("POST", path+"/letter", `{"subject":"A private subject","body":"b","contactedAt":"`+contacted(t, s, path)+`"}`); status != 409 || !strings.Contains(body, "may have been sent") {
			t.Errorf("the mail server hung up: %d %s", status, body)
		}
		box.hangsUp.Store(false)
		box.mu.Lock()
		box.mails = box.mails[:1]
		box.mu.Unlock()
		if status, body := s.CallAdmin("POST", path+"/letter", letter); status != 409 || len(box.got()) != 1 {
			t.Errorf("a second click: %d %s, %d emails", status, body, len(box.got()))
		}
		sent, err := mail.ReadMessage(strings.NewReader(box.got()[0]))
		must(t, err)
		link := strings.Trim(sent.Header.Get("List-Unsubscribe"), "<>")
		if !strings.Contains(sent.Header.Get("To"), lead.Email) || !strings.Contains(sent.Header.Get("Reply-To"), "help@example.com") || sent.Header.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" || strings.Contains(link, "ada") {
			t.Errorf("the headers are %v", sent.Header)
		}
		_, at, ok := strings.Cut(link, "/api/")
		if !ok {
			t.Fatalf("no link: %q", link)
		}

		// The link alone asks, and the button or the mail program does it.
		if status, body := open(s, "GET", "/api/"+at, ""); status != 200 || !strings.Contains(body, "Unsubscribe from these emails?") {
			t.Errorf("opened: %d %s", status, body)
		}
		if read(); list.Organizations[0].Unsubscribed {
			t.Error("opening the link unsubscribed her")
		}
		if status, body := open(s, "POST", "/api/"+at+"x", ""); status != 404 {
			t.Errorf("another link: %d %s", status, body)
		}
		// Also on a server where nobody follows up any more.
		following = ""
		s = start(t, config, true, stripetest.Key)
		if status, body := open(s, "POST", "/api/"+at, "List-Unsubscribe=One-Click"); status != 200 || !strings.Contains(body, "You are unsubscribed") {
			t.Errorf("unsubscribed: %d %s", status, body)
		}
		following = "followUp: true\nfollowUpReplyTo: help@example.com\nfollowUpCompany: Example Ltd\nfollowUpAddress: 1 Example Street\n"
		s = start(t, config, true, stripetest.Key)
		if read(); !list.Organizations[0].Unsubscribed {
			t.Error("an admin does not see it")
		}

		// Her export has it, and an import leaves it out.
		status, file := accountdatatest.Export(s, ada)
		if section := string(accountdatatest.Section(file, "stripe")); status != 200 || !strings.Contains(section, "a secret note") || !strings.Contains(section, "unsubscribedAt") {
			t.Errorf("exported %d %s", status, section)
		}

		// The log says who did what, without the text and without the address.
		actions := map[string]bool{}
		for _, line := range s.Log() {
			action, _ := line["action"].(string)
			if !strings.Contains(action, "follow_up") {
				continue
			}
			actions[action] = true
			if text, _ := json.Marshal(line); regexp.MustCompile("secret note|private|" + regexp.QuoteMeta(lead.Email)).Match(text) {
				t.Errorf("the log says too much: %s", text)
			}
		}
		if !actions[string(followup.AuditList)] {
			t.Errorf("logged %v", actions)
		}

		// Her account goes, with all but that she wants no such emails.
		must(t, s.DB().Transaction(func(tx *gorm.DB) error {
			return errors.Join(tx.Exec("UPDATE addon_authn_organizations SET deleted_at = ?", time.Now()).Error, AddOn.Hooks.AccountDeleted(tx, ada, time.Now()))
		}))
		for table, want := range map[string]int64{"addon_stripe_leads": 0, "addon_stripe_unsubscribes": 1} {
			var n int64
			if must(t, s.DB().Table(table).Count(&n).Error); n != want {
				t.Errorf("%d rows of %s, want %d", n, table, want)
			}
		}
	})
}

// A lead names an account, which moves with its id.
func TestAccountIDResetOfALead(t *testing.T) {
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		s, now := start(t, config, false, ""), time.Now()
		must(t, s.DB().Create(&model.Lead{OrganizationID: 1, CreatedAt: now, UpdatedAt: now, ContactedAt: &now, ContactedUserID: ada}).Error,
			s.DB().Transaction(func(tx *gorm.DB) error { return AddOn.Hooks.AccountIDReset(tx, ada, bob) }))
		var l model.Lead
		if must(t, s.DB().First(&l).Error); l.ContactedUserID != bob {
			t.Errorf("it is %s's", monoflake.ID(l.ContactedUserID))
		}
	})
}

type exporter struct {
	followup.Controller
	err error
}

func (e exporter) Export(context.Context, int64) (entity.LeadExport, error) {
	return entity.LeadExport{}, e.err
}

func TestAccountData(t *testing.T) {
	down := errors.New("down")
	if _, err := accountData(exporter{err: down}).Export(t.Context(), ada); !errors.Is(err, down) {
		t.Errorf("an export that cannot be read: %v", err)
	}
	d := accountData(exporter{})
	if got, err := d.Export(t.Context(), ada); err != nil || got != nil {
		t.Errorf("of nothing: %s, %v", got, err)
	}
	if got, err := d.Write(nil, addon.AccountDataImport{}); err != nil || len(got.Skipped) != 1 {
		t.Errorf("imported %+v, %v", got, err)
	}
	if got := (config{FollowUpAlertsTo: "ada@example.com"}).followUp(); got.AlertTo != "" {
		t.Error("somebody is told though that is off")
	}
	if got := (config{FollowUpAlerts: true, FollowUpAlertsTo: "ada@example.com"}).followUp(); got.AlertTo != "ada@example.com" {
		t.Error("nobody is told")
	}
}
