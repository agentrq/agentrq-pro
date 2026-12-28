// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"fmt"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
)

// Leavers tells the admins of an organization that somebody left it. Who an
// admin removes is not told of here: they know.
type Leavers struct {
	Repository repository.Repository
	People     People
	// Mail is addon.Host's, and Origin the web app's address.
	Mail   func(ctx context.Context, to, subject, body string) error
	Origin string
}

// Tell emails the admins of accountID's organization, once for each leaving,
// that personID is gone. email names somebody whose account is deleted, who
// has no name to read any more.
func (l Leavers) Tell(ctx context.Context, accountID, personID int64, email string) {
	// Whoever leaves waits for this, so it has as long as one email has.
	ctx, cancel := context.WithTimeout(ctx, mailTimeout)
	defer cancel()
	if err := l.tell(ctx, accountID, personID, email); err != nil && !errors.Is(err, addon.ErrMailOff) {
		zlog.Warn().Err(err).Int64("account_id", accountID).Msg("[authn] that somebody left was not emailed to every admin")
	}
}

func (l Leavers) tell(ctx context.Context, accountID, personID int64, email string) error {
	id, err := l.Repository.GetPersonalID(ctx, accountID)
	if err != nil {
		return err
	}
	org, err := l.Repository.GetOrganization(ctx, id)
	if err != nil {
		return err
	}
	members, err := l.Repository.ListMembers(ctx, id)
	if err != nil {
		return err
	}
	var admins []int64
	for _, m := range members {
		if m.UserID != personID && mapper.RoleToEntity(m.Role) == entity.RoleAdmin {
			admins = append(admins, m.UserID)
		}
	}
	people, err := l.People.People(ctx, append([]int64{personID}, admins...))
	if err != nil {
		return err
	}
	who := email
	if who == "" {
		who = named(people[personID].Name, people[personID].Email)
	}
	organization := "your organization"
	if org.Name != entity.PersonalName {
		organization = named(org.Name, organization)
	}
	var failed []error
	for _, admin := range admins {
		body := fmt.Sprintf("%s has left %s.\n\nWorth a look: machines waiting to be confirmed (%s/machines) and their paused schedules (%s/tasks/paused).\n",
			who, organization, l.Origin, l.Origin)
		// The links show the account the reader is on.
		if admin != accountID {
			body += fmt.Sprintf("Switch to %s in the profile menu first.\n", organization)
		}
		err := l.Mail(ctx, people[admin].Email, fmt.Sprintf("%s has left %s", who, organization), body)
		if errors.Is(err, addon.ErrMailOff) {
			return err
		}
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}
