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

// fake answers IsMember with each of members and errs in turn.
type fake struct {
	members   []bool
	errs      []error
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
	i := len(f.asked) / 2
	return f.members[i], f.errs[i]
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
	once, twice := []string{"member"}, []string{"member", "relate", "member"}
	for name, c := range map[string]struct {
		fake   fake
		want   bool
		err    error
		asked  []string
		counts int
	}{
		"a member":                  {fake{members: []bool{true}, errs: []error{nil}}, true, nil, once, 0},
		"no member":                 {fake{members: []bool{false}, errs: []error{nil}}, false, nil, once, 0},
		"not read":                  {fake{members: []bool{false}, errs: []error{down}}, false, down, once, 0},
		"no relation, a member":     {fake{members: []bool{false, true}, errs: []error{none, nil}, created: 3}, true, nil, twice, 1},
		"no relation, no member":    {fake{members: []bool{false, false}, errs: []error{none, nil}, created: 3}, false, nil, twice, 1},
		"another request was first": {fake{members: []bool{false, true}, errs: []error{none, nil}}, true, nil, twice, 0},
		"no object":                 {fake{members: []bool{false}, errs: []error{none}, relateErr: repository.ErrNoObject}, true, nil, twice[:2], 0},
		"not written":               {fake{members: []bool{false}, errs: []error{none}, relateErr: down}, false, down, twice[:2], 0},
		"none to give":              {fake{members: []bool{false, false}, errs: []error{none, none}}, false, nil, twice, 0},
		"not read again":            {fake{members: []bool{false, false}, errs: []error{none, down}, created: 1}, false, down, twice, 1},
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
			if counts != c.counts || strings.Count(log.String(), "\n") != c.counts {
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

func TestCatchUp(t *testing.T) {
	log := logged(t)
	if err := New(Params{Repository: &fake{counts: repository.Counts{Objects: 5, Related: 5, Created: 2, Deleted: 1}}}).CatchUp(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), `"objects":5,"relations":5,"created":2,"deleted":1`) {
		t.Errorf("logged %s", log)
	}
	if err := New(Params{Repository: &fake{countErr: down}}).CatchUp(ctx); !errors.Is(err, down) || !errors.Is(err, ErrCatchUp) || err.Error() != "give every object its organization: down" {
		t.Errorf("err = %v", err)
	}
}
