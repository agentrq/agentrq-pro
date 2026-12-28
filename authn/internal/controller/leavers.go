// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/repository"
	"github.com/agentrq/agentrq-pro/internal/recovered"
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
	// Grace is how long Stop waits for the emails on their way.
	Grace time.Duration

	sending sync.WaitGroup
	// run is sending.Go but in tests.
	run func(func())
}

// NewLeavers makes a Leavers from l's exported fields.
func NewLeavers(l *Leavers) *Leavers {
	l.run = l.sending.Go
	return l
}

// Tell emails the admins of accountID's organization, once for each leaving,
// that personID is gone. email names somebody whose account is deleted, who
// has no name to read any more. It returns at once: until a deletion is
// through, the person's tokens still work, and a mail server may take long.
func (l *Leavers) Tell(ctx context.Context, accountID, personID int64, email string) {
	ctx = context.WithoutCancel(ctx)
	l.run(func() {
		defer recovered.Log("authn: emailing that somebody left")
		if err := l.tell(ctx, accountID, personID, email); err != nil && !errors.Is(err, addon.ErrMailOff) {
			zlog.Warn().Err(err).Int64("account_id", accountID).Msg("[authn] that somebody left was not emailed to every admin")
		}
	})
}

// Stop waits for the emails on their way, for Grace at most.
func (l *Leavers) Stop(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.Grace)
	defer cancel()
	sent := make(chan struct{})
	go func() {
		l.sending.Wait()
		close(sent)
	}()
	select {
	case <-sent:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *Leavers) tell(ctx context.Context, accountID, personID int64, email string) error {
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
	ids := []int64{personID, accountID}
	var admins []int64
	for _, m := range members {
		// Root's address is made up, and nobody reads it.
		if m.UserID != personID && m.UserID != addon.RootAccountID && mapper.RoleToEntity(m.Role) == entity.RoleAdmin {
			admins = append(admins, m.UserID)
		}
	}
	people, err := l.People.People(ctx, append(ids, admins...))
	if err != nil {
		return err
	}
	who := cmp.Or(email, named(people[personID].Name, people[personID].Email), "Somebody")
	var failed []error
	for _, admin := range admins {
		// One whose account is deleted is a member until it is cleared.
		to := people[admin].Email
		if to == "" {
			continue
		}
		err := l.mail(ctx, to, who, org.Name, people[accountID], admin == accountID)
		if errors.Is(err, addon.ErrMailOff) {
			return err
		}
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}

// mail tells one admin, with as long as one email has. holder is whose account
// it is, and theirs whether that is who reads this: anybody else switches to
// it first, and cannot confirm its machines.
func (l *Leavers) mail(ctx context.Context, to, who, name string, holder entity.Account, theirs bool) error {
	ctx, cancel := context.WithTimeout(ctx, mailTimeout)
	defer cancel()
	// Nobody named it: the profile menu lists it by its holder.
	person := cmp.Or(named(holder.Name, holder.Email), "the person whose account it is")
	organization, listed := "your organization", person
	if !theirs {
		organization = person + "'s organization"
	}
	if name = named(name, ""); name != "" && name != entity.PersonalName {
		organization, listed = name, name
	}
	look := fmt.Sprintf("Worth a look: machines waiting to be confirmed (%s/machines) and their paused schedules (%s/tasks/paused).", l.Origin, l.Origin)
	if !theirs {
		look = fmt.Sprintf("Worth a look: their paused schedules (%s/tasks/paused). Switch to %s in the profile menu first.\n\n"+
			"If a machine is waiting to be confirmed, only %s can do that.", l.Origin, listed, person)
	}
	left := fmt.Sprintf("%s has left %s", who, organization)
	return l.Mail(ctx, to, left, left+".\n\n"+look+"\n")
}
