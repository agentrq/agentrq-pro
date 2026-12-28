// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const memberTag = "zqmember"

var (
	anyID  = regexp.MustCompile(`\b0[a-zA-Z][0-9A-Za-z]{9}\b`)
	anyTag = regexp.MustCompile(founderTag + `\d*`)
	// A project's key, alone or before its issue's number, is each set's own.
	issueKey = regexp.MustCompile(`\b[A-Z]{3}-\d+\b|"key":"[A-Z]{3}"`)
)

// told is an answer to a member or to the founder, without what says which of
// the two asked, and without the ids and names of the set it was asked about.
func told(a answer, who ...*person) string {
	text := timeless(states.ReplaceAllString(shape(a, nil), "state=‹state›"))
	// Who asked first by what is theirs alone: the founder's name is the tag.
	for _, p := range who {
		text = strings.ReplaceAll(strings.ReplaceAll(text, p.email, "‹who›"), b62(p.id), "‹who›")
	}
	text = anyTag.ReplaceAllString(anyID.ReplaceAllString(text, "‹id›"), "‹tag›")
	for _, p := range who {
		name, _, _ := strings.Cut(p.email, "@")
		text = strings.ReplaceAll(strings.ReplaceAll(text, name, "‹who›"), "‹tag›", "‹who›")
	}
	return issueKey.ReplaceAllString(text, "‹key›")
}

// member is somebody who joined founder's organization, in a browser turned to
// its account, and the same person in one that is not.
func (s *site) member(founder *person) (working, own *person) {
	s.t.Helper()
	own = s.signIn(memberTag + "@example.net")
	s.enter(founder, own)
	return s.workingOn(own, founder.id), own
}

// A member, on the organization's account, is answered what its founder is.
func TestAMemberIsAnsweredAsTheFounder(t *testing.T) {
	s := serve(t, false)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	shared := s.make(founder, founderTag)
	asked := 0
	for _, key := range inOrder(s.listed()) {
		r, ok := routes[key]
		if !ok || r.of != ofAccount || strings.HasSuffix(key, "/routes") {
			continue
		}
		for _, r := range r.variants() {
			// What changes something is asked of two sets made alike, one each.
			theirs, mine := shared, shared
			if !strings.HasPrefix(key, "GET ") {
				theirs, mine = s.make(founder, founderTag), s.make(founder, founderTag)
			}
			ask := func(p *person, of things) answer {
				kinds := r.kinds()
				all := make([]things, len(kinds))
				for i := range all {
					all[i] = of
				}
				rq, err := r.request(key, drawn(kinds, all), of)
				must(t, err)
				return s.send(p, rq)
			}
			got, want := ask(member, mine), ask(founder, theirs)
			asked++
			if r.member != "" && r.apart == "" {
				if got.status != http.StatusForbidden {
					t.Errorf("OPEN %s: a member is to be refused (%s), and is answered %s", key, r.member, clip(told(got)))
				}
				continue
			}
			a, b := told(got, founder, member), told(want, founder, member)
			if r.apart != "" {
				// The two differ by this alone, and do differ.
				apart := regexp.MustCompile(r.apart)
				if a == b {
					t.Errorf("SAME %s: a member is to be answered apart (%s)", key, r.member)
				}
				a, b = apart.ReplaceAllString(a, ""), apart.ReplaceAllString(b, "")
			}
			if a != b {
				t.Errorf("UNEQUAL %s:\n  member:  %s\n  founder: %s", key, clip(a), clip(b))
			}
		}
	}
	t.Logf("%d requests of the member and of the founder", asked)
}

// open is a stream of p's, and is closed when the server ends it.
func (s *site) open(p *person, path string) <-chan struct{} {
	s.t.Helper()
	rq, err := http.NewRequest(http.MethodGet, s.url+path, nil)
	must(s.t, err)
	rq.Host = "localhost:3000"
	rq.Header.Set("Cookie", p.cookie)
	res, err := direct.Do(rq)
	must(s.t, err)
	ended := make(chan struct{})
	s.t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != http.StatusOK {
		s.t.Errorf("%s: %d", path, res.StatusCode)
	}
	go func() {
		defer close(ended)
		buf := make([]byte, 4096)
		for {
			if _, err := res.Body.Read(buf); err != nil {
				return
			}
		}
	}()
	return ended
}

// Once removed, the session that was on the organization's account is refused
// everything there, and its streams end.
func TestARemovedMemberIsRefused(t *testing.T) {
	s := serve(t, false)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	theirs := s.make(founder, founderTag)
	streams := map[string]<-chan struct{}{}
	for _, path := range []string{"/api/v1/events/stream", "/api/v1/workspaces/" + theirs["workspace"] + "/events"} {
		streams[path] = s.open(member, path+"?pageAccount="+member.page)
	}
	select {
	case <-streams["/api/v1/events/stream"]:
		t.Fatal("the stream ended before the removal")
	case <-time.After(time.Second):
	}
	if got := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(member.id)}); got.status >= 300 {
		t.Fatalf("the member is not removed: %d %s", got.status, got.body)
	}
	before := s.settled(theirs, founderTag)
	for _, key := range inOrder(s.listed()) {
		r, ok := routes[key]
		if !ok || r.of != ofAccount || strings.HasSuffix(key, "/routes") {
			continue
		}
		for _, r := range r.variants() {
			kinds := r.kinds()
			all := make([]things, len(kinds))
			for i := range all {
				all[i] = theirs
			}
			rq, err := r.request(key, drawn(kinds, all), theirs)
			must(t, err)
			if got := s.send(member, rq); got.status != http.StatusForbidden || got.header.Get("X-AgentRQ-Refusal") == "" {
				t.Errorf("KEPT %s: the removed member is answered %d %s", key, got.status, clip(got.body))
			}
		}
	}
	after := s.settled(theirs, founderTag)
	for row, n := range after {
		if before[row] != n {
			t.Errorf("CHANGED by the removed member, now there: %s", clip(row))
		}
	}
	for row := range before {
		if after[row] == 0 {
			t.Errorf("CHANGED by the removed member, now gone: %s", clip(row))
		}
	}
	for path, ended := range streams {
		select {
		case <-ended:
		case <-time.After(45 * time.Second):
			t.Errorf("KEPT %s: the stream is still open", path)
		}
	}
}

// In their own browser again, a removed member is an outsider like any other.
func TestARemovedMemberIsAnOutsider(t *testing.T) {
	s := serve(t, false)
	founder, removed := s.signIn(founderTag+"@example.com"), s.signIn(memberTag+"@example.net")
	s.walkOutside(founder, removed, memberTag, func() {
		s.enter(founder, removed)
		working := s.workingOn(removed, founder.id)
		if got := s.send(working, request{method: http.MethodGet, path: "/api/v1/workspaces"}); got.status != http.StatusOK {
			t.Errorf("before the removal: %d %s", got.status, got.body)
		}
		if got := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(removed.id)}); got.status >= 300 {
			t.Fatalf("the member is not removed: %d %s", got.status, got.body)
		}
	})
}
