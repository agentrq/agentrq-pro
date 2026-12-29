// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/agentrq/agentrq-pro/authz/internal/model"
	"github.com/agentrq/agentrq-pro/authz/internal/repository"
)

type key struct {
	t  model.ObjectType
	id int64
}

// memory stands in for the repository, without a database: objects and their
// owners, each owner's organization, and the relations.
type memory struct {
	owners    map[key]int64
	orgs      map[int64]int64 // each owner's Personal organization
	relations map[key]int64
	fills     int

	// fail is the error a method answers, once, after skip calls of it.
	fail map[string]error
	skip map[string]int
	// refuse is what the database says to a relation of this object; dropped
	// ones are not written, without a word.
	refuse  func(key) error
	dropped func(key) bool
	// after is run when a method has been called.
	after func(method string)

	calls []string
	marks []map[key]int64
}

func newMemory() *memory {
	return &memory{owners: map[key]int64{}, orgs: map[int64]int64{}, relations: map[key]int64{}, fail: map[string]error{}, skip: map[string]int{}}
}

func (m *memory) call(method string) error {
	m.calls = append(m.calls, method)
	if m.after != nil {
		m.after(method)
	}
	err, ok := m.fail[method]
	if !ok {
		return nil
	}
	if m.skip[method] > 0 {
		m.skip[method]--
		return nil
	}
	delete(m.fail, method)
	return err
}

// asked are the calls, as one line.
func (m *memory) asked() string { return strings.Join(m.calls, " ") }

func (m *memory) Transaction(_ context.Context, steps func(repository.Repository) error) error {
	if err := m.call("Transaction"); err != nil {
		return err
	}
	relations, fills := maps.Clone(m.relations), m.fills
	err := steps(m)
	if err != nil {
		m.relations, m.fills = relations, fills
	}
	return err
}

func (m *memory) Savepoint(context.Context) error {
	err := m.call("Savepoint")
	if err == nil {
		m.marks = append(m.marks, maps.Clone(m.relations))
	}
	return err
}

func (m *memory) RollbackToSavepoint(context.Context) error {
	err := m.call("RollbackToSavepoint")
	if err == nil {
		m.relations = maps.Clone(m.marks[len(m.marks)-1])
	}
	return err
}

func (m *memory) ReleaseSavepoint(context.Context) error {
	err := m.call("ReleaseSavepoint")
	if err == nil {
		m.marks = m.marks[:len(m.marks)-1]
	}
	return err
}

func (m *memory) right(k key) bool {
	owner, ok := m.owners[k]
	org, of := m.orgs[owner]
	return ok && of && m.relations[k] == org
}

func (m *memory) IsAdmin(context.Context, int64, int64) (bool, error) {
	return false, nil
}

func (m *memory) GetMembership(context.Context, int64, int64, model.ObjectType, int64) (bool, error) {
	return false, repository.ErrNotFound
}

func (m *memory) CountOwned(context.Context, int64, int64, model.ObjectType, int64) (int64, error) {
	return 0, nil
}

func (m *memory) GetOwner(_ context.Context, t model.ObjectType, id int64) (int64, error) {
	if err := m.call("GetOwner"); err != nil {
		return 0, err
	}
	if owner := m.owners[key{t, id}]; owner != 0 {
		return owner, nil
	}
	return 0, repository.ErrNotFound
}

func (m *memory) CountNobodys(_ context.Context, t model.ObjectType, id int64) (int64, error) {
	if owner, there := m.owners[key{t, id}]; there && owner == 0 {
		return 1, nil
	}
	return 0, nil
}

func (m *memory) CountSessions(context.Context, int64, int64, int64) (int64, error) {
	return 0, nil
}

// ids are those of the objects of type t whose owner has an organization, in
// order.
func (m *memory) ids(t model.ObjectType) []int64 {
	var ids []int64
	for k, owner := range m.owners {
		if _, ok := m.orgs[owner]; ok && k.t == t {
			ids = append(ids, k.id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (m *memory) CountObjects(_ context.Context, t model.ObjectType) (n model.Counts, err error) {
	if err := m.call("CountObjects"); err != nil {
		return n, err
	}
	for _, id := range m.ids(t) {
		n.Objects++
		if m.right(key{t, id}) {
			n.Related++
		}
	}
	return n, nil
}

func (m *memory) ListUnrelated(_ context.Context, t model.ObjectType, after int64, most int) ([]int64, error) {
	if err := m.call("ListUnrelated"); err != nil {
		return nil, err
	}
	var ids []int64
	for _, id := range m.ids(t) {
		if _, ok := m.relations[key{t, id}]; !ok && id > after && len(ids) < most {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (m *memory) CountFills(context.Context) (int64, error) {
	return int64(m.fills), m.call("CountFills")
}

func (m *memory) CreateFill(context.Context, model.Fill) error {
	err := m.call("CreateFill")
	if err == nil {
		m.fills = 1
	}
	return err
}

// create writes the relations of the objects of type t that where selects, all
// or, when one is refused, none.
func (m *memory) create(method string, t model.ObjectType, most int, where func(id int64) bool) (int64, error) {
	if err := m.call(method); err != nil {
		return 0, err
	}
	made := map[key]int64{}
	for _, id := range m.ids(t) {
		k := key{t, id}
		if _, ok := m.relations[k]; ok || !where(id) || len(made) == most {
			continue
		}
		if m.refuse != nil {
			if err := m.refuse(k); err != nil {
				return 0, err
			}
		}
		if m.dropped == nil || !m.dropped(k) {
			made[k] = m.orgs[m.owners[k]]
		}
	}
	maps.Copy(m.relations, made)
	return int64(len(made)), nil
}

func (m *memory) CreateRelation(_ context.Context, t model.ObjectType, id int64, most int) (int64, error) {
	return m.create("CreateRelation", t, most, func(o int64) bool { return o == id })
}

func (m *memory) CreateRelationsOfOwner(_ context.Context, t model.ObjectType, owner int64, most int) (int64, error) {
	return m.create("CreateRelationsOfOwner", t, most, func(id int64) bool { return m.owners[key{t, id}] == owner })
}

func (m *memory) CreateRelationsBetween(_ context.Context, t model.ObjectType, after, last int64, most int) (int64, error) {
	return m.create("CreateRelationsBetween", t, most, func(id int64) bool { return id > after && id <= last })
}

func (m *memory) deleteStray(method string, where func(key) bool) (int64, error) {
	if err := m.call(method); err != nil {
		return 0, err
	}
	var n int64
	for k := range m.relations {
		if where(k) && !m.right(k) {
			delete(m.relations, k)
			n++
		}
	}
	return n, nil
}

func (m *memory) DeleteStrayRelations(_ context.Context, t model.ObjectType) (int64, error) {
	return m.deleteStray("DeleteStrayRelations", func(k key) bool { return k.t == t })
}

func (m *memory) DeleteStrayRelationsOfOwner(_ context.Context, t model.ObjectType, owner int64) (int64, error) {
	return m.deleteStray("DeleteStrayRelationsOfOwner", func(k key) bool { return k.t == t && m.owners[k] == owner })
}

func (m *memory) DeleteRelationsWithoutOrganization(context.Context) (int64, error) {
	if err := m.call("DeleteRelationsWithoutOrganization"); err != nil {
		return 0, err
	}
	there := slices.Collect(maps.Values(m.orgs))
	n := len(m.relations)
	maps.DeleteFunc(m.relations, func(_ key, org int64) bool { return !slices.Contains(there, org) })
	return int64(n - len(m.relations)), nil
}

func (m *memory) DeleteRelation(_ context.Context, t model.ObjectType, id int64) error {
	err := m.call("DeleteRelation")
	if err == nil {
		delete(m.relations, key{t, id})
	}
	return err
}

func (m *memory) SaveRelationObject(_ context.Context, t model.ObjectType, oldID, newID int64) error {
	if err := m.call("SaveRelationObject"); err != nil {
		return err
	}
	if org, ok := m.relations[key{t, oldID}]; ok {
		delete(m.relations, key{t, oldID})
		m.relations[key{t, newID}] = org
	}
	return nil
}
