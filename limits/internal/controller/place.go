// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/agentrq/agentrq-pro/internal/limit"
	"github.com/agentrq/agentrq-pro/limits/internal/repository"
)

// Place is how many places of kind there are, and by how many the
// organization of account is over them with what was made last: r is on the
// transaction that made it, and count how many there are in it. Who takes a
// place in the same organization, or in that of one of others, meanwhile waits
// until that transaction ends, on every server on the database, and then
// counts what it made too.
func Place(ctx context.Context, r repository.Repository, account int64, others []int64, kind string, count func() (int64, error)) (places, over int64, err error) {
	// Read at each time, so an admin's change counts at once and everywhere.
	set, err := r.GetDefault(ctx, kind)
	// No number, or one below 0, is no limit.
	if errors.Is(err, repository.ErrNotFound) || err == nil && set.Value < 0 {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	// A limit is an organization's. Everyone gets theirs before their first
	// request is answered, so only an account being deleted has none. Always
	// held in the order of the accounts, or two people who share a team would
	// each wait for the other.
	asked := false
	for _, a := range slices.Compact(slices.Sorted(slices.Values(append([]int64{account}, others...)))) {
		held, err := r.HoldOrganization(ctx, a)
		// The transaction is the server's, so it cannot be started over here.
		if repository.WrittenMeanwhile(err) {
			return 0, 0, fmt.Errorf("%w: %w", limit.ErrMeanwhile, err)
		}
		if err != nil {
			return 0, 0, err
		}
		asked = asked || held && a == account
	}
	if !asked {
		return 0, 0, nil
	}
	n, err := count()
	return set.Value, max(n-set.Value, 0), err
}
