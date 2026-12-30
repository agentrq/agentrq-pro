// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

import (
	"cmp"
	"context"
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// An account's export reads its own webhooks alone, without their secrets, and
// none whose workspace is gone.
func TestAccountWebhooks(t *testing.T) {
	onEachDatabase(t, func(t *testing.T, r Repository) {
		ctx := context.Background()
		db := r.(*repository).conn(ctx)
		if err := db.Exec("CREATE TABLE workspaces (id bigint, user_id bigint, name text, fork_of_id bigint)").Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("INSERT INTO workspaces VALUES (10, 1, 'site', 0), (11, 1, 'fork', 10), (12, 1, 'lab', 0), (20, 2, 'theirs', 0)").Error; err != nil {
			t.Fatal(err)
		}
		for id, workspace := range map[int64]int64{4: 10, 3: 12, 5: 10, 6: 20, 7: 99} {
			w := testWebhook(id, workspace)
			w.PrevSecret = "p"
			if id == 5 {
				w.UserID = 482467435371298900 // the account's former id
			}
			if err := r.CreateWebhook(ctx, w); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.AccountWebhooks(ctx, 1)
		if err != nil || len(got) != 3 {
			t.Fatalf("read %+v, %v", got, err)
		}
		slices.SortFunc(got, func(a, b model.Webhook) int { return cmp.Compare(a.ID, b.ID) })
		if got[0].ID != 3 || got[1].ID != 4 || got[2].ID != 5 {
			t.Errorf("read %+v", got)
		}
		if got[0].Secret != "" || got[0].PrevSecret != "" || got[0].URL != "https://example.com/hook" {
			t.Errorf("read as %+v", got[0])
		}
		own, err := r.OwnWorkspaces(ctx, 1)
		names := map[string]int64{}
		for _, w := range own {
			names[w.Name] = w.ForkOfID
		}
		if err != nil || len(own) != 3 || names["fork"] != 10 {
			t.Errorf("workspaces %+v, %v", own, err)
		}
	})
}
