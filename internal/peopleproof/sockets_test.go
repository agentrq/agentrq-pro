//go:build agentrq_qa

// SPDX-License-Identifier: LicenseRef-PolyForm-Noncommercial-1.0.0

package peopleproof

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// dial opens a socket on the listening server, and answers the status it was
// refused with, or a channel closed when the server ends it.
func (s *site) dial(path string, header map[string]string) (int, <-chan struct{}) {
	s.t.Helper()
	h := http.Header{"Host": {"localhost:3000"}, "Origin": {"http://localhost:3000"}}
	for k, v := range header {
		h.Set(k, v)
	}
	conn, res, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(s.url, "http")+path, h)
	if err != nil {
		if res == nil {
			s.t.Fatalf("%s: %v", path, err)
		}
		return res.StatusCode, nil
	}
	ended := make(chan struct{})
	s.t.Cleanup(func() { _ = conn.Close() })
	go func() {
		defer close(ended)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	return http.StatusSwitchingProtocols, ended
}

// isOpen fails when a socket has ended already, or could not be opened.
func isOpen(t *testing.T, name string, status int, ended <-chan struct{}) {
	t.Helper()
	if status != http.StatusSwitchingProtocols {
		t.Fatalf("%s: not opened, %d", name, status)
	}
	select {
	case <-ended:
		t.Fatalf("%s: ended at once", name)
	case <-time.After(time.Second):
	}
}

// answered decodes the body of a success.
func (s *site) answered(p *person, r request) map[string]string {
	s.t.Helper()
	got := s.send(p, r)
	if got.status/100 != 2 {
		s.t.Fatalf("%s %s: %d %s", r.method, r.path, got.status, clip(got.body))
	}
	var out map[string]any
	must(s.t, json.Unmarshal([]byte(got.body), &out))
	text := map[string]string{}
	for k, v := range out {
		if v, ok := v.(string); ok {
			text[k] = v
		}
	}
	return text
}

// A terminal a member watches, and an ACP connection their token opened, are
// ended when they are removed. The founder's go on.
func TestARemovedMembersSocketsAreEnded(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	theirs := s.make(founder, founderTag)

	// A machine of the organization's, connected, with a session on it.
	code := s.answered(founder, request{method: http.MethodPost, path: "/api/v1/machines/codes"})["code"]
	machine := s.answered(nil, request{method: http.MethodPost, path: "/api/v1/machines/enroll",
		body: `{"code":"` + code + `","name":"walk","hostname":"walk","os":"linux","arch":"amd64","version":"99.0.0"}`})
	status, daemon := s.dial("/api/v1/daemon/connect", map[string]string{"Authorization": "Bearer " + machine["machineToken"],
		"X-AgentRQ-Machine-Id": machine["machineId"], "X-AgentRQ-User-Id": machine["userId"]})
	isOpen(t, "the machine's socket", status, daemon)
	m := &maker{s: s, p: founder, of: things{}, next: time.Now().UnixNano() / 1000}
	session := m.id()
	now := time.Now()
	m.row("sessions", map[string]any{"id": session, "user_id": founder.id, "machine_id": num(machine["machineId"]), "workspace_id": num(theirs["workspace"]), "kind": "claude-code", "status": "running", "created_at": now, "updated_at": now})

	terminal := func(p *person) (string, int, <-chan struct{}) {
		path := "/api/v1/sessions/" + b62(session) + "/terminal"
		ticket := s.answered(p, request{method: http.MethodPost, path: path + "/ticket"})["ticket"]
		status, ended := s.dial(path+"?ticket="+ticket, nil)
		return path + "?ticket=" + ticket, status, ended
	}
	acp := func(p *person) (map[string]string, int, <-chan struct{}) {
		token := s.answered(p, request{method: http.MethodGet, path: "/api/v1/workspaces/" + theirs["workspace"] + "/token"})["token"]
		header := map[string]string{"Authorization": "Bearer " + token, "Sec-WebSocket-Protocol": "agentrq.bridge.1"}
		status, ended := s.dial("/api/acp/v1", header)
		return header, status, ended
	}
	_, status, ownTerminal := terminal(founder)
	isOpen(t, "the founder's terminal", status, ownTerminal)
	again, status, lentTerminal := terminal(member)
	isOpen(t, "the member's terminal", status, lentTerminal)
	_, status, ownACP := acp(founder)
	isOpen(t, "the founder's ACP connection", status, ownACP)
	lent, status, lentACP := acp(member)
	isOpen(t, "the member's ACP connection", status, lentACP)

	if got := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(member.id)}); got.status >= 300 {
		t.Fatalf("the member is not removed: %d %s", got.status, got.body)
	}
	// Waited for before anything else is asked: a request of the token's could
	// end a connection by itself.
	// Shorter than the server gives a silent connection, 60 seconds, after
	// which an ACP connection ends whoever's it is.
	deadline := time.Now().Add(30 * time.Second)
	for name, ended := range map[string]<-chan struct{}{"the removed member's terminal": lentTerminal, "the removed member's ACP connection": lentACP} {
		select {
		case <-ended:
		case <-time.After(time.Until(deadline)):
			// Both can be ready once the time is up.
			select {
			case <-ended:
			default:
				t.Errorf("%s has not ended", name)
			}
		}
	}
	if status, _ := s.dial(again, nil); status == http.StatusSwitchingProtocols {
		t.Error("the removed member's ticket opens a terminal")
	}
	if status, _ := s.dial("/api/acp/v1", lent); status == http.StatusSwitchingProtocols {
		t.Error("the removed member's token opens an ACP connection")
	}
	for name, ended := range map[string]<-chan struct{}{"the founder's terminal": ownTerminal, "the founder's ACP connection": ownACP} {
		select {
		case <-ended:
			t.Errorf("%s has ended", name)
		default:
		}
	}
}
