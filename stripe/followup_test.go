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
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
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
	"github.com/agentrq/agentrq/backend/audit"
)

// mailbox is a mail server of the test's own, on this machine: nothing it takes
// goes any further.
type mailbox struct {
	port  int
	mu    sync.Mutex
	mails []string
	// to are who each of them was for, as the mail server was told.
	to []string
	// refuses is whom it takes no email for.
	refuses string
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
	to := ""
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			return
		}
		switch verb, rest, _ := strings.Cut(strings.TrimSpace(line), " "); strings.ToUpper(verb) {
		case "RCPT":
			to = strings.Trim(strings.TrimPrefix(strings.ToUpper(rest), "TO:"), "<> ")
			if m.refuses != "" && strings.EqualFold(to, m.refuses) {
				say("550 no such mailbox")
				continue
			}
			say("250 ok")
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
			m.mails, m.to = append(m.mails, text.String()), append(m.to, strings.ToLower(to))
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

// contacted is when the person was last written to, as the next email says it saw.
func contacted(t *testing.T, s *servertest.Server, path string) string {
	t.Helper()
	var l struct{ ContactedAt string }
	_, body := s.CallAdmin("GET", path+"/letter", "")
	must(t, json.Unmarshal([]byte(body), &l))
	return l.ContactedAt
}

// An admin writes to Ada, who has no plan. She unsubscribes, which outlives her
// account.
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

const setUp = "followUp: true\nfollowUpReplyTo: help@example.com\nfollowUpCompany: Example Ltd\nfollowUpAddress: 1 Example Street\n"

// A copy goes to others, which the person does not see, and what they chose in
// their settings holds.
func TestCopiesAndPreference(t *testing.T) {
	t.Cleanup(func() { following = "" })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		box := newMailbox(t)
		box.refuses = "away@example.com"
		config["smtp"] = fmt.Sprintf("enabled: true\nhost: 127.0.0.1\nport: %d\nusername: u\npassword: p\nfrom: no-reply@example.com\n", box.port)
		following = ""
		s := start(t, config, true, stripetest.Key)
		comes(t, s, ada, "Ada")
		comes(t, s, bob, "Bob")
		// None of it shows while nobody follows up.
		switched := func(who int64) string {
			_, body := s.Call(who, "GET", "/account/settings", "")
			return regexp.MustCompile(`"news":"(on|off)"|"newsToAll":true`).FindAllString(body, -1)[0] + fmt.Sprint(strings.Contains(body, `"newsToAll":true`))
		}
		if got := switched(ada); got != `"news":"off"false` {
			t.Errorf("the news is %s", got)
		}
		if _, body := s.CallAdmin("GET", "/email/mailings", ""); strings.Contains(body, "newsLacks") {
			t.Errorf("news waits for a setting of ours: %s", body)
		}
		// Bob turns the news on, and off: a no from before there were our emails.
		for _, news := range []string{"on", "off"} {
			if status, body := s.Call(bob, "PUT", "/account/settings", `{"email":{"news":"`+news+`"}}`); status != 200 {
				t.Errorf("turned %s: %d %s", news, status, body)
			}
		}
		if _, body := open(s, "GET", "/api/v1/public/addons/stripe/emails", ""); body != `{"offered":false}` {
			t.Errorf("who signs up is told of it: %s", body)
		}

		// On, and without the company's address no news goes out.
		following = "followUp: true\nfollowUpReplyTo: help@example.com\nfollowUpCompany: Example Ltd\n"
		s = start(t, config, true, stripetest.Key)
		if _, body := s.CallAdmin("GET", "/email/mailings", ""); !strings.Contains(body, `"newsLacks":"News cannot be sent yet. Set its postal address under Config, and restart the server."`) {
			t.Errorf("no word of what is missing: %s", body)
		}
		if got := switched(ada); got != `"news":"off"false` {
			t.Errorf("the news is %s", got)
		}

		following = setUp + "followUpBcc: copy@example.com, away@example.com\n"
		s = start(t, config, true, stripetest.Key)
		if _, body := open(s, "GET", "/api/v1/public/addons/stripe/emails", ""); body != `{"offered":true}` {
			t.Errorf("who signs up is told nothing: %s", body)
		}
		must(t, s.DB().Exec("UPDATE addon_authn_users SET name = 'Ada Example' WHERE id = ?", ada).Error,
			s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = ?", model.StatusActive).Error)
		me := monoflake.ID(ada).String()
		var found struct {
			Organizations []struct{ ID, Email, Standing string }
			Missing       []string
		}
		status, body := s.CallAdmin("POST", "/addons/stripe/follow-up/search", `{"text":"`+me+` 0000000001A"}`)
		if must(t, json.Unmarshal([]byte(body), &found)); status != 200 || len(found.Organizations) != 1 || found.Organizations[0].Standing != "subscribed" || len(found.Missing) != 1 {
			t.Fatalf("found %d %s", status, body)
		}
		if status, _ := s.Call(ada, "POST", "/addons/stripe/follow-up/search", `{"text":"bob"}`); status == 200 {
			t.Error("who is no admin searches")
		}
		path, email := "/addons/stripe/follow-up/"+found.Organizations[0].ID, found.Organizations[0].Email
		const letter = `{"subject":"For {{name}}","body":"Hi {{name}},\n\na question","found":true}`
		status, body = s.CallAdmin("POST", path+"/letter", letter)
		if status != 200 || !strings.Contains(body, `"noCopy":["away@example.com"]`) || len(box.got()) != 2 {
			t.Fatalf("sent %d %s, %d emails", status, body, len(box.got()))
		}
		theirs, copied := box.got()[0], box.got()[1]
		if box.to[0] != strings.ToLower(email) || box.to[1] != "copy@example.com" {
			t.Errorf("they went to %v", box.to)
		}
		// The word by itself may be in the random mark between the parts.
		bcc := regexp.MustCompile(`(?im)^bcc:`)
		if bcc.MatchString(theirs) || strings.Contains(theirs, "copy@") || strings.Contains(theirs, "away@") || !strings.Contains(theirs, "List-Unsubscribe") || !strings.Contains(theirs, "Hi Ada,") || !strings.Contains(theirs, "For Ada") {
			t.Errorf("theirs is\n%s", theirs)
		}
		if strings.Contains(copied, "nsubscribe") || strings.Contains(copied, "token=") || bcc.MatchString(copied) || !strings.Contains(copied, "Hi Ada,") {
			t.Errorf("the copy is\n%s", copied)
		}
		if m, err := mail.ReadMessage(strings.NewReader(copied)); err != nil || !strings.Contains(m.Header.Get("To"), email) {
			t.Errorf("the copy is to %v, %v", m, err)
		}
		// It went, and is not sent again for the copy that did not.
		if status, _ := s.CallAdmin("POST", path+"/letter", letter); status != 409 || len(box.got()) != 2 {
			t.Errorf("sent again: %d, %d emails", status, len(box.got()))
		}
		if status, body := s.CallAdmin("POST", path+"/letter/preview", `{"subject":"s","body":"Hi {{firstname}},","found":true}`); status != 400 || !strings.Contains(body, "{{firstname}} is not known") || !strings.Contains(body, `"field":"body"`) {
			t.Errorf("another placeholder: %d %s", status, body)
		}

		// Her own setting, which an admin turns off only.
		if got, no := switched(ada), switched(bob); got != `"news":"on"true` || no != `"news":"off"true` {
			t.Errorf("at first %s, and who had said no %s", got, no)
		}
		if _, body := s.CallAdmin("GET", "/email/mailings", ""); !strings.Contains(body, `"newsRecipients":1,"newsToAll":true`) {
			t.Errorf("news would go to %s", body)
		}
		if status, body := s.CallAdmin("POST", "/addons/stripe/follow-up/unsubscribe", `{"id":"`+found.Organizations[0].ID+`"}`); status != 200 {
			t.Errorf("an admin: %d %s", status, body)
		}
		if got := switched(ada); got != `"news":"off"true` {
			t.Errorf("after an admin %s", got)
		}
		if _, body := s.CallAdmin("GET", "/email/mailings", ""); !strings.Contains(body, `"newsRecipients":0,`) {
			t.Errorf("news would go to %s", body)
		}
		// Without a plan nothing else works, and this does.
		must(t, s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = ?", model.StatusNone).Error)
		if status, body := s.Call(ada, "PUT", "/account/settings", `{"email":{"news":"on"}}`); status != 200 || switched(ada) != `"news":"on"true` {
			t.Errorf("on again %d %s", status, body)
		}
		_, file := accountdatatest.Export(s, ada)
		if section := string(accountdatatest.Section(file, "stripe")); !strings.Contains(section, `"turnedOffBy":"admin"`) || !strings.Contains(section, "turnedOnAt") {
			t.Errorf("exported %s", section)
		}

		// A news email reaches her, who never turned the news on by itself, and not
		// Bob. Its link ends ours too.
		about := func(mail, subject string) bool { return strings.Contains(mail, "\nSubject: "+subject+"\r\n") }
		// The server tells her of the export by an email of its own, in its time.
		eventually(t, "she is told of the export", func() bool {
			mails := box.got()
			return about(mails[len(mails)-1], "Your AgentRQ data was downloaded")
		})
		had := len(box.got())
		var tested struct{ ID string }
		_, body = s.CallAdmin("POST", "/email/mailings/test", `{"kind":"news","subject":"What is new","body":"Something is.","to":"admin@example.com"}`)
		if must(t, json.Unmarshal([]byte(body), &tested)); tested.ID == "" {
			t.Fatalf("no test went out: %s", body)
		}
		if status, body := s.CallAdmin("POST", "/email/mailings/"+tested.ID+"/send", ""); status != 200 || !strings.Contains(body, `"recipients":1`) {
			t.Fatalf("the news: %d %s", status, body)
		}
		for until := time.Now().Add(20 * time.Second); len(box.got()) < had+2 && time.Now().Before(until); {
			time.Sleep(20 * time.Millisecond)
		}
		// The test goes out before the news can be started.
		if mails := box.got()[had:]; len(mails) != 2 || box.to[had] != "admin@example.com" || box.to[had+1] != strings.ToLower(email) || !about(mails[0], "What is new") || !about(mails[1], "What is new") {
			t.Fatalf("the news went to %v: %q", box.to[had:], mails)
		}
		news, err := mail.ReadMessage(strings.NewReader(box.got()[had+1]))
		must(t, err)
		if !strings.Contains(box.got()[had+1], "Example Ltd, 1 Example Street. You get this email because") {
			t.Errorf("the news names nobody: %s", box.got()[had+1])
		}
		_, link, _ := strings.Cut(strings.Trim(news.Header.Get("List-Unsubscribe"), "<>"), "http://localhost:3000")
		if status, _ := open(s, "POST", link, "List-Unsubscribe=One-Click"); status != 200 || switched(ada) != `"news":"off"true` {
			t.Errorf("the link of the news: %d, %s", status, switched(ada))
		}
		if status, body := s.CallAdmin("GET", path+"/letter?found=1", ""); status != 200 || !strings.Contains(body, `"unsubscribed":true`) {
			t.Errorf("after the link of the news she can be written to: %d %s", status, body)
		}
		if len(box.got()) != had+2 || slices.Contains(box.to, "bob@example.com") {
			t.Errorf("who had said no got an email: %v", box.to)
		}

		actions := map[string]bool{}
		for _, line := range s.Log() {
			if action, _ := line["action"].(string); strings.Contains(action, "follow_up") {
				actions[action] = true
				if text, _ := json.Marshal(line); regexp.MustCompile("(?i)a question|@example").Match(text) {
					t.Errorf("the log says too much: %s", text)
				}
			}
		}
		for _, a := range []audit.Action{followup.AuditSearch, followup.AuditSend, followup.AuditCopy, followup.AuditTakeOff, followup.AuditSubscribe} {
			if !actions[string(a)] {
				t.Errorf("%s is not in the log", a)
			}
		}

		// With a plan on sale her account is closed, and the choice is still hers.
		must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error, s.DB().Exec("UPDATE addon_stripe_subscriptions SET status = ?", model.StatusNone).Error)
		s = start(t, config, true, stripetest.Key)
		if status, _ := s.Call(ada, "GET", "/workspaces", ""); status != 403 {
			t.Errorf("her account is open: %d", status)
		}
		if status, body := s.Call(ada, "PUT", "/account/settings", `{"email":{"news":"on"}}`); status != 200 || switched(ada) != `"news":"on"true` {
			t.Errorf("closed, she cannot turn them on: %d %s", status, body)
		}
	})
}

// idp signs in whoever comes as the address it is.
type idp string

func (p idp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/authorize":
		q := r.URL.Query()
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {"c"}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	case "/token":
		_, _ = io.WriteString(w, `{"access_token":"t","token_type":"Bearer"}`)
	default:
		_, _ = fmt.Fprintf(w, `{"sub":%q,"email":%q,"email_verified":true,"name":"Carol Example"}`, string(p), string(p))
	}
}

// Whoever signs up is on the list from their first page on, whatever they do
// next.
func TestWhoSignsUpIsListed(t *testing.T) {
	t.Cleanup(func() { following, pretended = "", nil })
	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		following, pretended = "followUp: true\n", map[string]http.Handler{"idp.example": idp("carol@example.com")}
		config["auth"] = `oauth2Providers: [{id: idp, name: Example ID, clientId: a, clientSecret: b, authUrl: "https://idp.example/authorize", tokenUrl: "https://idp.example/token", userInfoUrl: "https://idp.example/userinfo", scopes: [openid, email]}]`
		s := start(t, config, true, stripetest.Key)
		listed := func() bool {
			status, body := s.CallAdmin("GET", "/addons/stripe/follow-up", "")
			return status == 200 && strings.Contains(body, `"email":"carol@example.com"`) && strings.Contains(body, `"reason":"noPlan"`)
		}
		if listed() {
			t.Fatal("she is there before she came")
		}
		browser := s.Browser()
		for _, path := range []string{"/auth/oauth2/idp/login", "/auth/user"} {
			res, err := browser.Get("http://localhost:3000/api/v1" + path)
			must(t, err)
			must(t, res.Body.Close())
			t.Logf("after %s: %d, listed %v", path, res.StatusCode, listed())
		}
		if !listed() {
			t.Error("she signed up and is not on the list")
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
