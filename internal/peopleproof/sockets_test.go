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

// A removed member's terminal and the ACP connection their token opened are
// ended. The founder's go on. Their machine's own connection stays, as that of
// any closed account does: nothing is sent to it, and nothing of it is shown.
func TestARemovedMembersSocketsAreEnded(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, own := s.member(founder)

	// A machine of each one's, connected, with a session on it.
	type held struct {
		theirs            things
		session           string
		again             string
		lent              map[string]string
		term, acp <-chan struct{}
	}
	holding := func(p *person, tag string) held {
		h := held{theirs: s.make(p, tag)}
		code := s.answered(p, request{method: http.MethodPost, path: "/api/v1/machines/codes"})["code"]
		machine := s.answered(nil, request{method: http.MethodPost, path: "/api/v1/machines/enroll",
			body: `{"code":"` + code + `","name":"walk-` + tag + `","hostname":"walk","os":"linux","arch":"amd64","version":"99.0.0"}`})
		status, daemon := s.dial("/api/v1/daemon/connect", map[string]string{"Authorization": "Bearer " + machine["machineToken"],
			"X-AgentRQ-Machine-Id": machine["machineId"], "X-AgentRQ-User-Id": machine["userId"]})
		isOpen(t, "the machine's socket", status, daemon)
		m := &maker{s: s, p: p, of: things{}, next: time.Now().UnixNano() / 1000}
		session := m.id()
		now := time.Now()
		m.row("sessions", map[string]any{"id": session, "user_id": p.id, "machine_id": num(machine["machineId"]), "workspace_id": num(h.theirs["workspace"]), "kind": "claude-code", "status": "running", "created_at": now, "updated_at": now})

		path := "/api/v1/sessions/" + b62(session) + "/terminal"
		h.again = path + "?ticket=" + s.answered(p, request{method: http.MethodPost, path: path + "/ticket"})["ticket"]
		status, h.term = s.dial(h.again, nil)
		isOpen(t, "the terminal", status, h.term)

		token := s.answered(p, request{method: http.MethodGet, path: "/api/v1/workspaces/" + h.theirs["workspace"] + "/token"})["token"]
		h.lent = map[string]string{"Authorization": "Bearer " + token, "Sec-WebSocket-Protocol": "agentrq.bridge.1"}
		status, h.acp = s.dial("/api/acp/v1", h.lent)
		isOpen(t, "the ACP connection", status, h.acp)
		return h
	}
	kept, lost := holding(founder, founderTag), holding(member, lentTag)

	s.remove(founder, own)
	// Waited for before anything else is asked: a request of the token's could
	// end a connection by itself.
	// Shorter than the server gives a silent connection, 60 seconds, after
	// which an ACP connection ends whoever's it is.
	deadline := time.Now().Add(30 * time.Second)
	for name, ended := range map[string]<-chan struct{}{"terminal": lost.term, "ACP connection": lost.acp} {
		select {
		case <-ended:
		case <-time.After(time.Until(deadline)):
			// Both can be ready once the time is up.
			select {
			case <-ended:
			default:
				t.Errorf("the removed member's %s has not ended", name)
			}
		}
	}
	if status, _ := s.dial(lost.again, nil); status == http.StatusSwitchingProtocols {
		t.Error("the removed member's ticket opens a terminal")
	}
	if status, _ := s.dial("/api/acp/v1", lost.lent); status == http.StatusSwitchingProtocols {
		t.Error("the removed member's token opens an ACP connection")
	}
	for name, ended := range map[string]<-chan struct{}{"terminal": kept.term, "ACP connection": kept.acp} {
		select {
		case <-ended:
			t.Errorf("the founder's %s has ended", name)
		default:
		}
	}
}
