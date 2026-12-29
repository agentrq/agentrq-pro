// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package issuelink

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/again"
	"github.com/agentrq/agentrq-pro/internal/logtest"
	"github.com/agentrq/agentrq-pro/projects/internal/linkclass"
	"github.com/agentrq/agentrq-pro/projects/internal/projectevent"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
	"github.com/agentrq/agentrq-pro/projects/internal/projectrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

const origin = "https://app.x.io"

// fakeRepo is a task's issue, by task, and the links copied.
type fakeRepo struct {
	issues   map[int64]int64
	issueErr error
	reads    int
	calls    []projectrepo.IssueLinkCopy
	added    int
	err      error
}

func (f *fakeRepo) TaskIssue(_ context.Context, taskID int64) (int64, error) {
	f.reads++
	return f.issues[taskID], f.issueErr
}

func (f *fakeRepo) CopyIssueLinks(_ context.Context, c projectrepo.IssueLinkCopy) (int64, int, error) {
	f.calls = append(f.calls, c)
	return 7, f.added, f.err
}

type fakeEvents struct{ events []projectevent.Event }

func (f *fakeEvents) Publish(_ context.Context, e projectevent.Event) { f.events = append(f.events, e) }

type callerKey struct{}

// withCaller is ctx made by c, as AgentRQ's Host.Caller reads it.
func withCaller(ctx context.Context, c addon.Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

func caller(ctx context.Context) addon.Caller {
	c, _ := ctx.Value(callerKey{}).(addon.Caller)
	return c
}

func seq() func() int64 {
	var n atomic.Int64
	return func() int64 { return 100 + n.Add(1) }
}

func newCopier(repo Repository, ev projectevent.Publisher, max int) *Copier {
	return New(Params{Repository: repo, Events: ev, Caller: caller, NextID: seq(), Origin: origin, MaxLinksPerIssue: max,
		Now: func() time.Time { return time.Unix(9, 0).UTC() }})
}

// task is a task on issue 30, and onIssue the repository that says so.
var task = Task{ID: 50, UserID: 10, WorkspaceID: 20, IssueID: 30}

func onIssue() *fakeRepo { return &fakeRepo{issues: map[int64]int64{50: 30}} }

// message is a message on task.
func message(m addon.Message) addon.Message {
	m.TaskID, m.UserID, m.WorkspaceID = task.ID, task.UserID, task.WorkspaceID
	return m
}

func TestFromMessageCopiesItsLinks(t *testing.T) {
	repo, ps := onIssue(), &fakeEvents{}
	repo.added = 2
	c := newCopier(repo, ps, 5)
	doc := monoflake.ID(77).String()
	self := monoflake.ID(task.ID).String()
	text := "PR https://github.com/o/r/pull/1 and again https://github.com/o/r/pull/1, the doc " + origin + "/pano/" + doc +
		", this task " + origin + "/workspaces/w/tasks/" + self + ", another " + origin + "/workspaces/w/tasks/" + monoflake.ID(51).String() +
		", one with no id " + origin + "/workspaces/w/tasks/0, a doc with no id " + origin + "/pano/0, and ftp://x.io/f"
	card := `{"messages":[{"createSurface":{"components":[{"component":"Text","text":"see https://gitlab.com/g/p/-/issues/3"},` +
		`{"component":"Text","text":{"path":"/x"}},{"component":"Button","text":"https://x.io/no"}]}},` +
		`{"createSurface":{},"updateComponents":{"components":[{"component":"Text","text":"https://x.io/page"}]}},{}]}`
	ctx := withCaller(context.Background(), addon.Caller{Origin: "mcp", WorkspaceID: 23, AgentID: 9})
	c.FromMessage(ctx, message(addon.Message{Sender: "agent", Text: text, Card: []byte(card), ByWorkspaceID: 22}))
	if len(repo.calls) != 1 {
		t.Fatalf("calls %d", len(repo.calls))
	}
	got := repo.calls[0]
	if got.IssueID != 30 || got.Max != 5 || !got.At.Equal(time.Unix(9, 0)) {
		t.Errorf("copy %+v", got)
	}
	var kinds []string
	for _, l := range got.Links {
		kinds = append(kinds, l.Kind.String())
		if l.FromTaskID != 50 || l.AddedByUserID != 10 || l.ByWorkspaceID != 22 || l.AgentID != 9 || l.ID == 0 {
			t.Errorf("writer %+v", l)
		}
	}
	if strings.Join(kinds, ",") != "pullRequest,pano,task,task,issue,external" {
		t.Fatalf("kinds %v", kinds)
	}
	if d := got.Links[1]; d.URL != "" || d.TargetID != 77 || d.KeyHash != linkclass.KeyHash(doc) {
		t.Errorf("doc %+v", d)
	}
	if tk := got.Links[2]; tk.TargetID != 51 || tk.URL == "" {
		t.Errorf("task %+v", tk)
	}
	if tk := got.Links[3]; tk.TargetID != 0 {
		t.Errorf("a task with no id %+v", tk)
	}
	if len(ps.events) != 1 {
		t.Fatalf("events %v", ps.events)
	}
	e := ps.events[0]
	if e.Action != projectevent.ActionIssueLinkCopy || e.TeamID != 7 || e.ResourceID != 30 || e.Resource != projectevent.ResourceTeamIssue ||
		e.UserID != 10 || e.WorkspaceID != 20 || e.Actor != projectevent.ActorAgent {
		t.Errorf("event %+v", e)
	}
}

// The writer comes from the context when the message names none.
func TestFromMessageWriterFromTheContext(t *testing.T) {
	repo, ps := onIssue(), &fakeEvents{}
	repo.added = 1
	c := newCopier(repo, ps, 0)
	ctx := withCaller(context.Background(), addon.Caller{Origin: "mcp", WorkspaceID: 23, AgentID: 8})
	c.FromMessage(ctx, message(addon.Message{Sender: "agent", Text: "https://github.com/o/r/pull/2"}))
	if l := repo.calls[0].Links[0]; l.ByWorkspaceID != 23 || l.AgentID != 8 {
		t.Errorf("writer %+v", l)
	}
	// A human's message names no agent, and its event is the human's.
	c.FromMessage(withCaller(context.Background(), addon.Caller{Origin: "api"}), message(addon.Message{Sender: "human", Text: "https://github.com/o/r/pull/3"}))
	if l := repo.calls[1].Links[0]; l.AgentID != 0 || l.ByWorkspaceID != 0 {
		t.Errorf("a human's message put down to %+v", l)
	}
	if e := ps.events[1]; e.Actor != projectevent.ActorHuman {
		t.Errorf("event %+v", e)
	}
}

// A relative link is resolved against the server's origin, as the Links
// panel resolves it; with no origin it is left out.
func TestRelativeLinksResolveAgainstTheOrigin(t *testing.T) {
	repo := onIssue()
	doc := monoflake.ID(77).String()
	newCopier(repo, nil, 0).FromMessage(context.Background(), message(addon.Message{Text: "[spec](/pano/" + doc + ")"}))
	if len(repo.calls) != 1 || len(repo.calls[0].Links) != 1 || repo.calls[0].Links[0].TargetID != 77 {
		t.Fatalf("copied %+v", repo.calls)
	}
	none := New(Params{Repository: repo, Caller: caller, NextID: seq()})
	none.FromMessage(context.Background(), message(addon.Message{Text: "[spec](/pano/" + doc + ")"}))
	if len(repo.calls) != 1 {
		t.Errorf("copied with no origin %+v", repo.calls[1:])
	}
}

// A link at any of the server's origins is its own; one at another
// region's is not.
func TestLinksAtEveryOwnOrigin(t *testing.T) {
	repo := onIssue()
	c := New(Params{Repository: repo, Caller: caller, NextID: seq(), Origin: "https://eu.x.io", Origins: []string{"https://eu.x.io", origin}})
	doc := monoflake.ID(77).String()
	c.FromMessage(context.Background(), message(addon.Message{Text: origin + "/pano/" + doc + " https://us.x.io/pano/" + doc + " [rel](/workspaces/w/tasks/abc)"}))
	if len(repo.calls) != 1 || len(repo.calls[0].Links) != 3 {
		t.Fatalf("copied %+v", repo.calls)
	}
	got := repo.calls[0].Links
	if got[0].TargetID != 77 || got[1].Kind.String() != "external" || got[2].Kind.String() != "task" {
		t.Errorf("links %+v", got)
	}
}

func TestFromBodyCopiesItsLinks(t *testing.T) {
	repo, ps := &fakeRepo{}, &fakeEvents{}
	c := newCopier(repo, ps, 0)
	body := "fix https://github.com/o/r/issues/4 with a title " + strings.Repeat("é", 300)
	c.FromBody(context.Background(), task, 21, body)
	if l := repo.calls[0].Links[0]; l.ByWorkspaceID != 21 || l.AgentID != 0 || l.Kind != projectmodel.LinkKindIssue || l.FromTaskID != 50 {
		t.Errorf("link %+v", l)
	}
	if repo.reads != 0 || len(ps.events) != 0 {
		t.Errorf("read the task's issue %d times, or told of nothing added: %v", repo.reads, ps.events)
	}
	repo.added = 1
	c.FromBody(context.Background(), task, 21, body)
	if len(ps.events) != 1 || ps.events[0].Actor != projectevent.ActorHuman {
		t.Errorf("events %+v", ps.events)
	}
}

func TestNothingToCopy(t *testing.T) {
	repo, ps := &fakeRepo{}, &fakeEvents{}
	c := newCopier(repo, ps, 0)
	var none *Copier
	none.FromMessage(context.Background(), message(addon.Message{Text: "https://github.com/o/r/pull/1"}))
	none.FromBody(context.Background(), task, 0, "https://github.com/o/r/pull/1")
	if repo.reads != 0 {
		t.Errorf("a nil copier read %d times", repo.reads)
	}
	// A task on no issue: its message reads only that.
	c.FromMessage(context.Background(), message(addon.Message{Text: "https://github.com/o/r/pull/1"}))
	off := task
	off.IssueID = 0
	c.FromBody(context.Background(), off, 0, "https://github.com/o/r/pull/1")
	// No link in it.
	repo.issues = map[int64]int64{50: 30}
	c.FromMessage(context.Background(), message(addon.Message{Text: "no links"}))
	if repo.reads != 2 || len(repo.calls) != 0 || len(ps.events) != 0 {
		t.Errorf("reads %d, calls %v, events %v", repo.reads, repo.calls, ps.events)
	}
}

// told passes each event on: the last step of a copy.
type told chan projectevent.Event

func (c told) Publish(_ context.Context, e projectevent.Event) { c <- e }

// A copy that fails holds up nothing and is made again, by the same writer,
// though the request is over.
func TestACopyThatFailsIsMadeAgain(t *testing.T) {
	const text = "https://github.com/o/r/pull/1"
	for name, c := range map[string]struct {
		repo fakeRepo
		do   func(ctx context.Context, c *Copier)
	}{
		"the task's issue": {fakeRepo{issueErr: errors.New("down")}, func(ctx context.Context, c *Copier) {
			c.FromMessage(ctx, message(addon.Message{Sender: "agent", Text: text}))
		}},
		"a message's copy": {fakeRepo{err: errors.New("down")}, func(ctx context.Context, c *Copier) {
			c.FromMessage(ctx, message(addon.Message{Sender: "agent", Text: text}))
		}},
		"a body's copy": {fakeRepo{err: errors.New("down")}, func(ctx context.Context, c *Copier) { c.FromBody(ctx, task, 23, text) }},
	} {
		repo, ps := c.repo, make(told, 9)
		repo.issues, repo.added = onIssue().issues, 1
		cp := newCopier(&repo, ps, 0)
		waits := 0
		cp.retries = again.NewGroup(func(context.Context, time.Duration) bool {
			if waits++; waits == 3 {
				repo.issueErr, repo.err, repo.calls = nil, nil, nil
			}
			return true
		})
		ctx, cancel := context.WithCancel(withCaller(context.Background(), addon.Caller{Origin: "mcp", WorkspaceID: 23, AgentID: 8}))
		cancel()
		c.do(ctx, cp)
		select {
		case e := <-ps:
			if len(repo.calls) != 1 || repo.calls[0].Links[0].ByWorkspaceID != 23 || e.ResourceID != 30 || len(ps) != 0 ||
				repo.calls[0].Again != (c.repo.err != nil) || c.repo.err != nil && repo.calls[0].Links[0].ID != 101 {
				t.Errorf("%s: copied %+v, told %+v", name, repo.calls, e)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: never copied", name)
		}
	}
}

// A copy that never works is given up; one onto an issue that is gone, or
// that finds every link there, is done.
func TestACopyGivenUpOrDone(t *testing.T) {
	log := logtest.Of(t, "were not copied")
	repo, ps := onIssue(), &fakeEvents{}
	repo.err = errors.New("down")
	c := newCopier(repo, ps, 0)
	c.retries = again.NewGroup(func(context.Context, time.Duration) bool { return true })
	c.FromBody(context.Background(), task, 0, "https://github.com/o/r/pull/1")
	for deadline := time.Now().Add(5 * time.Second); log.Next() == ""; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("nothing is logged")
		}
	}
	for _, err := range []error{addon.ErrNotFound, nil} {
		repo.calls, repo.err = nil, err
		c.FromBody(context.Background(), task, 0, "https://github.com/o/r/pull/1")
		if len(repo.calls) != 1 || len(ps.events) != 0 {
			t.Errorf("%v: %d copies, told %v", err, len(repo.calls), ps.events)
		}
	}
}

// At most msglinks.MaxURLs links a message, its card's included.
func TestLinksAreCapped(t *testing.T) {
	repo := onIssue()
	var b strings.Builder
	for i := 0; i < 40; i++ {
		b.WriteString(" https://x.io/a/" + strings.Repeat("a", i+1))
	}
	card := `{"messages":[{"createSurface":{"components":[{"component":"Text","text":"` + strings.ReplaceAll(b.String(), "/a/", "/b/") + `"}]}}]}`
	newCopier(repo, nil, 0).FromMessage(context.Background(), message(addon.Message{Text: b.String(), Card: []byte(card)}))
	if n := len(repo.calls[0].Links); n != 50 {
		t.Errorf("%d links", n)
	}
}

func TestLinkRefusesWhatCannotBeStored(t *testing.T) {
	c := newCopier(&fakeRepo{}, nil, 0)
	for _, u := range []string{"ftp://x.io/f", "https://x.io/" + strings.Repeat("a", linkclass.MaxURL)} {
		if _, ok := c.link(task, u); ok {
			t.Errorf("%.30s stored", u)
		}
	}
}

// The clock defaults to UTC.
func TestNewDefaultsTheClock(t *testing.T) {
	if c := New(Params{}); c.now().Location() != time.UTC {
		t.Error("not UTC")
	}
}

func TestCut(t *testing.T) {
	if got := cut(strings.Repeat("é", 300)); len([]rune(got)) != maxTitle {
		t.Errorf("cut to %d", len([]rune(got)))
	}
	if cut("ab") != "ab" {
		t.Error("a short title changed")
	}
}

func TestCardTexts(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want string
	}{
		"none":            {"", ""},
		"not JSON":        {"{", ""},
		"no card":         {`{"x":1}`, ""},
		"create":          {`{"messages":[{"createSurface":{"components":[{"component":"Text","text":"a"}]}}]}`, "a"},
		"update":          {`{"messages":[{"updateComponents":{"components":[{"component":"Text","text":"b"}]}}]}`, "b"},
		"create wins":     {`{"messages":[{"createSurface":{"components":[]},"updateComponents":{"components":[{"component":"Text","text":"b"}]}}]}`, ""},
		"a bound value":   {`{"messages":[{"createSurface":{"components":[{"component":"Text","text":{"path":"/a"}}]}}]}`, ""},
		"not a Text part": {`{"messages":[{"createSurface":{"components":[{"component":"Image","text":"c"}]}}]}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := strings.Join(CardTexts([]byte(c.in)), "|"); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A message is saved before its links are copied: a panic there does not
// reach whoever saved it.
func TestFromMessageKeepsAPanicToItself(t *testing.T) {
	repo := onIssue()
	c := New(Params{Repository: repo, Caller: caller, NextID: func() int64 { panic("no ids now") }, Origin: origin, MaxLinksPerIssue: 5})
	c.FromMessage(context.Background(), message(addon.Message{Text: "https://x.io/page"}))
	if len(repo.calls) != 0 {
		t.Errorf("copied %v", repo.calls)
	}
}
