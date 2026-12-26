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

// fake answers IsMember with member and memberErr, and IsOwners with owners
// and ownersErr.
type fake struct {
	member    bool
	memberErr error
	owners    bool
	ownersErr error
	created   int64
	relateErr error
	counts    model.Counts
	countErr  error
	asked     []string
	any       bool // another object, too
}

func (f *fake) IsMember(_ context.Context, userID int64, t model.ObjectType, id int64) (bool, error) {
	f.asked = append(f.asked, "member")
	if userID != 7 || t != model.ObjectPano || id != 100 && !f.any {
		return false, errors.New("asked about another")
	}
	return f.member, f.memberErr
}

func (f *fake) IsOwners(_ context.Context, userID int64, t model.ObjectType, id int64) (bool, error) {
	f.asked = append(f.asked, "owners")
	if userID != 7 || t != model.ObjectPano || id != 100 && !f.any {
		return false, errors.New("asked about another")
	}
	return f.owners, f.ownersErr
}

func (f *fake) RelateOwners(_ context.Context, t model.ObjectType, id int64) (int64, error) {
	f.asked = append(f.asked, "relate")
	if t != model.ObjectPano || id != 100 && !f.any {
		return 0, errors.New("asked about another")
	}
	return f.created, f.relateErr
}

func (f *fake) CatchUp(context.Context) (model.Counts, error) { return f.counts, f.countErr }

func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	before := zlog.Logger
	zlog.Logger = zerolog.New(&b)
	t.Cleanup(func() { zlog.Logger = before })
	return &b
}

func TestCheck(t *testing.T) {
	none := repository.ErrNoRelation
	once, all := []string{"member"}, []string{"member", "relate", "owners"}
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
		"no object":                 {fake{memberErr: none, relateErr: repository.ErrNoObject}, true, nil, all[:2], 0, 0},
		"not written, the owner":    {fake{memberErr: none, owners: true, relateErr: down}, true, nil, all, 0, 1},
		"not written, another":      {fake{memberErr: none, relateErr: down}, false, nil, all, 0, 1},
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
			f := &fake{memberErr: repository.ErrNoRelation, owners: true, relateErr: c.err, created: c.created}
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

func (s *slow) RelateOwners(ctx context.Context, _ model.ObjectType, _ int64) (int64, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}

func (s *slow) IsOwners(ctx context.Context, _ int64, _ model.ObjectType, _ int64) (bool, error) {
	return true, ctx.Err()
}

// The owner is answered in time while nothing can be written.
func TestCheckOnALockedDatabase(t *testing.T) {
	logged(t)
	was := relateFor
	relateFor = 10 * time.Millisecond
	t.Cleanup(func() { relateFor = was })
	asked, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctl := New(Params{Repository: &slow{fake{memberErr: repository.ErrNoRelation}}, Now: time.Now})
	if ok, err := ctl.Check(asked, entity.Request{UserID: 7, ObjectType: entity.ObjectPano, ObjectID: 100}); !ok || err != nil {
		t.Errorf("%v, %v", ok, err)
	}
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

// A mismatch, or a failure, stops the first start alone: a later one says so in
// one line, with the counts and what to do, and goes on.
func TestCatchUp(t *testing.T) {
	good := model.Counts{Objects: 5, Related: 5, Created: 2, Deleted: 1}
	short := model.Counts{Objects: 5, Related: 4, Created: 2, Deleted: 1}
	firstShort := short
	firstShort.First = true
	over, cancel := context.WithCancel(ctx)
	cancel()
	for name, c := range map[string]struct {
		ctx   context.Context
		fake  fake
		stops error
		log   []string
	}{
		"all have one":            {ctx, fake{counts: good}, nil, []string{`"level":"info"`, `"objects":5,"relations":5,"created":2,"deleted":1`}},
		"the first":               {ctx, fake{counts: firstShort, countErr: repository.ErrCounts}, ErrCatchUp, nil},
		"a later one":             {ctx, fake{counts: short, countErr: repository.ErrCounts}, nil, []string{`"level":"error"`, `"objects":5,"relations":4,"created":2,"deleted":1`, "look for a trigger", "the server goes on"}},
		"a later one, not run":    {ctx, fake{countErr: down}, nil, []string{`"level":"error"`, `"error":"down"`}},
		"not known whether first": {ctx, fake{countErr: repository.ErrFillUnread}, repository.ErrFillUnread, nil},
		"the server is told stop": {over, fake{countErr: down}, context.Canceled, nil},
	} {
		t.Run(name, func(t *testing.T) {
			log := logged(t)
			err := New(Params{Repository: &c.fake}).CatchUp(c.ctx)
			if !errors.Is(err, c.stops) || c.stops == ErrCatchUp && !errors.Is(err, c.fake.countErr) {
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
