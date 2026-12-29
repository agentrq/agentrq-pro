// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package controller answers whether a person may do what they ask.
package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/mapper"
	"github.com/agentrq/agentrq-pro/authz/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrCatchUp is a first start that could not give every object its
	// organization.
	ErrCatchUp err = "the first start could not give every object its organization, so it changed nothing; " + advice + ", or turn the add-on off"

	// ErrNoObject is an object that is not there, or is nobody's, as a
	// built-in hook is.
	ErrNoObject err = "no such object"
	// ErrCounts is a RelateAll after which some object has no organization, or
	// one its owner is not in.
	ErrCounts err = "not every object has its organization"
	// ErrFillUnread is a RelateAll that cannot know whether it is the first.
	ErrFillUnread err = "read whether the objects were ever given their organizations"

	advice = "look for a trigger, a rule or a constraint of your own on addon_authz_relations, then start the server again"
)

// ActionRelate counts the times a request met an object with no organization.
const ActionRelate = "relate"

// Telemetry are the actions the add-on counts.
var Telemetry = []addon.TelemetryAction{{Name: ActionRelate}}

type (
	// Controller decides what a signed-in person may do.
	Controller interface {
		// Check is whether the object, in its organization, is the person's;
		// true when the request names none. On a route of the organization's
		// administration it is whether the person is its admin.
		Check(ctx context.Context, r entity.Request) (bool, error)
		// CatchUp gives every object without an organization its owner's. The
		// first start that cannot must not go on. A later one does, as Check
		// answers without: an odd row keeps nobody out of a server that ran.
		CatchUp(ctx context.Context) error
	}

	// Params are what New makes a Controller from.
	Params struct {
		Repository repository.Repository
		// Count is the server's, as addon.Host has it.
		Count func(ctx context.Context, c addon.Count)
		// Now is the time.
		Now func() time.Time
	}

	controller struct {
		Params
		// tried is when each object that got no relation was last given one,
		// by its object: every request about it asks.
		tried sync.Map
	}

	object struct {
		of entity.ObjectType
		id int64
	}
)

// retryAfter is how long an object that could not be given a relation goes
// without another try.
const retryAfter = time.Minute

// relateFor is how long a request may take to give relations, as on a locked
// database: the server waits ten seconds for the whole check, and the owner is
// answered without them.
var relateFor = 3 * time.Second

// New is a Controller on p.
func New(p Params) Controller { return &controller{Params: p} }

func (c *controller) Check(ctx context.Context, r entity.Request) (bool, error) {
	// With no organization there is nobody's to administer: the route's own
	// add-on answers.
	if AdminOnly(r.Scope) && r.OrganizationID != 0 {
		return c.Repository.IsAdmin(ctx, r.UserID, r.OrganizationID)
	}
	if r.ObjectType == "" {
		return true, nil
	}
	stored := mapper.ObjectTypeToModel(r.ObjectType)
	if stored == 0 {
		return false, fmt.Errorf("%w: %q", repository.ErrObjectType, r.ObjectType)
	}
	// A person has an account in each organization they are in: only what is
	// of the one worked on is to be had there.
	account := cmp.Or(r.AccountID, r.UserID)
	member, err := c.Repository.GetMembership(ctx, r.UserID, account, stored, r.ObjectID)
	if !errors.Is(err, repository.ErrNotFound) {
		return member, err
	}
	// Made by a release without the add-on that still runs, or by a sign-up,
	// whose first workspace comes before the person's organization.
	o := object{r.ObjectType, r.ObjectID}
	if at, ok := c.tried.Load(o); !ok || c.Now().Sub(at.(time.Time)) >= retryAfter {
		if owned := c.relate(ctx, r); !owned {
			// What is not there is refused as another's is, so no answer
			// tells the two apart: not every route looks before it reads a
			// request. What is nobody's is everybody's to ask about.
			n, err := c.Repository.CountNobodys(ctx, stored, r.ObjectID)
			if n > 0 || err != nil || r.ObjectType != entity.ObjectWorkspace {
				return n > 0, err
			}
			// A session outlives its workspace, and is asked about by it: its
			// owner goes on to see and stop it.
			n, err = c.Repository.CountSessions(ctx, r.UserID, account, r.ObjectID)
			return n > 0, err
		}
	}
	// Not by the relation, which may not have been written.
	owned, err := c.Repository.CountOwned(ctx, r.UserID, account, stored, r.ObjectID)
	return owned > 0, err
}

// relate gives the object of a request a relation, with the owner's others, and
// answers whether the object is there.
func (c *controller) relate(ctx context.Context, r entity.Request) bool {
	short, cancel := context.WithTimeout(ctx, relateFor)
	defer cancel()
	created, err := RelateOwners(short, c.Repository, r.ObjectType, r.ObjectID)
	if errors.Is(err, ErrNoObject) {
		return false
	}
	if created == 0 || err != nil {
		c.tried.Store(object{r.ObjectType, r.ObjectID}, c.Now())
	}
	if err != nil {
		zlog.Error().Err(err).Str("object_type", string(r.ObjectType)).Str("object_id", monoflake.ID(r.ObjectID).String()).
			Msg("[authz] an object of this one's owner has no organization and could not be given its owner's: only its owner can open it")
	}
	if created > 0 {
		zlog.Info().Str("object_type", string(r.ObjectType)).Str("object_id", monoflake.ID(r.ObjectID).String()).Int64("created", created).
			Msg("[authz] an object had no organization: it has its owner's now, as do the owner's others")
		c.Count(ctx, addon.Count{Action: ActionRelate, UserID: r.UserID, Actor: "human"})
	}
	return true
}

func (c *controller) CatchUp(ctx context.Context) error {
	n, err := RelateAll(ctx, c.Repository)
	if err != nil && n.First {
		return fmt.Errorf("%w: %w", ErrCatchUp, err)
	}
	if errors.Is(err, ErrFillUnread) {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err() // the server is stopping
	}
	if err != nil {
		zlog.Error().Err(err).Int64("objects", n.Objects).Int64("relations", n.Related).Int64("created", n.Created).Int64("deleted", n.Deleted).
			Msg("[authz] not every object could be given its organization: the server goes on, and only its owner can open such an object; " + advice)
		return nil
	}
	zlog.Info().Int64("objects", n.Objects).Int64("relations", n.Related).Int64("created", n.Created).Int64("deleted", n.Deleted).
		Msg("[authz] every object has its organization")
	return nil
}
