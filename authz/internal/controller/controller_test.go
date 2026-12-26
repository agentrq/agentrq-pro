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

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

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
	counts    repository.Counts
	countErr  error
	asked     []string
}

func (f *fake) IsMember(_ context.Context, userID int64, t addon.ObjectType, id int64) (bool, error) {
	f.asked = append(f.asked, "member")
	if userID != 7 || t != addon.ObjectPano || id != 100 {
		return false, errors.New("asked about another")
	}
	return f.member, f.memberErr
}

func (f *fake) IsOwners(_ context.Context, userID int64, t addon.ObjectType, id int64) (bool, error) {
	f.asked = append(f.asked, "owners")
	if userID != 7 || t != addon.ObjectPano || id != 100 {
		return false, errors.New("asked about another")
	}
	return f.owners, f.ownersErr
}

func (f *fake) RelateOwners(_ context.Context, t addon.ObjectType, id int64) (int64, error) {
	f.asked = append(f.asked, "relate")
	if t != addon.ObjectPano || id != 100 {
		return 0, errors.New("asked about another")
	}
	return f.created, f.relateErr
}

func (f *fake) CatchUp(context.Context) (repository.Counts, error) { return f.counts, f.countErr }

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
			ctl := New(Params{Repository: &c.fake, Count: func(_ context.Context, n addon.Count) {
				if n.Action == ActionRelate && n.UserID == 7 {
					counts++
				}
			}})
			got, err := ctl.Check(ctx, addon.AuthzRequest{UserID: 7, Scope: "pano:read", ObjectType: addon.ObjectPano, ObjectID: 100})
			if got != c.want || !errors.Is(err, c.err) || !slices.Equal(c.fake.asked, c.asked) {
				t.Errorf("%v, %v, having asked %q", got, err, c.fake.asked)
			}
			if counts != c.counts || strings.Count(log.String(), "\n") != c.logs {
				t.Errorf("counted %d, logged %s", counts, log)
			}
		})
	}
}

// A request that names no object asks the database nothing.
func TestCheckOfNoObject(t *testing.T) {
	f := &fake{}
	if ok, err := New(Params{Repository: f}).Check(ctx, addon.AuthzRequest{UserID: 7, Scope: "workspace:list"}); !ok || err != nil || len(f.asked) != 0 {
		t.Errorf("%v, %v, having asked %q", ok, err, f.asked)
	}
}

// A mismatch, or a failure, stops the first start alone: a later one says so in
// one line, with the counts and what to do, and goes on.
func TestCatchUp(t *testing.T) {
	good := repository.Counts{Objects: 5, Related: 5, Created: 2, Deleted: 1}
	short := repository.Counts{Objects: 5, Related: 4, Created: 2, Deleted: 1}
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
