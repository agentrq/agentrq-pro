// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package controller is what an admin can do with the limits.
package controller

import (
	"context"
	"slices"
	"time"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/entity"
	"github.com/agentrq/agentrq-pro/limits/internal/mapper"
	"github.com/agentrq/agentrq-pro/limits/internal/model"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
	"github.com/agentrq/agentrq/backend/audit"
)

type err string

func (e err) Error() string { return string(e) }

// The errors are texts for the admin.
const (
	// ErrNoKind is a kind nothing here has.
	ErrNoKind err = "There is no such limit."
	// ErrValue is a value a limit cannot have.
	ErrValue err = "A limit is a whole number from 0 to 1000000, or unlimited."
	// ErrLeast is 0 for a limit that cannot be 0.
	ErrLeast err = "This limit is a whole number from 1 to 1000000, or unlimited."
	// ErrDefault is a system default that would follow itself.
	ErrDefault err = "__DEFAULT__ stands for the system default, so the system default itself must be a number or unlimited."
)

const (
	// AuditLimitSave is the audit line of a system default set.
	AuditLimitSave audit.Action = "admin.limit.save"
	// AuditLimitDelete is that of one removed.
	AuditLimitDelete audit.Action = "admin.limit.delete"
)

type (
	// Controller keeps the system defaults.
	Controller interface {
		// Limits are the system defaults that are set, and every kind there
		// is, each in the kinds' Order.
		Limits(ctx context.Context) (entity.Limits, error)
		// Save sets the system default for a kind: ErrNoKind, ErrValue,
		// ErrLeast or ErrDefault for what cannot be. It counts from the next thing made;
		// what there is already stays.
		Save(ctx context.Context, kind string, v entity.Value) error
		// Delete removes it, so that there is no limit.
		Delete(ctx context.Context, kind string) error
	}

	// Params are what New makes a Controller from.
	Params struct {
		Repository repository.Repository
		// Kinds are those that can have a limit.
		Kinds func() []limit.Kind
		// NextID is the server's, as addon.Host has it, and Now the time.
		NextID func() int64
		Now    func() time.Time
	}

	controller struct{ Params }
)

// New is a Controller on p.
func New(p Params) Controller { return &controller{p} }

func (c *controller) Limits(ctx context.Context) (entity.Limits, error) {
	rows, err := c.Repository.Defaults(ctx)
	if err != nil {
		return entity.Limits{}, err
	}
	var out entity.Limits
	for _, k := range c.Kinds() {
		kind := mapper.KindToEntity(k)
		out.Kinds = append(out.Kinds, kind)
		if i := slices.IndexFunc(rows, func(r model.Limit) bool { return r.Kind == k.Key }); i >= 0 {
			l := entity.Limit{Kind: kind, Value: mapper.ValueToEntityFromModel(rows[i].Value)}
			if from := deletesFrom(rows[i]); k.Deletes && l.Value > 0 && c.Now().Before(from) {
				l.DeletesFrom = from.UTC()
			}
			out.Set = append(out.Set, l)
		}
	}
	return out, nil
}

// kind is the kind with that key, if there is one.
func (c *controller) kind(key string) (limit.Kind, bool) {
	all := c.Kinds()
	i := slices.IndexFunc(all, func(k limit.Kind) bool { return k.Key == key })
	if i < 0 {
		return limit.Kind{}, false
	}
	return all[i], true
}

// valid is why v cannot be k's system default, or nil.
func valid(k limit.Kind, v entity.Value) error {
	switch {
	case v == entity.Unlimited:
		return nil
	case v == entity.Default:
		return ErrDefault
	case v < 0 || v > entity.MaxValue:
		return ErrValue
	case int64(v) < k.Least:
		return ErrLeast
	}
	return nil
}

func (c *controller) Save(ctx context.Context, kind string, v entity.Value) error {
	k, ok := c.kind(kind)
	if !ok {
		return ErrNoKind
	}
	if err := valid(k, v); err != nil {
		return err
	}
	now := c.Now()
	before, err := c.Repository.SaveDefault(ctx, model.Limit{ID: c.NextID(), CreatedAt: now, UpdatedAt: now, Kind: kind, Value: mapper.ValueToModel(v)})
	if err != nil {
		return err
	}
	audit.SuccessFromContext(ctx, AuditLimitSave).Str("limit", kind).Str("before", shown(before)).Str("after", mapper.ValueToView(v)).Msg("a system default limit was set")
	return nil
}

func (c *controller) Delete(ctx context.Context, kind string) error {
	if _, ok := c.kind(kind); !ok {
		return ErrNoKind
	}
	before, there, err := c.Repository.DeleteDefault(ctx, kind)
	if err != nil || !there {
		return err
	}
	audit.SuccessFromContext(ctx, AuditLimitDelete).Str("limit", kind).Str("before", shown(before)).Str("after", mapper.ValueToView(entity.Unlimited)).Msg("a system default limit was removed")
	return nil
}

// shown is a stored value as the API, and the audit trail, write it.
func shown(stored int64) string { return mapper.ValueToView(mapper.ValueToEntityFromModel(stored)) }
