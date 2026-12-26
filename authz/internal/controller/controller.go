// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package controller answers whether a person may do what they ask.
package controller

import (
	"context"
	"errors"
	"fmt"

	"github.com/mustafaturan/monoflake"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authz/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

type err string

func (e err) Error() string { return string(e) }

// ErrCatchUp is a start that could not give every object its organization.
const ErrCatchUp err = "give every object its organization"

// ActionRelate counts the times a request met an object with no organization.
const ActionRelate = "relate"

// Telemetry are the actions the add-on counts.
var Telemetry = []addon.TelemetryAction{{Name: ActionRelate}}

type (
	// Controller decides what a signed-in person may do.
	Controller interface {
		// Check is whether the person is in the organization the object
		// belongs to; true when the request names none.
		Check(ctx context.Context, r addon.AuthzRequest) (bool, error)
		// CatchUp gives every object without an organization its owner's. A
		// start that cannot must not go on.
		CatchUp(ctx context.Context) error
	}

	// Params are what New makes a Controller from.
	Params struct {
		Repository repository.Repository
		// Count is the server's, as addon.Host has it.
		Count func(ctx context.Context, c addon.Count)
	}

	controller struct{ Params }
)

// New is a Controller on p.
func New(p Params) Controller { return &controller{p} }

func (c *controller) Check(ctx context.Context, r addon.AuthzRequest) (bool, error) {
	if r.ObjectType == "" {
		return true, nil
	}
	member, err := c.Repository.IsMember(ctx, r.UserID, r.ObjectType, r.ObjectID)
	if !errors.Is(err, repository.ErrNoRelation) {
		return member, err
	}
	// Made by a release without the add-on that still runs, or by a sign-up,
	// whose first workspace comes before the person's organization.
	created, err := c.Repository.RelateOwners(ctx, r.ObjectType, r.ObjectID)
	if errors.Is(err, repository.ErrNoObject) {
		return true, nil // the server answers for what is not there
	}
	if err != nil {
		return false, err
	}
	if created > 0 {
		zlog.Info().Str("object_type", string(r.ObjectType)).Str("object_id", monoflake.ID(r.ObjectID).String()).Int64("created", created).
			Msg("[authz] an object had no organization: it has its owner's now, as do the owner's others")
		c.Count(ctx, addon.Count{Action: ActionRelate, UserID: r.UserID, Actor: "human"})
	}
	member, err = c.Repository.IsMember(ctx, r.UserID, r.ObjectType, r.ObjectID)
	if errors.Is(err, repository.ErrNoRelation) {
		return false, nil // its owner has no organization, or it was just deleted
	}
	return member, err
}

func (c *controller) CatchUp(ctx context.Context) error {
	n, err := c.Repository.CatchUp(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCatchUp, err)
	}
	zlog.Info().Int64("objects", n.Objects).Int64("relations", n.Related).Int64("created", n.Created).Int64("deleted", n.Deleted).
		Msg("[authz] every object has its organization")
	return nil
}
