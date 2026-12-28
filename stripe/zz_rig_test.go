// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build rig

package stripe

// The proof of the deletion with real server processes on Postgres:
//
//	CGO_ENABLED=0 go build -tags agentrq_qa -ldflags "-X github.com/agentrq/agentrq-pro/stripe.stripeURL=http://127.0.0.1:18971" -o $RIG_DIR/server github.com/agentrq/agentrq/backend/cmd/server
//	RIG_DIR=... RIG_LICENSE=<sign-license with qa/license-qa.key> AGENTRQ_TEST_POSTGRES_DSN=... go test -tags rig -run TestRig -v ./stripe

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mustafaturan/monoflake"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/accountid/accountidtest"
	"github.com/agentrq/agentrq-pro/stripe/internal/stripetest"
)

const rigKey = "0f1e2d3c4b5a69788796a5b4c3d2e1f0"

// process is a server that runs by itself.
type process struct {
	cmd  *exec.Cmd
	mu   sync.Mutex
	out  bytes.Buffer
	done chan struct{}
}

func (p *process) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.out.Write(b)
}
func (p *process) log() string        { p.mu.Lock(); defer p.mu.Unlock(); return p.out.String() }
func (p *process) stop(sig os.Signal) { _ = p.cmd.Process.Signal(sig); <-p.done }

// mailbox is an SMTP server that keeps what it is sent.
type mailbox struct {
	mu    sync.Mutex
	mails []string
}

func (m *mailbox) to(name string) (out []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, mail := range m.mails {
		if strings.HasPrefix(mail, name+"@") {
			out = append(out, mail)
		}
	}
	return out
}

func (m *mailbox) serve(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			r, to := bufio.NewReader(c), ""
			fmt.Fprint(c, "220 rig\r\n")
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				switch verb := strings.ToUpper(strings.Fields(line + " x")[0]); verb {
				case "EHLO":
					fmt.Fprint(c, "250-rig\r\n250 AUTH PLAIN\r\n")
				case "AUTH":
					fmt.Fprint(c, "235 ok\r\n")
				case "RCPT":
					to = strings.Trim(line[strings.Index(line, "<"):], "<>\r\n ")
					fmt.Fprint(c, "250 ok\r\n")
				case "DATA":
					fmt.Fprint(c, "354 go\r\n")
					var body strings.Builder
					for {
						line, err := r.ReadString('\n')
						if err != nil {
							return
						}
						if line == ".\r\n" {
							break
						}
						body.WriteString(line)
					}
					m.mu.Lock()
					m.mails = append(m.mails, to+"\n"+body.String())
					m.mu.Unlock()
					fmt.Fprint(c, "250 ok\r\n")
				case "QUIT":
					fmt.Fprint(c, "221 bye\r\n")
					return
				default:
					fmt.Fprint(c, "250 ok\r\n")
				}
			}
		}()
	}
}

func TestRig(t *testing.T) {
	dir := os.Getenv("RIG_DIR")
	if dir == "" {
		t.Skip("RIG_DIR is not set")
	}
	license, dsnOf := os.Getenv("RIG_LICENSE"), regexp.MustCompile(`dsn: "(.*)"`)
	pretend := stripetest.New(t)
	proxy, err := net.Listen("tcp", "127.0.0.1:18971")
	must(t, err)
	go func() { _ = http.Serve(proxy, pretend) }()
	smtp, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	box := &mailbox{}
	go box.serve(smtp)
	t.Cleanup(func() { _ = proxy.Close(); _ = smtp.Close() })

	accountidtest.OnEachDatabase(t, func(t *testing.T, config map[string]string) {
		if config["postgres"] == "" {
			t.Skip("several servers share a Postgres")
		}
		config["auth"] = "secretsEncryptionKey: " + rigKey
		storage, err := os.MkdirTemp(dir, "files")
		must(t, err)
		t.Cleanup(func() { _ = os.RemoveAll(storage) })
		config["storage"] = fmt.Sprintf("dir: %q", storage)
		dsn := dsnOf.FindStringSubmatch(config["postgres"])[1]
		t.Run("make", func(t *testing.T) {
			stripeURL = pretend.URL
			t.Cleanup(func() { stripeURL = "" })
			s := start(t, config, true, stripetest.Key, pretend)
			must(t, s.DB().Exec("UPDATE addon_stripe_plans SET state = 2 WHERE id = 2").Error)
			works(t, s, pretend, bob, "Bob")
			works(t, s, pretend, eve, "Eve")
			works(t, s, pretend, dan, "Dan")
		})
		db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
		must(t, err)
		t.Cleanup(func() { conns, _ := db.DB(); _ = conns.Close() })
		org := func(user int64) (id int64) {
			must(t, db.Raw("SELECT organization_id FROM addon_authn_members WHERE id = user_id AND user_id = ?", user).Scan(&id).Error)
			return id
		}
		bobs, eves, dans := org(bob), org(eve), org(dan)
		files := func(user int64) int {
			all, _ := filepath.Glob(filepath.Join(storage, "artifacts", "w-"+monoflake.ID(user+1000).String(), "*", "*"))
			return len(all)
		}
		// Something on disk, as an attachment of their task.
		for _, user := range []int64{bob, eve} {
			var task int64
			must(t, db.Raw("SELECT id FROM tasks WHERE user_id = ?", user).Scan(&task).Error)
			folder, file := filepath.Join(storage, "artifacts", "w-"+monoflake.ID(user+1000).String(), monoflake.ID(task).String()), monoflake.ID(task+1).String()
			must(t, os.MkdirAll(folder, 0o755), os.WriteFile(filepath.Join(folder, file), []byte("work"), 0o644),
				db.Exec("UPDATE tasks SET attachments = ? WHERE id = ?", fmt.Sprintf(`[{"id":%q,"filename":"work.txt","mimeType":"text/plain"}]`, file), task).Error)
		}
		if files(bob) != 1 || files(eve) != 1 {
			t.Fatalf("Bob has %d files, Eve %d", files(bob), files(eve))
		}
		run := func(sql string, args ...any) { t.Helper(); must(t, db.Exec(sql, args...).Error) }
		number := func(sql string, args ...any) (n int64) {
			t.Helper()
			must(t, db.Raw(sql, args...).Scan(&n).Error)
			return n
		}
		until := func(what string, is func() bool) {
			t.Helper()
			for end := time.Now().Add(40 * time.Second); !is(); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("not within 40 s: %s", what)
				}
			}
		}
		told := func(of int64) int64 {
			return number("SELECT canceled_told FROM addon_stripe_subscriptions WHERE organization_id = ?", of)
		}
		tasks := func(user int64) int64 { return number("SELECT COUNT(*) FROM tasks WHERE user_id = ?", user) }
		away := func() int64 { return number("SELECT away_since FROM addon_stripe_plans WHERE id = 1") }
		// due has the day of one have come, and of nobody else.
		due := func(of int64) {
			run("UPDATE addon_stripe_subscriptions SET payable_until = NULL, checkout_plan_id = 0, canceled_told = 3, canceled_ended_at = ended_at, canceled_would_delete_at = NULL, canceled_deletes_at = ?, canceled_notice_at = ? WHERE organization_id <> ? AND canceled_deleted_at IS NULL", time.Now().UTC().Add(48*time.Hour), time.Now().Add(48*time.Hour).Unix(), of)
			run("UPDATE addon_stripe_subscriptions SET payable_until = NULL, checkout_plan_id = 0, canceled_told = 3, canceled_ended_at = ended_at, canceled_would_delete_at = NULL, canceled_deletes_at = ?, canceled_notice_at = 1 WHERE organization_id = ?", time.Now().UTC().Add(-time.Hour), of)
		}
		port := 18980
		serve := func(extra ...string) *process {
			t.Helper()
			run("DELETE FROM _app_configurations") // the environment is what counts
			port++
			p := &process{cmd: exec.Command(filepath.Join(dir, "server")), done: make(chan struct{})}
			host, smtpPort, _ := net.SplitHostPort(smtp.Addr().String())
			p.cmd.Dir, p.cmd.Stdout, p.cmd.Stderr = storage, p, p
			p.cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + storage, "ENV=production", fmt.Sprintf("PORT=%d", port),
				"AGENTRQ_BASE_URL=http://localhost:" + fmt.Sprint(port), "AGENTRQ_COOKIE_SECURE=false", "AGENTRQ_STORAGE_DIR=" + storage,
				"AGENTRQ_AUTH_JWT_SECRET=rig-rig-rig-rig-rig-rig-rig-rig-1", "AGENTRQ_SECRETS_ENCRYPTION_KEY=" + rigKey, "AGENTRQ_AUTH_ROOT_ACCESS_TOKEN=rig-root-token-1234567890",
				"AGENTRQ_LICENSE_EDITION=polyform-noncommercial", "AGENTRQ_LICENSE_KEY=" + license,
				"AGENTRQ_AUTHN_ENABLED=true", "AGENTRQ_LIMITS_ENABLED=true", "AGENTRQ_STRIPE_ENABLED=true",
				accountEnv + "=" + stripetest.Account, keyEnv + "=" + stripetest.Key, webhookSecretEnv + "=" + stripetest.Secret, deletesEnv + "=true",
				"AGENTRQ_SMTP_ENABLED=true", "AGENTRQ_SMTP_HOST=" + host, "AGENTRQ_SMTP_PORT=" + smtpPort, "AGENTRQ_SMTP_USERNAME=rig", "AGENTRQ_SMTP_PASSWORD=rig",
				"AGENTRQ_SQLITE_ENABLED=false", "AGENTRQ_POSTGRES_ENABLED=true"}, extra...)
			for _, part := range strings.Fields(dsn) {
				if name, v, _ := strings.Cut(part, "="); map[string]bool{"host": true, "port": true, "user": true, "password": true, "dbname": true}[name] {
					p.cmd.Env = append(p.cmd.Env, "AGENTRQ_POSTGRES_"+strings.ToUpper(name)+"="+v)
				}
			}
			must(t, p.cmd.Start())
			go func() { _ = p.cmd.Wait(); close(p.done) }()
			t.Cleanup(func() {
				p.stop(syscall.SIGKILL)
				if t.Failed() {
					lines := strings.Split(p.log(), "\n")
					t.Logf("a server's log ends:\n%s", strings.Join(lines[max(0, len(lines)-25):], "\n"))
				}
			})
			return p
		}
		// dump is every row but those that name somebody whose turn it is, and
		// what each start writes.
		dump := func(names ...string) (out []string) {
			tables, err := db.Migrator().GetTables()
			must(t, err)
			for _, table := range tables {
				if slices.Contains([]string{"telemetries", "daily_telemetries", "_app_configurations", "addon_stripe_plans", "addon_limits_jobs", "addon_migrations"}, table) || strings.HasPrefix(table, "cluster_") {
					continue
				}
				var all []string
				must(t, db.Raw("SELECT CAST(ROW_TO_JSON(x) AS TEXT) FROM "+table+" AS x").Scan(&all).Error)
				for _, row := range all {
					if !slices.ContainsFunc(names, func(n string) bool { return strings.Contains(row, n) }) {
						out = append(out, table+" "+row)
					}
				}
			}
			slices.Sort(out)
			return out
		}
		same := func(why string, before, after []string) {
			t.Helper()
			n := 0
			for _, r := range before {
				if !slices.Contains(after, r) {
					n++
					t.Errorf("%s: gone or another: %.400s", why, r)
				}
			}
			for _, r := range after {
				if !slices.Contains(before, r) {
					n++
					t.Errorf("%s: new or another: %.400s", why, r)
				}
			}
			t.Logf("%s: %d rows compared, %d different", why, len(before), n)
		}
		ofBob := []string{fmt.Sprint(bob), monoflake.ID(bob).String(), fmt.Sprint(bob + 1000), monoflake.ID(bob + 1000).String(), fmt.Sprint(bobs), "Bob"}
		stays := func(why string) {
			t.Helper()
			if tasks(bob) != 1 || files(bob) != 1 || told(bobs) == 4 || number("SELECT COUNT(*) FROM addon_stripe_subscriptions WHERE organization_id = ? AND canceled_deleted_at IS NOT NULL", bobs) != 0 {
				t.Fatalf("%s: Bob's data is gone", why)
			}
			if m := box.to("bob"); len(m) != 0 {
				t.Errorf("%s: Bob was told: %.300s", why, m)
			}
		}
		noticed := func(of int64) bool {
			return number("SELECT canceled_notice_at FROM addon_stripe_subscriptions WHERE organization_id = ?", of) > time.Now().Unix()
		}

		// 1. One request fails: nothing goes, and nobody is told.
		due(bobs)
		pretend.Fail(500)
		p := serve()
		until("Bob is seen to while Stripe is away", func() bool { return noticed(bobs) && away() > 0 })
		time.Sleep(time.Second)
		if told(bobs) != 3 {
			t.Errorf("one request failed, and they are to be warned again: %d", told(bobs))
		}
		stays("1. one request failed")
		p.stop(syscall.SIGTERM)
		t.Log("1. one request failed: nothing deleted, no email")

		// 2. The server stops while Stripe is asked: that is not Stripe.
		pretend.Fail(0)
		run("UPDATE addon_stripe_plans SET away_since = 0, away_at = 0 WHERE id = 1")
		due(bobs)
		asked := make(chan struct{})
		stopped := make(chan struct{})
		pretend.BeforeAnswer(func() {
			close(asked)
			select {
			case <-stopped:
			case <-time.After(20 * time.Second):
			}
		})
		p = serve()
		select {
		case <-asked:
		case <-time.After(40 * time.Second):
			t.Fatal("Stripe is not asked")
		}
		p.stop(syscall.SIGTERM)
		close(stopped)
		if away() != 0 || told(bobs) != 3 {
			t.Errorf("a server that stopped counts as Stripe being away: %d, told %d", away(), told(bobs))
		}
		stays("2. the server stopped")
		t.Log("2. the server stopped while it asked: nothing deleted, no email, Stripe not taken for away")

		// 3. Stripe is away for an hour, on Dan's day: he is warned again.
		due(dans)
		pretend.Fail(500)
		p = serve()
		until("Dan is seen to while Stripe is away", func() bool { return noticed(dans) && away() > 0 })
		p.stop(syscall.SIGTERM)
		run("UPDATE addon_stripe_plans SET away_since = away_since - 3600 WHERE id = 1")
		run("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 1 WHERE organization_id = ?", dans)
		p = serve()
		until("Dan is to be warned again", func() bool { return told(dans) == 2 })
		if n := len(box.to("dan")); n != 0 || tasks(dan) != 1 {
			t.Errorf("while Stripe is away Dan has %d emails and %d tasks", n, tasks(dan))
		}
		p.stop(syscall.SIGTERM)
		pretend.Fail(0)
		run("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 1 WHERE organization_id = ?", dans)
		p = serve()
		until("Dan is warned again", func() bool { return told(dans) == 3 && len(box.to("dan")) == 1 })
		if mail := box.to("dan")[0]; !strings.Contains(mail, "Your data is deleted from") || tasks(dan) != 1 || away() != 0 ||
			number("SELECT COUNT(*) FROM addon_stripe_subscriptions WHERE organization_id = ? AND canceled_deletes_at > ?", dans, time.Now().UTC().Add(71*time.Hour)) != 1 {
			t.Errorf("Dan: %d tasks, %s", tasks(dan), mail)
		}
		p.stop(syscall.SIGTERM)
		t.Log("3. Stripe was away for an hour: one warning more, three days more, nothing deleted")

		// 3b. Dan's day came after the last request that failed, and the round's
		// own question is the first that Stripe answers.
		due(dans)
		mails := len(box.to("dan"))
		run("UPDATE addon_stripe_plans SET away_since = ?, away_at = ? WHERE id = 1", time.Now().Add(-3*time.Hour).Unix(), time.Now().Add(-90*time.Minute).Unix())
		p = serve()
		until("the outage is over", func() bool { return away() == 0 })
		until("Dan is seen to", func() bool { return noticed(dans) || told(dans) != 3 })
		time.Sleep(2 * time.Second)
		if tasks(dan) != 1 || told(dans) == 4 {
			t.Fatalf("3b. Dan's data is gone: %d tasks, told %d", tasks(dan), told(dans))
		}
		p.stop(syscall.SIGTERM)
		run("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 1 WHERE organization_id = ? AND canceled_told = 2", dans)
		p = serve()
		until("Dan is warned again", func() bool { return len(box.to("dan")) == mails+1 && told(dans) == 3 })
		if tasks(dan) != 1 {
			t.Errorf("3b. Dan has %d tasks", tasks(dan))
		}
		p.stop(syscall.SIGTERM)
		t.Log("3b. the answer that ends an outage: one warning more, nothing deleted")

		// 4. The server is killed in the middle of the deletion.
		due(bobs)
		before := dump()
		held := db.Begin()
		must(t, held.Exec("SELECT id FROM tasks WHERE user_id = ? FOR UPDATE", bob).Error)
		waits := func() bool {
			return number("SELECT COUNT(*) FROM pg_stat_activity WHERE datname = CURRENT_DATABASE() AND wait_event_type = 'Lock'") > 0
		}
		p = serve()
		until("the deletion is under way", waits)
		p.stop(syscall.SIGKILL)
		must(t, held.Rollback().Error)
		until("the killed server's transaction is over", func() bool {
			return number("SELECT COUNT(*) FROM pg_stat_activity WHERE datname = CURRENT_DATABASE() AND pid <> PG_BACKEND_PID() AND state <> 'idle'") == 0
		})
		stays("4. killed")
		ofRow := func(rows []string) []string { // the claim, and that it was about to
			return slices.DeleteFunc(rows, func(r string) bool {
				return strings.HasPrefix(r, "addon_stripe_subscriptions ") && strings.Contains(r, fmt.Sprint(bobs))
			})
		}
		same("4. killed in the middle", ofRow(before), ofRow(dump()))

		// 5. Then two servers start at once: it is deleted once.
		run("UPDATE addon_stripe_subscriptions SET canceled_notice_at = 1 WHERE organization_id = ?", bobs)
		before = dump(ofBob...)
		one, two := serve(), serve()
		until("Bob's data is deleted", func() bool { return told(bobs) == 4 })
		until("both servers run", func() bool {
			for _, p := range []*process{one, two} {
				if !strings.Contains(p.log(), "[stripe] the data of organizations whose subscription ended is deleted") {
					return false
				}
			}
			return true
		})
		until("his files are gone", func() bool { return files(bob) == 0 })
		time.Sleep(3 * time.Second)
		if n := strings.Count(one.log()+two.log(), `"action":"billing.data.delete"`); n != 1 {
			t.Errorf("5. deleted %d times", n)
		}
		if n := tasks(bob) + number("SELECT COUNT(*) FROM workspaces WHERE user_id = ?", bob); n != 0 {
			t.Errorf("5. Bob still has %d", n)
		}
		if number("SELECT COUNT(*) FROM addon_authn_users WHERE id = ?", bob) != 1 {
			t.Error("5. Bob is gone himself")
		}
		same("5. everybody else after the deletion", before, dump(ofBob...))
		if files(eve) != 1 || tasks(eve) != 1 || told(eves) != 3 {
			t.Errorf("5. Eve has %d files, %d tasks, told %d", files(eve), tasks(eve), told(eves))
		}
		one.stop(syscall.SIGTERM)
		two.stop(syscall.SIGTERM)
		t.Log("5. two servers at once: deleted once")

		if out := os.Getenv("SHOTS_DIR"); out != "" {
			p = serve("AGENTRQ_DDOS_ENABLED=false", "AGENTRQ_RATELIMIT_ENABLED=false")
			until("the server runs", func() bool { return strings.Contains(p.log(), "starting unified HTTP server") })
			time.Sleep(3 * time.Second)
			token := func(user int64) string {
				signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": monoflake.ID(user).String(), "aud": []string{"actor:human"}, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte("rig-rig-rig-rig-rig-rig-rig-rig-1"))
				must(t, err)
				return signed
			}
			shots := exec.Command("node", filepath.Join(dir, "shots.cjs"))
			shots.Env = append(os.Environ(), fmt.Sprintf("PORT=%d", port), "BOB="+token(bob), "EVE="+token(eve), "OUT="+out)
			said, err := shots.CombinedOutput()
			t.Logf("pictures: %s %v", said, err)
			p.stop(syscall.SIGTERM)
		}

		// 6. The terms lack something, then the add-on is off for days: that
		// the data was deleted stays known, and nobody says that it is there.
		p = serve("AGENTRQ_APP_TERMS_URL=https://example.com/terms")
		until("the dates are dropped", func() bool { return told(bobs) == 0 })
		p.stop(syscall.SIGTERM)
		run("UPDATE addon_stripe_plans SET seen_at = ? WHERE id = 1", time.Now().Add(-72*time.Hour).Unix())
		p = serve()
		until("an admin has to decide", func() bool {
			return number("SELECT COUNT(*) FROM addon_stripe_subscriptions WHERE organization_id = ? AND reopened", bobs) == 1
		})
		p.stop(syscall.SIGTERM)
		if number("SELECT COUNT(*) FROM addon_stripe_subscriptions WHERE organization_id = ? AND canceled_deleted_at IS NOT NULL", bobs) != 1 {
			t.Error("6. the deletion is forgotten")
		}
		run("UPDATE addon_stripe_subscriptions SET reopened = FALSE") // as SaveDecided does
		p = serve()
		until("Bob is looked at", func() bool { return told(bobs) == 4 })
		until("Eve is told anew", func() bool { return len(box.to("eve")) == 1 })
		if m := box.to("bob"); len(m) != 0 {
			t.Errorf("6. Bob was told: %s", m)
		}
		p.stop(syscall.SIGTERM)
		t.Log("6. the deletion stays known: no email to Bob, Eve gets her new date")
	})
}
