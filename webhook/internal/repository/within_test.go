// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"
)

func TestWithinIsTheServersOwnTransaction(t *testing.T) {
	db, r := webhookRepo(t)
	ctx := context.Background()
	if err := r.CreateWebhook(ctx, testWebhook(1, 10)); err != nil {
		t.Fatal(err)
	}
	undone := errors.New("undone")
	err := db.Transaction(func(tx *gorm.DB) error {
		ctx, in := ContextOf(tx), Within(tx)
		if err := in.SaveAccountID(ctx, 1, 2); err != nil {
			return err
		}
		if err := in.DeleteAccountWebhooks(ctx, 2); err != nil {
			return err
		}
		if n, err := in.CountWebhooks(ctx, 10); err != nil || n != 0 {
			t.Errorf("in the transaction = %d, %v", n, err)
		}
		return undone
	})
	if !errors.Is(err, undone) {
		t.Fatal(err)
	}
	if w, err := r.GetWebhook(ctx, 1, 10); err != nil || w.UserID != 1 {
		t.Errorf("after it was rolled back = account %d, %v", w.UserID, err)
	}
}

func TestAnErrorReadsAsItsText(t *testing.T) {
	if got := ErrConflict.Error(); got != string(ErrConflict) {
		t.Errorf("Error() = %q", got)
	}
}
