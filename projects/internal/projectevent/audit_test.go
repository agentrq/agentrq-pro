// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectevent

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/mustafaturan/monoflake"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq/backend/audit"
)

func TestALinkSharingADocIsAuditedAsAShare(t *testing.T) {
	var buf bytes.Buffer
	old := zlog.Logger
	zlog.Logger = zerolog.New(&buf)
	t.Cleanup(func() { zlog.Logger = old })
	ctx := audit.ContextWithClient(context.Background(), audit.Client{Actor: audit.ActorUser, RequestSource: audit.RequestSourceAPI, UserID: "0u"})
	AuditPanoShare(ctx, 1, 9)
	var l map[string]any
	if err := json.Unmarshal(buf.Bytes(), &l); err != nil {
		t.Fatalf("%v: %s", err, buf.String())
	}
	if l["audit"] != float64(1) || l["action"] != "pano.share" || l["pano_doc_id"] != monoflake.ID(9).String() ||
		l["team_id"] != monoflake.ID(1).String() || l["actor"] != "user" || l["user_id"] != "0u" {
		t.Errorf("line %v", l)
	}
}
