// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// deletingRepository is one organization, of person 7's, with what each step
// of a deletion reads of it. A step named in fail fails.
type deletingRepository struct {
	repository.Repository // what these tests never ask for

	mu              sync.Mutex
	fail            map[string]error
	gone            bool
	people, others  int64
	did             []string
	toEmpty         []model.Deleted
	due             bool
	emptiedAccount  int64
	settled         time.Duration
	deletedAccounts []int64
	frozen          []int64
	// deletedID is the deleted organization of the account, 0 for none.
	deletedID int64
	guest     model.Guest
}

func (f *deletingRepository) GetDeleted(context.Context, int64) (model.Deleted, error) {
	err := f.step("deleted one")
	if err == nil && f.deletedID == 0 {
		err = repository.ErrNotFound
	}
	return model.Deleted{OrganizationID: f.deletedID, DeletedAt: time.Now().Add(-time.Minute)}, err
}

func (f *deletingRepository) DeleteDeleted(context.Context, int64) (bool, error) {
	return !f.gone, f.step("delete deleted")
}

func (f *deletingRepository) DeleteMembersOf(context.Context, int64) error {
	return f.step("members of")
}

func (f *deletingRepository) SaveGuest(_ context.Context, g model.Guest) error {
	f.guest = g
	return f.step("guest")
}

func (f *deletingRepository) step(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did = append(f.did, name)
	return f.fail[name]
}

func (f *deletingRepository) Transaction(_ context.Context, steps func(repository.Repository) error) error {
	return steps(f)
}

func (f *deletingRepository) HoldPerson(context.Context, int64) error { return f.step("person") }

func (f *deletingRepository) HoldOrganization(context.Context, int64) (bool, error) {
	return !f.gone, f.step("hold")
}

func (f *deletingRepository) GetOrganization(context.Context, int64) (model.Organization, error) {
	return model.Organization{ID: 70, Name: "Personal"}, f.step("get")
}

// GetMember has everybody found the organization they ask about, under their
// own id: as of a Personal one.
func (f *deletingRepository) GetMember(_ context.Context, _, userID int64) (model.Member, error) {
	return model.Member{ID: userID, UserID: userID}, f.step("member")
}

func (f *deletingRepository) CountElsewhere(context.Context, int64, int64) (int64, error) {
	return f.others, f.step("elsewhere")
}

func (f *deletingRepository) DeleteInvitationsOf(context.Context, int64) error {
	return f.step("invitations")
}

func (f *deletingRepository) CountPeople(context.Context, int64) (int64, error) {
	return f.people, f.step("people")
}

func (f *deletingRepository) SaveDeleted(context.Context, int64, time.Time) (bool, error) {
	return true, f.step("delete")
}

func (f *deletingRepository) TellDeleted(context.Context, int64) error { return f.step("tell") }

func (f *deletingRepository) ListMembers(context.Context, int64) ([]model.Member, error) {
	return make([]model.Member, f.people), f.step("members")
}

func (f *deletingRepository) ListDeletedAccounts(context.Context) ([]int64, error) {
	return f.deletedAccounts, f.step("closed")
}

func (f *deletingRepository) ListFrozen(context.Context) ([]int64, error) {
	return f.frozen, f.step("frozen")
}

func (f *deletingRepository) ListToEmpty(context.Context) ([]model.Deleted, error) {
	err := f.step("list")
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.toEmpty, err
}

func (f *deletingRepository) HoldToEmpty(context.Context, int64) (bool, error) {
	return f.due, f.step("due")
}

func (f *deletingRepository) SaveEmptied(_ context.Context, account int64, at, deletedBy time.Time) error {
	f.emptiedAccount, f.settled = account, at.Sub(deletedBy)
	return f.step("emptied")
}

// deletingOrganizations has everyone's organization be 70.
type deletingOrganizations struct {
	Organizations
	err error
}

func (o deletingOrganizations) IDOf(context.Context, int64) (int64, error) { return 70, o.err }

func oneLeft() *deletingRepository {
	return &deletingRepository{people: 1, others: 1, fail: map[string]error{}, due: true}
}

func deletionsOn(f *deletingRepository, change func(p *DeletionsParams)) Deletions {
	p := DeletionsParams{
		Repository:    f,
		Organizations: deletingOrganizations{},
		Count:         func(context.Context, addon.Count) {},
		ClosedChanged: func(context.Context) error { return nil },
		EmptyAccount: func(_ context.Context, _ int64, due func(repository.Repository) error) error {
			return due(f)
		},
		Every: time.Hour, Grace: time.Second,
	}
	if change != nil {
		change(&p)
	}
	return NewDeletions(p)
}

var owner = entity.Acting{PersonID: 7, AccountID: 7}

// A deletion is by the person whose organization it is, names it, and leaves
// nobody without one: then it is marked, counted and written to the trail, and
// the accounts to close are read again, whether that can be done or not.
func TestDelete(t *testing.T) {
	log := logged(t)
	f := oneLeft()
	var counted []addon.Count
	closed := 0
	d := deletionsOn(f, func(p *DeletionsParams) {
		p.Count = func(_ context.Context, c addon.Count) { counted = append(counted, c) }
		p.ClosedChanged = func(context.Context) error { closed++; return errDown }
	})
	for range 2 { // the second finds the job about to look
		if err := d.Delete(context.Background(), owner, " Personal "); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"person", "hold", "get", "member", "elsewhere", "invitations", "people", "delete", "tell"}; !slices.Equal(f.did[:9], want) {
		t.Errorf("did %q", f.did)
	}
	if want := (addon.Count{Action: "organization_delete", UserID: 7, Actor: "human"}); len(counted) != 2 || !reflect.DeepEqual(counted[0], want) || closed != 2 {
		t.Errorf("counted %+v, closed %d", counted, closed)
	}
	if n := strings.Count(log.String(), `"action":"organization.delete"`); n != 2 || !strings.Contains(log.String(), "closed only when the list is next read") {
		t.Errorf("logged %s", log)
	}
}

func TestDeleteRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		by     entity.Acting
		typed  string
		change func(f *deletingRepository)
		want   error
	}{
		"another's":            {by: entity.Acting{PersonID: 8, AccountID: 7}, want: ErrNotFounder},
		"root's":               {by: entity.Acting{PersonID: 1, AccountID: 1}, want: ErrRoot},
		"gone already":         {change: func(f *deletingRepository) { f.gone = true }, want: ErrNoAccount},
		"deleted already":      {change: func(f *deletingRepository) { f.fail["get"] = repository.ErrNotFound }, want: ErrNoAccount},
		"not named":            {typed: "personal", want: ErrNameNotTyped},
		"the only one":         {change: func(f *deletingRepository) { f.others = 0 }, want: ErrOnlyOne},
		"others in it":         {change: func(f *deletingRepository) { f.people = 2 }, want: ErrNotAlone},
		"the person unheld":    {change: func(f *deletingRepository) { f.fail["person"] = errDown }, want: errDown},
		"unheld":               {change: func(f *deletingRepository) { f.fail["hold"] = errDown }, want: errDown},
		"unread":               {change: func(f *deletingRepository) { f.fail["get"] = errDown }, want: errDown},
		"the others unread":    {change: func(f *deletingRepository) { f.fail["elsewhere"] = errDown }, want: errDown},
		"invitations stay":     {change: func(f *deletingRepository) { f.fail["invitations"] = errDown }, want: errDown},
		"the people uncounted": {change: func(f *deletingRepository) { f.fail["people"] = errDown }, want: errDown},
		"not marked":           {change: func(f *deletingRepository) { f.fail["delete"] = errDown }, want: errDown},
		"another add-on says":  {change: func(f *deletingRepository) { f.fail["tell"] = errDown }, want: errDown},
	} {
		f := oneLeft()
		if c.change != nil {
			c.change(f)
		}
		if c.by == (entity.Acting{}) {
			c.by = owner
		}
		if c.typed == "" {
			c.typed = "Personal"
		}
		d := deletionsOn(f, func(p *DeletionsParams) {
			p.ClosedChanged = func(context.Context) error { t.Error(name, ": closed"); return nil }
		})
		if err := d.Delete(context.Background(), c.by, c.typed); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	unknown := deletionsOn(oneLeft(), func(p *DeletionsParams) { p.Organizations = deletingOrganizations{err: errDown} })
	if err := unknown.Delete(context.Background(), owner, "Personal"); !errors.Is(err, errDown) {
		t.Error(err)
	}
}

func TestDeletable(t *testing.T) {
	for name, c := range map[string]struct {
		by     entity.Acting
		change func(f *deletingRepository)
		want   bool
		err    error
	}{
		"alone, in another": {by: owner, want: true},
		"another's":         {by: entity.Acting{PersonID: 8, AccountID: 7}},
		"root's":            {by: entity.Acting{PersonID: 1, AccountID: 1}},
		"others in it":      {by: owner, change: func(f *deletingRepository) { f.people = 2 }},
		"the only one":      {by: owner, change: func(f *deletingRepository) { f.others = 0 }},
		"members unread":    {by: owner, change: func(f *deletingRepository) { f.fail["members"] = errDown }, err: errDown},
		"others unread":     {by: owner, change: func(f *deletingRepository) { f.fail["elsewhere"] = errDown }, err: errDown},
	} {
		f := oneLeft()
		if c.change != nil {
			c.change(f)
		}
		if got, err := deletionsOn(f, nil).Deletable(context.Background(), c.by); got != c.want && c.err == nil || !errors.Is(err, c.err) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	unknown := deletionsOn(oneLeft(), func(p *DeletionsParams) { p.Organizations = deletingOrganizations{err: errDown} })
	if _, err := unknown.Deletable(context.Background(), owner); !errors.Is(err, errDown) {
		t.Error(err)
	}
}

// The accounts of deleted organizations are closed, those of who is out of
// one, and what another add-on names.
func TestClosedAccounts(t *testing.T) {
	f := oneLeft()
	f.deletedAccounts, f.frozen = []int64{7}, []int64{90, 91}
	d := deletionsOn(f, nil)
	if ids, err := d.ClosedAccounts(context.Background()); err != nil || !slices.Equal(ids, []int64{7, 90, 91}) {
		t.Errorf("%v, %v", ids, err)
	}
	d.AlsoClosed(func(context.Context) ([]int64, error) { return []int64{8}, errDown })
	if ids, err := d.ClosedAccounts(context.Background()); !errors.Is(err, errDown) || !slices.Equal(ids, []int64{7, 90, 91, 8}) {
		t.Errorf("%v, %v", ids, err)
	}
	for _, step := range []string{"frozen", "closed"} {
		f.fail = map[string]error{step: errDown}
		if ids, err := d.ClosedAccounts(context.Background()); !errors.Is(err, errDown) || ids != nil {
			t.Errorf("%s not read: %v, %v", step, ids, err)
		}
	}
}

// A deleted organization is let go of, its account emptied first, and its
// founder is then somebody who made none. Any step that fails ends it there.
func TestForget(t *testing.T) {
	ctx := context.Background()
	whole := []string{"deleted one", "due", "delete deleted", "members of", "guest"}
	forgetting := func(change func(f *deletingRepository), params func(p *DeletionsParams)) (*deletingRepository, int, error) {
		f := oneLeft()
		f.deletedID = 70
		if change != nil {
			change(f)
		}
		told := 0
		d := deletionsOn(f, func(p *DeletionsParams) {
			p.ClosedChanged = func(context.Context) error { told++; return io.ErrUnexpectedEOF }
			if params != nil {
				params(p)
			}
		})
		return f, told, d.Forget(ctx, 7)
	}

	f, told, err := forgetting(nil, nil)
	if err != nil || told != 1 || !slices.Equal(f.did, whole) || f.guest.ID != 7 || f.guest.InvitationID != 0 || f.guest.CreatedAt.IsZero() {
		t.Errorf("%v, told %d, did %v, %+v", err, told, f.did, f.guest)
	}
	// Emptied for the last time already.
	f, _, err = forgetting(func(f *deletingRepository) { f.due = false }, nil)
	if err != nil || !slices.Equal(f.did, whole) {
		t.Errorf("emptied already: %v, did %v", err, f.did)
	}
	f, told, err = forgetting(func(f *deletingRepository) { f.deletedID = 0 }, nil)
	if err != nil || told != 0 || !slices.Equal(f.did, whole[:1]) {
		t.Errorf("none deleted: %v, told %d, did %v", err, told, f.did)
	}
	// Another request got there first.
	f, told, err = forgetting(func(f *deletingRepository) { f.gone = true }, nil)
	if err != nil || told != 0 || !slices.Equal(f.did, whole[:3]) {
		t.Errorf("gone meanwhile: %v, told %d, did %v", err, told, f.did)
	}
	for i, step := range whole {
		f, told, err := forgetting(func(f *deletingRepository) { f.fail[step] = io.ErrClosedPipe }, nil)
		if !errors.Is(err, io.ErrClosedPipe) || told != 0 || !slices.Equal(f.did, whole[:i+1]) {
			t.Errorf("%s fails: %v, told %d, did %v", step, err, told, f.did)
		}
	}
	// Until every server has heard of the closing, nothing of it is touched.
	f, _, err = forgetting(nil, func(p *DeletionsParams) { p.Heard = time.Hour })
	if !errors.Is(err, ErrDeleting) || !slices.Equal(f.did, whole[:1]) {
		t.Errorf("deleted just now: %v, did %v", err, f.did)
	}
	// A panic while it is emptied is not taken for emptied.
	f = oneLeft()
	f.deletedID = 70
	d := deletionsOn(f, func(p *DeletionsParams) {
		p.EmptyAccount = func(context.Context, int64, func(repository.Repository) error) error { panic("an add-on's hook") }
	})
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic was taken for emptied")
			}
		}()
		_ = d.Forget(ctx, 7)
	}()
	if !slices.Equal(f.did, whole[:1]) {
		t.Errorf("after a panic it did %v", f.did)
	}
}

// Every account still to be emptied is, though one before it fails; one that
// is not to be any more, or is gone, is no failure.
func TestEmpty(t *testing.T) {
	f := oneLeft()
	f.toEmpty = []model.Deleted{{OrganizationID: 70, AccountID: 7}, {OrganizationID: 80, AccountID: 8}, {OrganizationID: 90, AccountID: 9}}
	var asked []int64
	answers := map[int64]error{7: errDown, 8: addon.ErrNotFound}
	d := deletionsOn(f, func(p *DeletionsParams) {
		p.EmptyAccount = func(_ context.Context, account int64, due func(repository.Repository) error) error {
			asked = append(asked, account)
			if err := answers[account]; err != nil {
				return err
			}
			return due(f)
		}
	})
	if err := d.Empty(context.Background()); !errors.Is(err, errDown) || !errors.Is(err, ErrEmpty) || !strings.Contains(err.Error(), "organization 70") {
		t.Error(err)
	}
	if !slices.Equal(asked, []int64{7, 8, 9}) {
		t.Errorf("asked for %v", asked)
	}
	answers = map[int64]error{}
	f.due = false
	if err := d.Empty(context.Background()); err != nil {
		t.Errorf("emptied meanwhile: %v", err)
	}
	f.due, f.fail["due"] = true, errDown
	if err := d.Empty(context.Background()); !errors.Is(err, errDown) {
		t.Errorf("unheld: %v", err)
	}
	f.fail["list"] = errDown
	if err := d.Empty(context.Background()); !errors.Is(err, errDown) || !errors.Is(err, ErrEmpty) {
		t.Errorf("unlisted: %v", err)
	}
	if err := Emptied(context.Background(), f, 7, time.Now(), time.Minute); err != nil || f.emptiedAccount != 7 || f.settled != time.Minute {
		t.Errorf("noted %d after %v, %v", f.emptiedAccount, f.settled, err)
	}
}

// One whose emptying panics keeps nobody else's waiting.
func TestEmptyGoesOnAfterAPanic(t *testing.T) {
	log := logged(t)
	f := oneLeft()
	f.toEmpty = []model.Deleted{{OrganizationID: 70, AccountID: 7}, {OrganizationID: 80, AccountID: 8}}
	var asked []int64
	d := deletionsOn(f, func(p *DeletionsParams) {
		p.EmptyAccount = func(_ context.Context, account int64, _ func(repository.Repository) error) error {
			asked = append(asked, account)
			if account == 7 {
				panic("an add-on's hook")
			}
			return nil
		}
	})
	if err := d.Empty(context.Background()); err != nil {
		t.Error(err)
	}
	if !slices.Equal(asked, []int64{7, 8}) || !strings.Contains(log.String(), "recovered from a panic") {
		t.Errorf("asked for %v, logged %s", asked, log)
	}
}

// The job looks as it starts, then when a deletion wakes it and every so
// often, goes on after a failure and a panic, and ends when told.
func TestTheJob(t *testing.T) {
	f := oneLeft()
	f.toEmpty = []model.Deleted{{OrganizationID: 70, AccountID: 7}}
	looked := make(chan struct{}, 100)
	calls := 0
	d := deletionsOn(f, func(p *DeletionsParams) {
		p.EmptyAccount = func(context.Context, int64, func(repository.Repository) error) error {
			calls++
			looked <- struct{}{}
			switch calls {
			case 1:
				panic("an add-on's hook")
			case 2:
				return errDown
			}
			return nil
		}
	})
	if err := d.Stop(context.Background()); err != nil {
		t.Errorf("never started: %v", err)
	}
	look := func() {
		t.Helper()
		select {
		case <-looked:
		case <-time.After(5 * time.Second):
			t.Fatal("it did not look")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	look()
	for range 2 {
		if err := d.Delete(context.Background(), owner, "Personal"); err != nil {
			t.Fatal(err)
		}
		look()
	}
	cancel()
	if err := d.Stop(context.Background()); err != nil {
		t.Error(err)
	}

	often := deletionsOn(f, func(p *DeletionsParams) {
		p.Every = time.Millisecond
		p.EmptyAccount = func(context.Context, int64, func(repository.Repository) error) error {
			looked <- struct{}{}
			return nil
		}
	})
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	if err := often.Start(ctx); err != nil {
		t.Fatal(err)
	}
	look()
	look()

	// One that does not end in time is not waited for.
	held := make(chan struct{})
	defer close(held)
	slow := deletionsOn(f, func(p *DeletionsParams) {
		p.Grace = time.Millisecond
		p.EmptyAccount = func(context.Context, int64, func(repository.Repository) error) error { <-held; return nil }
	})
	if err := slow.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := slow.Stop(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("stopped with %v", err)
	}
}
