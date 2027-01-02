// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package authn

import (
	"errors"
	"sync/atomic"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/handler"
	"github.com/agentrq/agentrq-pro/authn/internal/model"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	colleagues "github.com/agentrq/agentrq-pro/internal/organization"
)

// What another add-on that builds on the organizations uses. It imports this
// package, so it registers, builds and starts after it, and its hooks run
// after this one's.

// built is whether the add-on was built in this start.
var built atomic.Bool

// Built is whether the add-on was built in this start: on, and licensed. Its
// setting alone does not say it.
func Built() bool { return built.Load() }

// inviting is this start's authn.invitePeople.
var inviting atomic.Bool

// Inviting is whether people can be invited, once the add-on was built. While
// they cannot, nobody joins either: the invitations there are hold no seat.
func Inviting() bool { return inviting.Load() }

// Memberships selects who is in which organization: id, organization_id and
// user_id. id is the account that what the person makes there belongs to: for
// their Personal organization their own, user_id, and for any other an account
// of that membership alone.
func Memberships(db *gorm.DB) *gorm.DB {
	return repository.Memberships(db)
}

// Founders selects the memberships of whose organizations they are, one each,
// with the columns of Memberships: user_id is the founder, and id the
// founder's account in it.
func Founders(db *gorm.DB) *gorm.DB {
	return repository.Founders(db)
}

// OrganizationAccounts selects the id of every account of the organization:
// one for each of its members, and the frozen one of each who is out of it.
// organizationID is its id, or a query that selects ids, for the accounts of
// several. Those of the members alone are the ids of Memberships.
func OrganizationAccounts(db *gorm.DB, organizationID any) *gorm.DB {
	return repository.OrganizationAccounts(db, organizationID)
}

// ErrNoMembership is an account that is in no organization.
const ErrNoMembership = repository.ErrNotFound

// AccountOf is the person whose account accountID is, and the organization it
// is in, frozen or not; ErrNoMembership when it is in none.
func AccountOf(db *gorm.DB, accountID int64) (personID, organizationID int64, err error) {
	return repository.AccountOf(db, accountID)
}

// AccountPlace is an account, whose it is and the organization it is in.
type AccountPlace = model.AccountPlace

// AccountsOf is AccountOf for each of accountIDs, in one query; one that is in
// no organization is left out. One that is there twice has the one that
// AccountOf says first.
func AccountsOf(db *gorm.DB, accountIDs []int64) ([]AccountPlace, error) {
	return repository.AccountsOf(db, accountIDs)
}

// CountPlaces is how many are in the organization, and how many are invited to
// it: a seat is taken by each. In a transaction that holds the organization
// (HoldPeople) nobody is invited or joins meanwhile.
func CountPlaces(db *gorm.DB, organizationID int64) (in, invited int64, err error) {
	return repository.CountPlaces(db, organizationID)
}

// HoldPeople has nobody be invited to the organization, join or leave it until
// tx ends. It is whether there is one. On Postgres tx waits a few seconds at
// most from then on, for this and for any other row; LockedOut is the error.
func HoldPeople(tx *gorm.DB, organizationID int64) (bool, error) {
	return repository.HoldOrganization(tx, organizationID)
}

// LockedOut is whether err is of such a wait that took too long.
func LockedOut(err error) bool { return repository.LockedOut(err) }

// HoldPerson keeps everyone else who holds the person waiting until tx ends,
// on every server on the database; nobody is held for one who is not there.
func HoldPerson(tx *gorm.DB, personID int64) error { return repository.HoldPerson(tx, personID) }

// Admins selects who is an admin of which organization: organization_id and
// user_id.
func Admins(db *gorm.DB) *gorm.DB { return repository.Admins(db) }

// HoldOrganization keeps everyone else who holds the organization that what
// account makes belongs to waiting until tx ends, on every server on the
// database. It is whether there is one.
func HoldOrganization(tx *gorm.DB, account int64) (bool, error) {
	return repository.HoldPersonal(tx, account)
}

// OnNewOrganization has f run in the transaction that makes an organization
// for somebody who has just come, whose error undoes it. Those that a start
// makes for accounts that were there already do not run it. One add-on's
// alone, and to be set at each start: a start begins with none.
func OnNewOrganization(f func(tx *gorm.DB, id int64) error) { repository.OnNewOrganization(f) }

// OrganizationRead is the name of the route that the Organization tab of the
// settings reads, for an add-on that keeps the settings open.
const OrganizationRead = handler.OrganizationRead

// OrganizationList is the name of the route that lists the accounts a person
// can work on, which they need to leave a closed one for another.
const OrganizationList = handler.OrganizationList

// OrganizationDelete is the name of the route that deletes a person's own
// organization, for an add-on that closes accounts and leaves it open: nobody
// should have to buy a plan for what they are about to delete.
const OrganizationDelete = handler.OrganizationDelete

// OrganizationCreate is the name of the route by which somebody without an
// organization of their own makes it. An add-on that closes accounts leaves it
// open: theirs can be made from a closed one they are in.
const OrganizationCreate = handler.OrganizationCreate

// RemovalRoutes are the names of the routes by which people go from an
// organization. A closed account needs them: it cannot be deleted while others
// are in it, and what its person has can go to one that is open.
func RemovalRoutes() []string { return handler.RemovalRoutes() }

// AnswerRoutes are the names of the routes by which a person answers the
// invitations to them. A closed account needs them too: the person may join
// another.
func AnswerRoutes() []string { return handler.AnswerRoutes() }

// People selects every person's id, name and email address. Root is none of them,
// nor is a deleted account.
func People(db *gorm.DB) *gorm.DB { return repository.People(db) }

// OrganizationNames selects every organization's id and name.
func OrganizationNames(db *gorm.DB) *gorm.DB { return repository.OrganizationNames(db) }

// Called is what an organization with that name is called wherever it stands
// by itself, such as in an email: one still Personal by its owner's name.
func Called(name, owner string) string { return entity.Called(name, owner) }

// Organizations selects the id of every organization.
func Organizations(db *gorm.DB) *gorm.DB {
	return repository.Organizations(db)
}

// OnOrganizationDeleted has f run in the transaction that deletes an
// organization, whose error undoes it. Its account is emptied after. One
// add-on's alone, and to be set at each start: a start begins with none.
func OnOrganizationDeleted(f func(tx *gorm.DB, id int64) error) {
	repository.OnOrganizationDeleted(f)
}

// organizations is how the other add-ons learn who is of one organization.
var organizations = &colleagues.Reader{
	Of: func(db *gorm.DB, account int64) (int64, error) {
		_, id, err := AccountOf(db, account)
		if errors.Is(err, ErrNoMembership) {
			return 0, nil
		}
		return id, err
	},
	Accounts: repository.MemberAccounts,
}
