// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authz/internal/entity"
	"github.com/agentrq/agentrq-pro/authz/internal/model"
)

// conflict is how Postgres says that another transaction was first.
type conflict struct{}

func (conflict) Error() string    { return "first" }
func (conflict) SQLState() string { return "40001" }

func small(t *testing.T, batch int) {
	t.Helper()
	was, long := Batch, AroundFor
	Batch = batch
	t.Cleanup(func() { Batch, AroundFor = was, long })
}

func (m *memory) want(t *testing.T, want map[key]int64) {
	t.Helper()
	if !maps.Equal(m.relations, want) {
		t.Errorf("the relations are %v, want %v", m.relations, want)
	}
}

var (
	ws    = key{model.ObjectWorkspace, 100}
	other = key{model.ObjectWorkspace, 101}
	doc   = key{model.ObjectPano, 100}
)

// three are Ada's workspace and doc, and Bob's workspace, with no relation.
func three() *memory {
	m := newMemory()
	m.orgs[7], m.orgs[8] = 70, 80
	m.owners[ws], m.owners[doc], m.owners[other] = 7, 7, 8
	return m
}

func TestRelateOwners(t *testing.T) {
	m := three()
	if n, err := RelateOwners(ctx, m, entity.ObjectPano, 100); n != 2 || err != nil {
		t.Errorf("%d, %v", n, err)
	}
	m.want(t, map[key]int64{ws: 70, doc: 70})

	if _, err := RelateOwners(ctx, m, entity.ObjectPano, 999); !errors.Is(err, ErrNoObject) {
		t.Errorf("no object: %v", err)
	}
	m.fail["GetOwner"] = down
	if _, err := RelateOwners(ctx, m, entity.ObjectPano, 100); !errors.Is(err, down) || errors.Is(err, ErrNoObject) {
		t.Errorf("not read: %v", err)
	}
	// What the database refuses of one keeps none of the others back.
	m = three()
	m.relations[ws] = 80 // of another than the owner's
	m.fail["CreateRelation"] = down
	if n, err := RelateOwners(ctx, m, entity.ObjectPano, 100); n != 2 || !errors.Is(err, down) {
		t.Errorf("%d, %v", n, err)
	}
	m.want(t, map[key]int64{ws: 70, doc: 70})
}

// The first fill is all or nothing; a fill that met another transaction starts
// over, a few times.
func TestRelateAllFirst(t *testing.T) {
	all := map[key]int64{ws: 70, other: 80, doc: 70}
	m := three()
	if c, err := RelateAll(ctx, m); err != nil || c != (entity.Counts{Objects: 3, Related: 3, Created: 3, First: true}) || m.fills != 1 {
		t.Errorf("%+v, %v", c, err)
	}
	m.want(t, all)

	for _, method := range []string{"Transaction", "DeleteStrayRelations", "ListUnrelated", "CreateRelationsBetween", "CountObjects", "CreateFill"} {
		m := three()
		m.fail[method] = down
		if c, err := RelateAll(ctx, m); !errors.Is(err, down) || !c.First || m.fills != 0 {
			t.Errorf("%s: %+v, %v", method, c, err)
		}
		m.want(t, map[key]int64{})
	}

	m = three()
	m.fail["CreateFill"] = conflict{}
	if c, err := RelateAll(ctx, m); err != nil || c.Created != 3 {
		t.Errorf("again: %+v, %v", c, err)
	}
	m = three()
	m.refuse = func(key) error { return conflict{} }
	if _, err := RelateAll(ctx, m); err == nil || strings.Count(m.asked(), "Transaction") != Attempts {
		t.Errorf("%v, having asked %q", err, m.asked())
	}
}

// A later one is not in one transaction, goes on past what fails, and halves a
// batch the database refuses until the object it refuses is left alone.
func TestRelateAllLater(t *testing.T) {
	small(t, 4)
	objects := func() *memory {
		m := newMemory()
		m.orgs[7], m.fills = 70, 1
		for id := range int64(9) {
			m.owners[key{model.ObjectWorkspace, 100 + id}] = 7
		}
		m.owners[doc] = 7
		return m
	}
	odd := errors.New("odd")
	refuses := func(k key) error {
		if k.id == 102 {
			return odd
		}
		return nil
	}

	m := objects()
	m.refuse = refuses
	c, err := RelateAll(ctx, m)
	if !errors.Is(err, ErrCounts) || !errors.Is(err, odd) || !strings.Contains(err.Error(), "of 9 workspaces, 8 have one") {
		t.Errorf("%+v, %v", c, err)
	}
	if c != (entity.Counts{Objects: 10, Related: 9, Created: 9}) || strings.Contains(m.asked(), "Transaction") {
		t.Errorf("%+v, %v, having asked %q", c, err, m.asked())
	}

	m = objects()
	m.fail["DeleteStrayRelations"] = down
	if c, err := RelateAll(ctx, m); !errors.Is(err, down) || c.Created != 10 || c.Related != 10 {
		t.Errorf("a delete refused: %+v, %v", c, err)
	}

	m = objects()
	m.refuse, AroundFor = refuses, time.Nanosecond
	m.after = func(method string) {
		if method == "CreateRelationsBetween" {
			time.Sleep(time.Microsecond)
		}
	}
	// No time to go around: the batch is left, and the other types are done.
	if c, err := RelateAll(ctx, m); !errors.Is(err, odd) || !errors.Is(err, ErrCounts) || c.Created != 1 {
		t.Errorf("%+v, %v", c, err)
	}
	m.want(t, map[key]int64{doc: 70})

	// An object made before the count is given one by another pass.
	m = objects()
	made := false
	m.after = func(method string) {
		if method == "CountObjects" && !made {
			made, m.owners[key{model.ObjectWorkspace, 200}] = true, 7
		}
	}
	if c, err := RelateAll(ctx, m); err != nil || c.Related != 11 || c.Objects != 11 {
		t.Errorf("%+v, %v", c, err)
	}
}

// What the server does keeps the relations true, at a savepoint of its own.
func TestHooks(t *testing.T) {
	m := three()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(ObjectCreated(ctx, m, entity.ObjectWorkspace, 100))
	must(ObjectCreated(ctx, m, entity.ObjectPano, 100))
	must(ObjectCreated(ctx, m, entity.ObjectWorkspace, 101))
	m.want(t, map[key]int64{ws: 70, doc: 70, other: 80})
	m.owners[other] = 7
	must(WorkspaceMoved(ctx, m, 101))
	m.want(t, map[key]int64{ws: 70, doc: 70, other: 70})
	m.owners[other] = 8
	must(WorkspaceMoved(ctx, m, 101))
	must(WorkspaceIDReset(ctx, m, 100, 150))
	must(ObjectDeleted(ctx, m, entity.ObjectPano, 100))
	m.want(t, map[key]int64{{model.ObjectWorkspace, 150}: 70, other: 80})
	delete(m.orgs, 7)
	must(AccountDeleted(ctx, m))
	m.want(t, map[key]int64{other: 80})

	m.calls = nil
	must(ObjectCreated(ctx, m, "project", 1))
	if len(m.calls) != 0 {
		t.Errorf("of a later release: asked %q", m.asked())
	}
}

// Everything of an account that moved is the other organization's, in as many
// statements as it takes.
func TestAccountMoved(t *testing.T) {
	batch := Batch
	Batch = 1
	t.Cleanup(func() { Batch = batch })
	m := three()
	for _, k := range []key{ws, doc} {
		m.owners[k] = 8
		m.relations[k] = 70
	}
	if err := AccountMoved(ctx, m, 8); err != nil {
		t.Fatal(err)
	}
	m.want(t, map[key]int64{ws: 80, doc: 80, other: 80})
}

func TestHooksWhenTheDatabaseRefuses(t *testing.T) {
	hooks := map[string]func(m *memory) error{
		"CreateRelation":                     func(m *memory) error { return ObjectCreated(ctx, m, entity.ObjectPano, 100) },
		"DeleteRelation":                     func(m *memory) error { return ObjectDeleted(ctx, m, entity.ObjectPano, 100) },
		"SaveRelationObject":                 func(m *memory) error { return WorkspaceIDReset(ctx, m, 100, 101) },
		"DeleteRelationsWithoutOrganization": func(m *memory) error { return AccountDeleted(context.Background(), m) },
	}
	const rolledBack = "Transaction Savepoint %s RollbackToSavepoint ReleaseSavepoint"
	for method, hook := range hooks {
		log := logged(t)
		m := three()
		m.fail[method] = down
		want := strings.Replace(rolledBack, "%s", method, 1)
		if err := hook(m); err != nil || m.asked() != want || !strings.Contains(log.String(), "[authz] the database refused") {
			t.Errorf("%s: %v, having asked %q, logged %s", method, err, m.asked(), log)
		}

		// Another transaction's doing is the server's to try again.
		log.Reset()
		m = three()
		m.fail[method] = conflict{}
		if err := hook(m); !errors.Is(err, conflict{}) || strings.Contains(m.asked(), "Rollback") || log.Len() != 0 {
			t.Errorf("%s: %v, having asked %q", method, err, m.asked())
		}
	}

	// A move the database refuses keeps the relation there was.
	m := three()
	m.fail["DeleteRelation"] = down
	if err := WorkspaceMoved(ctx, m, 100); err != nil || m.asked() != strings.Replace(rolledBack, "%s", "DeleteRelation", 1) {
		t.Errorf("moved: %v, having asked %q", err, m.asked())
	}

	for _, method := range []string{"DeleteStrayRelationsOfOwner", "CreateRelationsOfOwner"} {
		m := three()
		m.fail[method] = down
		if err := AccountMoved(ctx, m, 8); err != nil || !strings.HasSuffix(m.asked(), method+" RollbackToSavepoint ReleaseSavepoint") {
			t.Errorf("all moved, %s: %v, having asked %q", method, err, m.asked())
		}
	}

	lost := errors.New("lost")
	for _, at := range []string{"Savepoint", "RollbackToSavepoint", "ReleaseSavepoint"} {
		m := three()
		m.fail[at] = lost
		if at == "RollbackToSavepoint" {
			m.fail["DeleteRelation"] = down
		}
		err := ObjectDeleted(ctx, m, entity.ObjectPano, 100)
		if !errors.Is(err, lost) || at == "RollbackToSavepoint" && !errors.Is(err, down) {
			t.Errorf("%s: %v", at, err)
		}
	}
}
