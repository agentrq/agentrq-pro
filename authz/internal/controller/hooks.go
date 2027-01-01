// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/mapper"
	"github.com/agentrq/agentrq-pro/authz/internal/repository"
)

// What the server does keeps the relations true, in the transaction of each
// change, r being on it, whether the add-on is on or not. A deleted machine,
// skill, event, workflow, hook or registration has no hook: its relation stays
// until the next RelateAll, naming an id that is never used again.
//
// What the database refuses of these, as an operator's trigger might, does not
// stop the change itself, unless it is checked only at the commit: a request
// or the next RelateAll repairs what is left.

// ObjectCreated gives a new object its owner's organization.
func ObjectCreated(ctx context.Context, r repository.Repository, t entity.ObjectType, id int64) error {
	stored := mapper.ObjectTypeToModel(t)
	if stored == 0 {
		return nil // of a release after this one, whose add-on knows it
	}
	return unlessRefused(ctx, r, func(tx repository.Repository) error {
		_, err := tx.CreateRelation(ctx, stored, id, Batch)
		return err
	})
}

// ObjectDeleted drops the relation of a deleted workspace or doc.
func ObjectDeleted(ctx context.Context, r repository.Repository, t entity.ObjectType, id int64) error {
	return unlessRefused(ctx, r, func(tx repository.Repository) error {
		return tx.DeleteRelation(ctx, mapper.ObjectTypeToModel(t), id)
	})
}

// WorkspaceMoved gives a workspace moved to another account the organization
// of that one.
func WorkspaceMoved(ctx context.Context, r repository.Repository, id int64) error {
	stored := mapper.ObjectTypeToModel(entity.ObjectWorkspace)
	return unlessRefused(ctx, r, func(tx repository.Repository) error {
		if err := tx.DeleteRelation(ctx, stored, id); err != nil {
			return err
		}
		_, err := tx.CreateRelation(ctx, stored, id, Batch)
		return err
	})
}

// AccountMoved gives everything of an account that was moved whole to the
// account to the organization of that one.
func AccountMoved(ctx context.Context, r repository.Repository, to int64) error {
	return unlessRefused(ctx, r, func(tx repository.Repository) error {
		for _, t := range entity.ObjectTypes {
			stored := mapper.ObjectTypeToModel(t)
			if _, err := tx.DeleteStrayRelationsOfOwner(ctx, stored, to); err != nil {
				return err
			}
			for {
				n, err := tx.CreateRelationsOfOwner(ctx, stored, to, Batch)
				if err != nil {
					return err
				}
				if n < int64(Batch) {
					break
				}
			}
		}
		return nil
	})
}

// WorkspaceIDReset moves a workspace's relation to its new id.
func WorkspaceIDReset(ctx context.Context, r repository.Repository, oldID, newID int64) error {
	return unlessRefused(ctx, r, func(tx repository.Repository) error {
		return tx.SaveRelationObject(ctx, mapper.ObjectTypeToModel(entity.ObjectWorkspace), oldID, newID)
	})
}

// AccountDeleted drops the relations to the organization of a deleted account,
// which the sign-in add-on's hook, which runs first, deleted.
func AccountDeleted(ctx context.Context, r repository.Repository) error {
	return unlessRefused(ctx, r, func(tx repository.Repository) error {
		_, err := tx.DeleteRelationsWithoutOrganization(ctx)
		return err
	})
}

// unlessRefused runs write at a savepoint of the transaction r is on, and logs
// what the database refuses: Postgres would take nothing more in it without
// one. It passes on another transaction's doing, such as a deadlock, which the
// server tries again. It fails when the transaction itself is lost, as SQLite
// gives it up for a full disk or a trigger's RAISE(ROLLBACK): what is written
// next would be outside of it, and stay.
func unlessRefused(ctx context.Context, r repository.Repository, write func(repository.Repository) error) error {
	return r.Transaction(ctx, func(tx repository.Repository) error {
		if err := tx.Savepoint(ctx); err != nil {
			return err
		}
		if refused := write(tx); refused != nil {
			if repository.WrittenMeanwhile(refused) {
				return refused
			}
			if err := tx.RollbackToSavepoint(ctx); err != nil {
				return errors.Join(refused, err)
			}
			zlog.Error().Err(refused).Msg("[authz] the database refused to keep which organization an object belongs to: the change itself is kept, and the next start repairs the rest. Look for a trigger, a rule or a constraint of your own on the table addon_authz_relations")
		}
		return tx.ReleaseSavepoint(ctx)
	})
}
