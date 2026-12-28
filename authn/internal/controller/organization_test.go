// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

const errDown err = "database unavailable"

// fakeRepository holds the Personal organizations by account. Each step fails
// with its error, a read of the default only from the nth on.
type fakeRepository struct {
	repository.Repository // what these tests never ask for

	personal map[int64]model.Personal
	// raced has another request make the organization first.
	raced                               bool
	read, create, missing, organization error
	readFrom, reads                     int
	move                                error
	did                                 []string
	moved                               []entity.Move
	joined                              []model.Joined
	list                                error
	snapshot                            bool
}

func (f *fakeRepository) GetPersonalID(_ context.Context, userID int64) (int64, error) {
	if f.reads++; f.read != nil && f.reads >= f.readFrom {
		return 0, f.read
	}
	p, ok := f.personal[userID]
	if !ok {
		return 0, repository.ErrNotFound
	}
	return p.Organization.ID, nil
}

func (f *fakeRepository) Transaction(_ context.Context, steps func(repository.Repository) error) error {
	return steps(f)
}

func (f *fakeRepository) SnapshotTransaction(_ context.Context, steps func(repository.Repository) error) error {
	f.snapshot = true
	defer func() { f.snapshot = false }()
	return steps(f)
}

// HoldWrites is how a move and a start begin.
func (f *fakeRepository) HoldWrites(context.Context) error {
	if f.snapshot {
		f.did = append(f.did, "create")
		return nil
	}
	f.did = append(f.did, "move")
	return f.move
}

func (f *fakeRepository) CreateMember(_ context.Context, m model.Member) (bool, error) {
	if f.create != nil {
		return false, f.create
	}
	if f.raced {
		f.personal[m.UserID] = model.Personal{Organization: model.Organization{ID: 99}, Member: m}
		return false, nil
	}
	f.personal[m.UserID] = model.Personal{Member: m}
	return true, nil
}

func (f *fakeRepository) GetGuest(context.Context, int64) (model.Guest, error) {
	return model.Guest{}, repository.ErrNotFound
}

func (f *fakeRepository) DeleteGuest(context.Context, int64) error { return nil }

func (f *fakeRepository) CountAccounts(context.Context, int64) (int64, error) { return 1, nil }

func (f *fakeRepository) CreateOrganization(_ context.Context, o model.Organization) error {
	for user, p := range f.personal {
		if p.Member.OrganizationID == o.ID {
			p.Organization = o
			f.personal[user] = p
		}
	}
	return nil
}

func (f *fakeRepository) TellNew(context.Context, int64) error { return nil }

func (f *fakeRepository) MemberLeft(context.Context, addon.MemberLeft) error { return nil }

func (f *fakeRepository) MemberAdded(context.Context, int64, int64) error { return nil }

func (f *fakeRepository) HasAdmin(_ context.Context, userID, accountID int64) (bool, error) {
	return userID == 7 && accountID == 9, f.list
}

func (f *fakeRepository) ListAccountsWithoutPersonal(context.Context) ([]int64, error) {
	return []int64{8}, nil
}

func (f *fakeRepository) CreateMembers(_ context.Context, ms []model.Member) error {
	for _, m := range ms {
		f.personal[m.UserID] = model.Personal{Member: m}
	}
	return nil
}

func (f *fakeRepository) CreateOrganizations(ctx context.Context, os []model.Organization) error {
	for _, o := range os {
		if err := f.CreateOrganization(ctx, o); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeRepository) CountPersonal(context.Context) (model.Counts, error) {
	return model.Counts{Accounts: 3, Members: 3, Organizations: 3}, f.missing
}

func (f *fakeRepository) GetOrganization(_ context.Context, id int64) (model.Organization, error) {
	for _, p := range f.personal {
		if p.Organization.ID == id {
			return p.Organization, f.organization
		}
	}
	return model.Organization{}, repository.ErrNotFound
}

func (f *fakeRepository) ListMembers(_ context.Context, id int64) ([]model.Member, error) {
	for _, p := range f.personal {
		if p.Organization.ID == id {
			return []model.Member{p.Member, {ID: 500, UserID: 5, OrganizationID: id, Role: model.RoleMember}}, nil
		}
	}
	return nil, nil
}

func (f *fakeRepository) HasMember(_ context.Context, userID, accountID int64) (bool, error) {
	return userID == 7 && accountID == 8, f.list
}

func (f *fakeRepository) HasOthers(_ context.Context, accountID int64) (bool, error) {
	return accountID == 8, f.list
}

func (f *fakeRepository) ListJoined(context.Context, int64) ([]model.Joined, error) {
	return f.joined, f.list
}

func (f *fakeRepository) CountMembers(context.Context, int64) (int64, error) { return 0, nil }

func (f *fakeRepository) SaveMemberID(_ context.Context, oldID, newID int64) error {
	f.moved = append(f.moved, entity.Move{OldID: oldID, NewID: newID})
	return nil
}

func (f *fakeRepository) SaveMemberUser(context.Context, int64, int64) error { return nil }

func (f *fakeRepository) SaveInviter(context.Context, int64, int64) error { return nil }

// fakePeople knows account 7 alone.
type fakePeople struct{ err error }

func (f fakePeople) People(_ context.Context, ids []int64) (map[int64]entity.Account, error) {
	out := map[int64]entity.Account{}
	if slices.Contains(ids, 7) {
		out[7] = entity.Account{ID: 7, Name: "Ada"}
	}
	return out, f.err
}

// orgsOn is an Organizations on f, with what it counted.
func orgsOn(f *fakeRepository, people error, resets func() ([]addon.AccountIDReset, error)) (Organizations, *[]addon.Count) {
	if f.personal == nil {
		f.personal = map[int64]model.Personal{}
	}
	counted := &[]addon.Count{}
	next := int64(70)
	return NewOrganizations(OrganizationsParams{
		Repository: f, People: fakePeople{people},
		NextID:          func() int64 { next++; return next },
		Count:           func(_ context.Context, c addon.Count) { *counted = append(*counted, c) },
		AccountIDResets: func(_ context.Context, since time.Time) ([]addon.AccountIDReset, error) { return resets() },
		HasPlans:        func() bool { return false },
	}), counted
}

// logged is what the test logs.
func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	before := zlog.Logger
	zlog.Logger = zerolog.New(&b)
	t.Cleanup(func() { zlog.Logger = before })
	return &b
}

// A person's organization is made once, counted and audited once.
func TestIDOf(t *testing.T) {
	log := logged(t)
	f := &fakeRepository{}
	o, counted := orgsOn(f, nil, nil)
	for range 2 {
		if id, err := o.IDOf(context.Background(), 7); id != 71 || err != nil {
			t.Errorf("answered %d, %v", id, err)
		}
	}
	if p := f.personal[7]; p.Member.ID != 7 || p.Member.Role != model.RoleAdmin || p.Organization.Name != "Personal" || p.Organization.Plan != model.PlanFree || p.Organization.CreatedAt.IsZero() {
		t.Errorf("made %+v", p)
	}
	if want := []addon.Count{{Action: "organization_create", UserID: 7, Actor: "human"}}; !reflect.DeepEqual(*counted, want) {
		t.Errorf("counted %+v", *counted)
	}
	if n := strings.Count(log.String(), `"action":"organization.create"`); n != 1 || !strings.Contains(log.String(), `"user_id":"00000000007"`) {
		t.Errorf("logged %s", log)
	}
	if len(Telemetry) != 6 || Telemetry[0].Name != (*counted)[0].Action {
		t.Errorf("registers %+v", Telemetry)
	}
}

// Of two requests at once, the one that comes second answers the first one's.
func TestIDOfARace(t *testing.T) {
	o, counted := orgsOn(&fakeRepository{raced: true}, nil, nil)
	if id, err := o.IDOf(context.Background(), 7); id != 99 || err != nil || len(*counted) != 0 {
		t.Errorf("answered %d, %v; counted %+v", id, err, *counted)
	}
}

// A failure is never answered as an organization.
func TestIDOfFails(t *testing.T) {
	for name, c := range map[string]struct {
		f    fakeRepository
		want error
	}{
		"not read":           {fakeRepository{read: errDown}, errDown},
		"not made":           {fakeRepository{create: errDown}, errDown},
		"not read once made": {fakeRepository{read: errDown, readFrom: 2}, errDown},
		"no account":         {fakeRepository{create: repository.ErrNotFound}, ErrNoAccount},
	} {
		o, counted := orgsOn(&c.f, nil, nil)
		if id, err := o.IDOf(context.Background(), 7); id != 0 || !errors.Is(err, c.want) || len(*counted) != 0 {
			t.Errorf("%s: answered %d, %v; counted %+v", name, id, err, *counted)
		}
		if org, err := o.Of(context.Background(), 7); !reflect.DeepEqual(org, entity.Organization{}) || !errors.Is(err, c.want) {
			t.Errorf("%s: answered %+v, %v", name, org, err)
		}
	}
}

func TestOf(t *testing.T) {
	o, _ := orgsOn(&fakeRepository{}, nil, nil)
	org, err := o.Of(context.Background(), 7)
	want := []entity.Member{{Account: entity.Account{ID: 7, Name: "Ada"}, Role: entity.RoleAdmin}, {Account: entity.Account{ID: 5}, Role: entity.RoleMember}}
	for i := range org.Members {
		org.Members[i].JoinedAt = time.Time{} // TestOrganizationToEntity
	}
	if err != nil || org.ID != 71 || org.Name != "Personal" || org.Plan != entity.PlanLicensed || !reflect.DeepEqual(org.Members, want) {
		t.Errorf("answered %+v, %v", org, err)
	}
	for name, c := range map[string]struct {
		f      fakeRepository
		people error
	}{"the organization": {fakeRepository{organization: errDown}, nil}, "its people": {fakeRepository{}, errDown}} {
		o, _ := orgsOn(&c.f, c.people, nil)
		if org, err := o.Of(context.Background(), 7); !errors.Is(err, errDown) || org.ID != 0 {
			t.Errorf("%s not read: %+v, %v", name, org, err)
		}
	}
	gone, _ := orgsOn(&fakeRepository{organization: repository.ErrNotFound}, nil, nil)
	if org, err := gone.Of(context.Background(), 7); !errors.Is(err, ErrNoAccount) || org.ID != 0 {
		t.Errorf("deleted: %+v, %v", org, err)
	}
}

func TestWorksOn(t *testing.T) {
	o, _ := orgsOn(&fakeRepository{}, nil, nil)
	for account, want := range map[int64]bool{8: true, 9: false} {
		if may, err := o.WorksOn(context.Background(), 7, account); may != want || err != nil {
			t.Errorf("on %d: %v, %v", account, may, err)
		}
	}
	for account, want := range map[int64]bool{8: false, 9: true} {
		if is, err := o.Admin(context.Background(), 7, account); is != want || err != nil {
			t.Errorf("an admin on %d: %v, %v", account, is, err)
		}
	}
	o, _ = orgsOn(&fakeRepository{list: errDown}, nil, nil)
	if _, err := o.WorksOn(context.Background(), 7, 8); !errors.Is(err, errDown) {
		t.Errorf("not read, it answers %v", err)
	}
	if _, err := o.Admin(context.Background(), 7, 9); !errors.Is(err, errDown) {
		t.Errorf("not read, it answers %v", err)
	}
}

func TestShared(t *testing.T) {
	o, _ := orgsOn(&fakeRepository{}, nil, nil)
	for account, want := range map[int64]bool{8: true, 9: false} {
		if shared, err := o.Shared(context.Background(), account); shared != want || err != nil {
			t.Errorf("%d: %v, %v", account, shared, err)
		}
	}
	o, _ = orgsOn(&fakeRepository{list: errDown}, nil, nil)
	if _, err := o.Shared(context.Background(), 8); !errors.Is(err, errDown) {
		t.Errorf("not read, it answers %v", err)
	}
}

// Where a person can work: their own is there from the first, and one whose
// account is gone is not.
func TestWorkplaces(t *testing.T) {
	joined := []model.Joined{{AccountID: 8, Name: "Personal", Role: model.RoleAdmin}, {AccountID: 7, Name: "Personal", Role: model.RoleMember}, {AccountID: 5, Name: "Personal", Role: model.RoleMember}}
	f := &fakeRepository{joined: joined}
	o, counted := orgsOn(f, nil, nil)
	got, err := o.Workplaces(context.Background(), 8)
	want := []entity.Workplace{{AccountID: 8, Name: "Personal", Role: entity.RoleAdmin}, {AccountID: 7, Name: "Ada", Role: entity.RoleMember}}
	if err != nil || !slices.Equal(got, want) || len(*counted) != 1 {
		t.Errorf("answered %+v, %v, counted %v, want %+v", got, err, *counted, want)
	}
	for name, c := range map[string]struct {
		f      fakeRepository
		people error
	}{"their own": {fakeRepository{read: errDown}, nil}, "the list": {fakeRepository{list: errDown}, nil}, "the people": {fakeRepository{joined: joined}, errDown}} {
		o, _ := orgsOn(&c.f, c.people, nil)
		if got, err := o.Workplaces(context.Background(), 8); got != nil || !errors.Is(err, errDown) {
			t.Errorf("%s not read: %+v, %v", name, got, err)
		}
	}
}

// A start moves the rows of an account that got another id first: root would
// have two organizations otherwise.
func TestCatchUp(t *testing.T) {
	log := logged(t)
	f := &fakeRepository{}
	o, counted := orgsOn(f, nil, func() ([]addon.AccountIDReset, error) { return []addon.AccountIDReset{{OldID: 42, NewID: 1}}, nil })
	if err := o.CatchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.did, []string{"move", "create"}) || !slices.Equal(f.moved, []entity.Move{{OldID: 42, NewID: 1}}) || f.personal[8].Member.UserID != 8 {
		t.Errorf("did %v, moved %v, made %v", f.did, f.moved, f.personal)
	}
	if !strings.Contains(log.String(), `"accounts":3,"organizations":3,"admins":3,"created":1`) || len(*counted) != 0 {
		t.Errorf("logged %s; counted %+v", log, *counted)
	}
}

func TestCatchUpFails(t *testing.T) {
	for name, c := range map[string]struct {
		f    fakeRepository
		log  error
		want error
		did  []string
	}{
		"the resets not read":     {fakeRepository{}, errDown, ErrReadResets, nil},
		"the rows not moved":      {fakeRepository{move: errDown}, nil, ErrMoveMembers, []string{"move"}},
		"the counts do not match": {fakeRepository{missing: ErrCounts}, nil, ErrPersonal, []string{"move", "create"}},
	} {
		log := logged(t)
		o, _ := orgsOn(&c.f, nil, func() ([]addon.AccountIDReset, error) { return nil, c.log })
		if err := o.CatchUp(context.Background()); !errors.Is(err, c.want) || !slices.Equal(c.f.did, c.did) || log.Len() != 0 {
			t.Errorf("%s: %v, did %v, logged %s", name, err, c.f.did, log)
		}
	}
}
