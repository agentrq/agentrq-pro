// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq-pro/authz/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

var (
	ctx  = context.Background()
	down = errors.New("down")
)

// fake answers the questions Check asks: GetMembership with member and
// memberErr, CountOwned with owners and ownersErr, and the steps of giving an
// owner's objects relations with ownerErr, created and createErr.
type fake struct {
	repository.Repository // what Check never asks for

	admin     bool
	adminErr  error
	member    bool
	memberErr error
	owners    bool
	ownersErr error
	created   int64
	ownerErr  error
	createErr error
	asked     []string
	any       bool // another object, too

	nobodys    bool
	nobodysErr error

	sessions    bool
	sessionsErr error
}

func (f *fake) IsAdmin(_ context.Context, userID, organizationID int64) (bool, error) {
	f.asked = append(f.asked, "admin")
	if userID != 7 || organizationID != 10 {
		return false, errors.New("asked about another")
	}
	return f.admin, f.adminErr
}

func (f *fake) GetMembership(_ context.Context, userID, _ int64, t model.ObjectType, id int64) (bool, error) {
	f.asked = append(f.asked, "member")
	if userID != 7 || t != model.ObjectPano || id != 100 && !f.any {
		return false, errors.New("asked about another")
	}
	return f.member, f.memberErr
}

func (f *fake) CountOwned(_ context.Context, userID, _ int64, t model.ObjectType, id int64) (int64, error) {
	f.asked = append(f.asked, "owners")
	if userID != 7 || t != model.ObjectPano || id != 100 && !f.any {
		return 0, errors.New("asked about another")
	}
	if f.owners {
		return 1, f.ownersErr
	}
	return 0, f.ownersErr
}

func (f *fake) CountNobodys(context.Context, model.ObjectType, int64) (int64, error) {
	f.asked = append(f.asked, "nobodys")
	if f.nobodys {
		return 1, f.nobodysErr
	}
	return 0, f.nobodysErr
}

func (f *fake) CountSessions(context.Context, int64, int64, int64) (int64, error) {
	f.asked = append(f.asked, "sessions")
	if f.sessions {
		return 1, f.sessionsErr
	}
	return 0, f.sessionsErr
}

func (f *fake) GetOwner(_ context.Context, t model.ObjectType, id int64) (int64, error) {
	f.asked = append(f.asked, "relate")
	if t != model.ObjectPano || id != 100 && !f.any {
		return 0, errors.New("asked about another")
	}
	return 8, f.ownerErr
}

func (f *fake) CreateRelation(context.Context, model.ObjectType, int64, int) (int64, error) {
	return f.created, f.createErr
}

func (f *fake) CreateRelationsOfOwner(context.Context, model.ObjectType, int64, int) (int64, error) {
	return 0, nil
}

func (f *fake) DeleteStrayRelationsOfOwner(context.Context, model.ObjectType, int64) (int64, error) {
	return 0, nil
}

func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	before := zlog.Logger
	zlog.Logger = zerolog.New(&b)
	t.Cleanup(func() { zlog.Logger = before })
	return &b
}

func TestCheck(t *testing.T) {
	none := repository.ErrNotFound
	once, all := []string{"member"}, []string{"member", "relate", "owners"}
	nobodys := []string{"member", "relate", "nobodys"}
	for name, c := range map[string]struct {
		fake   fake
		want   bool
		err    error
		asked  []string
		counts int
		logs   int
	}{
		"a member":                  {fake{member: true}, true, nil, once, 0, 0},
		"no member":                 {fake{owners: true}, false, nil, once, 0, 0},
		"not read":                  {fake{memberErr: down, owners: true}, false, down, once, 0, 0},
		"no relation, the owner":    {fake{memberErr: none, owners: true, created: 3}, true, nil, all, 1, 1},
		"no relation, another":      {fake{memberErr: none, created: 3}, false, nil, all, 1, 1},
		"another request was first": {fake{memberErr: none, owners: true}, true, nil, all, 0, 0},
		"no object":                 {fake{memberErr: none, ownerErr: repository.ErrNotFound}, false, nil, nobodys, 0, 0},
		"nobody's object":           {fake{memberErr: none, ownerErr: repository.ErrNotFound, nobodys: true}, true, nil, nobodys, 0, 0},
		"nobody's not read":         {fake{memberErr: none, ownerErr: repository.ErrNotFound, nobodysErr: down}, false, down, nobodys, 0, 0},
		"not written, the owner":    {fake{memberErr: none, owners: true, createErr: down}, true, nil, all, 0, 1},
		"not written, another":      {fake{memberErr: none, createErr: down}, false, nil, all, 0, 1},
		"the owner not read":        {fake{memberErr: none, ownersErr: down}, false, down, all, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			log := logged(t)
			counts := 0
			ctl := New(Params{Repository: &c.fake, Now: time.Now, Count: func(_ context.Context, n addon.Count) {
				if n.Action == ActionRelate && n.UserID == 7 {
					counts++
				}
			}})
			got, err := ctl.Check(ctx, entity.Request{UserID: 7, Scope: "pano:read", ObjectType: entity.ObjectPano, ObjectID: 100})
			if got != c.want || !errors.Is(err, c.err) || !slices.Equal(c.fake.asked, c.asked) {
				t.Errorf("%v, %v, having asked %q", got, err, c.fake.asked)
			}
			if counts != c.counts || strings.Count(log.String(), "\n") != c.logs {
				t.Errorf("counted %d, logged %s", counts, log)
			}
		})
	}
}

// An object that gets no relation is given one again once in a while, not by
// each request, and the log says so as often. Another object is not held back.
func TestCheckTriesOnceInAWhile(t *testing.T) {
	for name, c := range map[string]struct {
		err     error
		created int64 // the owner's others
		logs    int
	}{"refused": {down, 0, 2}, "refused, others not": {down, 2, 4}, "dropped": {nil, 0, 0}} {
		t.Run(name, func(t *testing.T) {
			log := logged(t)
			now := time.Now()
			f := &fake{memberErr: repository.ErrNotFound, owners: true, createErr: c.err, created: c.created}
			ctl := New(Params{Repository: f, Now: func() time.Time { return now }, Count: func(context.Context, addon.Count) {}})
			r := entity.Request{UserID: 7, ObjectType: entity.ObjectPano, ObjectID: 100}
			for _, after := range []time.Duration{0, time.Second, retryAfter - 2*time.Second, time.Second} {
				now = now.Add(after)
				if ok, err := ctl.Check(ctx, r); !ok || err != nil {
					t.Errorf("%v, %v", ok, err)
				}
			}
			all, untried := []string{"member", "relate", "owners"}, []string{"member", "owners"}
			if want := slices.Concat(all, untried, untried, all); !slices.Equal(f.asked, want) || strings.Count(log.String(), "\n") != c.logs {
				t.Errorf("asked %q, logged %s", f.asked, log)
			}
			f.asked = nil
			r.ObjectID++
			f.any = true
			if _, _ = ctl.Check(ctx, r); !slices.Equal(f.asked, all) {
				t.Errorf("another object: asked %q", f.asked)
			}
		})
	}
}

// slow is a repository on a locked database: what writes waits until its time
// is over.
type slow struct{ fake }

func (s *slow) CreateRelation(ctx context.Context, _ model.ObjectType, _ int64, _ int) (int64, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

func (s *slow) CountOwned(ctx context.Context, _, _ int64, _ model.ObjectType, _ int64) (int64, error) {
	return 1, ctx.Err()
}

// The owner is answered in time while nothing can be written.
func TestCheckOnALockedDatabase(t *testing.T) {
	logged(t)
	was := relateFor
	relateFor = 10 * time.Millisecond
	t.Cleanup(func() { relateFor = was })
	asked, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctl := New(Params{Repository: &slow{fake{memberErr: repository.ErrNotFound}}, Now: time.Now})
	if ok, err := ctl.Check(asked, entity.Request{UserID: 7, ObjectType: entity.ObjectPano, ObjectID: 100}); !ok || err != nil {
		t.Errorf("%v, %v", ok, err)
	}
}

// A workspace that is gone stays open to who has a session that names it.
func TestCheckOfAWorkspaceThatIsGone(t *testing.T) {
	gone := repository.ErrNotFound
	for name, c := range map[string]struct {
		fake fake
		want bool
		err  error
	}{
		"a session of theirs": {fake{sessions: true}, true, nil},
		"none":                {fake{}, false, nil},
		"not read":            {fake{sessionsErr: down}, false, down},
	} {
		t.Run(name, func(t *testing.T) {
			c.fake.memberErr, c.fake.ownerErr, c.fake.any = gone, gone, true
			got, err := New(Params{Repository: &workspaces{&c.fake}, Now: time.Now}).Check(ctx, entity.Request{UserID: 7, ObjectType: entity.ObjectWorkspace, ObjectID: 100})
			if got != c.want || !errors.Is(err, c.err) {
				t.Errorf("%v, %v, having asked %q", got, err, c.fake.asked)
			}
		})
	}
}

// workspaces is fake asked about workspaces.
type workspaces struct{ *fake }

func (w *workspaces) GetMembership(context.Context, int64, int64, model.ObjectType, int64) (bool, error) {
	return false, w.memberErr
}

func (w *workspaces) GetOwner(context.Context, model.ObjectType, int64) (int64, error) {
	return 0, w.ownerErr
}

// A request that names no object asks the database nothing.
func TestCheckOfNoObject(t *testing.T) {
	f := &fake{}
	if ok, err := New(Params{Repository: f}).Check(ctx, entity.Request{UserID: 7, Scope: "workspace:list"}); !ok || err != nil || len(f.asked) != 0 {
		t.Errorf("%v, %v, having asked %q", ok, err, f.asked)
	}
}

// An object of a type of a later release is refused by its name, and nothing is
// asked about it.
func TestCheckOfAnUnknownType(t *testing.T) {
	f := &fake{member: true}
	ok, err := New(Params{Repository: f}).Check(ctx, entity.Request{UserID: 7, ObjectType: "project", ObjectID: 1})
	if ok || !errors.Is(err, repository.ErrObjectType) || !strings.Contains(err.Error(), `"project"`) || len(f.asked) != 0 {
		t.Errorf("%v, %v, having asked %q", ok, err, f.asked)
	}
}

// started is a server's objects and relations as a start finds them: related
// objects with their relation, unrelated ones without, and stray relations
// whose object is gone.
func started(related, unrelated, stray int) *memory {
	m := newMemory()
	m.orgs[7], m.fills = 70, 1
	id := int64(100)
	for range related {
		m.owners[key{model.ObjectWorkspace, id}], m.relations[key{model.ObjectWorkspace, id}] = 7, 70
		id++
	}
	for range unrelated {
		m.owners[key{model.ObjectWorkspace, id}] = 7
		id++
	}
	for range stray {
		m.relations[key{model.ObjectPano, id}] = 70
		id++
	}
	return m
}

// A mismatch, or a failure, stops the first start alone: a later one says so in
// one line, with the counts and what to do, and goes on.
func TestCatchUp(t *testing.T) {
	// One of five that the database drops: it is left without.
	short := func(first bool) *memory {
		m := started(2, 3, 1)
		m.dropped = func(k key) bool { return k.id == 104 }
		if first {
			m.fills = 0
		}
		return m
	}
	failing := func(method string) *memory {
		m := started(1, 0, 0)
		m.fail[method] = down
		return m
	}
	over, cancel := context.WithCancel(ctx)
	cancel()
	for name, c := range map[string]struct {
		ctx   context.Context
		repo  *memory
		stops error
		cause error
		log   []string
	}{
		"all have one":            {ctx, started(3, 2, 1), nil, nil, []string{`"level":"info"`, `"objects":5,"relations":5,"created":2,"deleted":1`}},
		"the first":               {ctx, short(true), ErrCatchUp, ErrCounts, nil},
		"a later one":             {ctx, short(false), nil, nil, []string{`"level":"error"`, `"objects":5,"relations":4,"created":2,"deleted":1`, "look for a trigger", "the server goes on"}},
		"a later one, not run":    {ctx, failing("CountObjects"), nil, nil, []string{`"level":"error"`, `"error":"down"`}},
		"not known whether first": {ctx, failing("CountFills"), ErrFillUnread, down, nil},
		"the server is told stop": {over, failing("CountObjects"), context.Canceled, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			log := logged(t)
			err := New(Params{Repository: c.repo}).CatchUp(c.ctx)
			if !errors.Is(err, c.stops) || c.cause != nil && !errors.Is(err, c.cause) {
				t.Errorf("err = %v", err)
			}
			if c.stops == ErrCatchUp && !strings.Contains(err.Error(), "turn the add-on off") {
				t.Errorf("it does not say what to do: %v", err)
			}
			lines := strings.Count(log.String(), "\n")
			if lines != min(len(c.log), 1) {
				t.Errorf("logged %d lines: %s", lines, log)
			}
			for _, want := range c.log {
				if !strings.Contains(log.String(), want) {
					t.Errorf("logged %s, without %s", log, want)
				}
			}
		})
	}
}

// On a route of an organization's administration only its admin goes through.
func TestCheckOfAnAdminsRoute(t *testing.T) {
	down := errors.New("down")
	for name, c := range map[string]struct {
		organization int64
		scope        string
		admin        bool
		err          error
		want         bool
		asked        []string
	}{
		"an admin":              {10, "billing:read", true, nil, true, []string{"admin"}},
		"a member":              {10, "organization_member:delete", false, nil, false, []string{"admin"}},
		"unread":                {10, "organization:update", false, down, false, []string{"admin"}},
		"with no organization":  {0, "billing:read", false, nil, true, nil},
		"leaving":               {10, "organization_membership:delete", false, nil, true, nil},
		"the people, to anyone": {10, "organization:read", false, nil, true, nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fake{admin: c.admin, adminErr: c.err}
			got, err := New(Params{Repository: f}).Check(ctx, entity.Request{UserID: 7, OrganizationID: c.organization, Scope: c.scope})
			if got != c.want || !errors.Is(err, c.err) || !slices.Equal(f.asked, c.asked) {
				t.Errorf("%v, %v, having asked %q", got, err, f.asked)
			}
		})
	}
}
