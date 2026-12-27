// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/mapper"
	"github.com/agentrq/agentrq-pro/authz/internal/repository"
)

// Attempts is how many times RelateAll tries again when another instance
// writes meanwhile.
const Attempts = 5

// Batch is how many relations one statement writes. After the first fill each
// is committed by itself: a request about one of its objects waits for it, and
// one that repairs an owner's writes no more of a kind.
var Batch = 5000

// AroundFor is how long a start may spend on writes the database refuses, to
// go around them: a few milliseconds each for a constraint, and all of it at
// once when the database is locked.
var AroundFor = 10 * time.Second

// RelateOwners gives every object of the owner of this one that has no
// organization, or one the owner is not in, theirs, and answers how many it
// gave one; ErrNoObject when it has no owner.
func RelateOwners(ctx context.Context, r repository.Repository, t entity.ObjectType, id int64) (int64, error) {
	stored := mapper.ObjectTypeToModel(t)
	owner, err := r.GetOwner(ctx, stored, id)
	if errors.Is(err, repository.ErrNotFound) {
		return 0, ErrNoObject
	}
	if err != nil {
		return 0, err
	}
	// The object asked about first, as an owner may have more than a batch. Each
	// statement by itself: one the database refuses keeps none of the others back.
	created, err := r.CreateRelation(ctx, stored, id, Batch)
	errs := []error{err}
	for _, t := range entity.ObjectTypes {
		stored := mapper.ObjectTypeToModel(t)
		_, wrong := r.DeleteStrayRelationsOfOwner(ctx, stored, owner)
		n, err := r.CreateRelationsOfOwner(ctx, stored, owner, Batch)
		created += n
		errs = append(errs, wrong, err)
	}
	return created, errors.Join(errs...)
}

// RelateAll gives every object without an organization its owner's, and drops
// the relations of what is gone and those to an organization the owner is not
// in. ErrCounts when an object still has none: the first one then changed
// nothing, and a later one did what it could.
func RelateAll(ctx context.Context, r repository.Repository) (entity.Counts, error) {
	fills, err := r.CountFills(ctx)
	if err != nil {
		return entity.Counts{}, fmt.Errorf("%w: %w", ErrFillUnread, err)
	}
	first := fills == 0
	for attempt := 1; ; attempt++ {
		var c entity.Counts
		var err error
		if first {
			c, err = fill(ctx, r)
		} else {
			c, err = repair(ctx, r)
		}
		c.First = first
		if err == nil || attempt == Attempts || !repository.WrittenMeanwhile(err) {
			return c, err
		}
	}
}

// fill is the first RelateAll: all of it, with the row that says so, or
// nothing.
func fill(ctx context.Context, r repository.Repository) (entity.Counts, error) {
	var c entity.Counts
	err := r.Transaction(ctx, func(tx repository.Repository) error {
		for _, t := range entity.ObjectTypes {
			if err := settle(ctx, tx, t, nil, &c); err != nil {
				return err
			}
		}
		return tx.CreateFill(ctx, mapper.FillToModel(time.Now().UTC()))
	})
	return c, err
}

// repair is a later RelateAll: each statement is committed by itself, so nobody
// waits long for it, and what fails for one kind leaves the others.
func repair(ctx context.Context, r repository.Repository) (entity.Counts, error) {
	var c entity.Counts
	var errs []error
	around := AroundFor
	for _, t := range entity.ObjectTypes {
		errs = append(errs, settle(ctx, r, t, &around, &c))
	}
	return c, errors.Join(errs...)
}

// settle gives the objects of type t their organization, and adds to c;
// ErrCounts when some still have none. Without around it is part of a whole
// fill, in one transaction. It starts with a write, as a transaction on SQLite
// that read first would fail when another one's write lands in between.
func settle(ctx context.Context, r repository.Repository, t entity.ObjectType, around *time.Duration, c *entity.Counts) error {
	stored := mapper.ObjectTypeToModel(t)
	// A later start goes on past a delete that is refused.
	deleted, wrong := r.DeleteStrayRelations(ctx, stored)
	if wrong != nil && around == nil {
		return wrong
	}
	c.Deleted += deleted
	var n entity.Counts
	var failed error
	// Again, a few times, when an older release, which writes no relation, made
	// an object before the count.
	for pass := 0; pass < Attempts && failed == nil; pass++ {
		var created int64
		created, failed = relateEach(ctx, r, t, around)
		c.Created += created
		if failed != nil && around == nil {
			return failed // Postgres answers nothing more in the transaction
		}
		counted, err := r.CountObjects(ctx, stored)
		if err != nil {
			return errors.Join(wrong, failed, err)
		}
		n = mapper.CountsToEntity(counted)
		if n.Objects == n.Related {
			break
		}
	}
	c.Objects += n.Objects
	c.Related += n.Related
	if n.Objects != n.Related {
		return errors.Join(fmt.Errorf("%w: of %d %s, %d have one", ErrCounts, n.Objects, stored.Table(), n.Related), wrong, failed)
	}
	return wrong
}

// relateEach relates every object of type t that has no relation, once each in
// the order of their ids, a batch at a time, and answers how many. A batch the
// database refuses is halved until the object it refuses is found, which is
// left; the error is the last refusal. It ends at the first without around,
// and else once refusals took that long, which it takes off.
func relateEach(ctx context.Context, r repository.Repository, t entity.ObjectType, around *time.Duration) (created int64, refused error) {
	stored := mapper.ObjectTypeToModel(t)
	after, size := int64(math.MinInt64), Batch
	until := after // where the last batch that was refused at its full size ends
	for {
		ids, err := r.ListUnrelated(ctx, stored, after, size)
		if err != nil {
			return created, err
		}
		if len(ids) == 0 {
			return created, refused
		}
		last := ids[len(ids)-1]
		began := time.Now()
		n, err := r.CreateRelationsBetween(ctx, stored, after, last, Batch)
		if err != nil {
			refused = err
			if around == nil {
				return created, err
			}
			if *around -= time.Since(began); *around <= 0 {
				return created, err
			}
			until = max(until, last)
			if len(ids) > 1 {
				size = len(ids) / 2
				continue
			}
		}
		created += n
		if after = last; err != nil || last >= until {
			size = Batch
		}
	}
}
