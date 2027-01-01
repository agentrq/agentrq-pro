// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package followup

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	repository "github.com/agentrq/agentrq-pro/stripe/internal/repository/followup"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/agentrq/agentrq/backend/audit"
)

// Who unsubscribed is known by a hash of the address, made with a key that is
// sealed with the server's own: without the key nobody finds out from the
// database which address it is. A link has the hash and a proof that it is ours,
// so it names nobody, and works once the account is gone.

// proofLength is how many bytes of it a link has.
const proofLength = 16

// secret is the key; "" while there is none, unless make is set.
func (c *controller) secret(ctx context.Context, make bool) (string, error) {
	if key := c.key.Load(); key != nil {
		return *key, nil
	}
	sealed, err := c.Repository.GetKey(ctx)
	if err != nil || sealed == "" && !make {
		return "", err
	}
	if sealed == "" {
		if sealed, err = c.Seal(rand.Text() + rand.Text()); err != nil {
			return "", err
		}
		if err := c.Repository.CreateKey(ctx, sealed, c.Now()); err != nil {
			return "", err
		}
		// Another server may have been first.
		if sealed, err = c.Repository.GetKey(ctx); err != nil {
			return "", err
		}
	}
	key, err := c.Open(sealed)
	if err != nil {
		return "", err
	}
	c.key.Store(&key)
	return key, nil
}

func sum(key, of string, data []byte) []byte {
	h := hmac.New(sha256.New, []byte(key))
	h.Write([]byte(of))
	h.Write(data)
	return h.Sum(nil)
}

// hashOf is the hash of an address, the same however it is written.
func hashOf(key, email string) []byte {
	return sum(key, "address:", []byte(people.FoldEmail(email)))
}

// hexOf is hashOf as it is stored.
func hexOf(key, email string) string { return hex.EncodeToString(hashOf(key, email)) }

func proofOf(key string, hash []byte) []byte { return sum(key, "link:", hash)[:proofLength] }

// link is where whoever has the address unsubscribes.
func (c *controller) link(key, email string) string {
	hash := hashOf(key, email)
	return c.Origin + UnsubscribePath + "?token=" + base64.RawURLEncoding.EncodeToString(append(hash, proofOf(key, hash)...))
}

// read is the hash in a link of ours, ErrBadLink for any other.
func (c *controller) read(ctx context.Context, token string) (string, error) {
	key, err := c.secret(ctx, false)
	if err != nil {
		return "", err
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || key == "" || len(data) != sha256.Size+proofLength {
		return "", entity.ErrBadLink
	}
	if hash := data[:sha256.Size]; hmac.Equal(data[sha256.Size:], proofOf(key, hash)) {
		return hex.EncodeToString(hash), nil
	}
	return "", entity.ErrBadLink
}

func (c *controller) KnowsLink(ctx context.Context, token string) error {
	_, err := c.read(ctx, token)
	return err
}

func (c *controller) Unsubscribe(ctx context.Context, token string) error {
	hash, err := c.read(ctx, token)
	if err != nil {
		return err
	}
	isNew, err := c.off(ctx, hash, model.ByLink)
	if err != nil || !isNew {
		return err
	}
	audit.SuccessFromContext(ctx, AuditUnsubscribe).Str("how", "link").Msg("somebody unsubscribed from the admins' emails, with the link in one")
	return nil
}

// off takes the address of hash off the emails, and is whether that is new.
func (c *controller) off(ctx context.Context, hash string, how model.Unsubscribing) (bool, error) {
	isNew, err := c.Repository.CreateUnsubscribe(ctx, model.Unsubscribe{Hash: hash, CreatedAt: c.Now(), How: how})
	if isNew {
		c.Count(ctx, addon.Count{Action: ActionUnsubscribe, Actor: "human"})
	}
	return isNew, err
}

func (c *controller) TakeOff(ctx context.Context, who entity.LeadOff) error {
	who.Email = strings.TrimSpace(who.Email)
	if err := who.Check(); err != nil {
		return err
	}
	if who.ID != 0 {
		lead, err := c.one(ctx, who.ID, true)
		if err == nil && lead.Email == "" {
			err = entity.ErrNoLead
		}
		if err != nil {
			return err
		}
		who.Email = lead.Email
	}
	key, err := c.secret(ctx, true)
	if err != nil {
		return err
	}
	isNew, err := c.off(ctx, hexOf(key, who.Email), model.ByAdmin)
	if err != nil {
		return err
	}
	audit.SuccessFromContext(ctx, AuditTakeOff).Int64("id", who.ID).Bool("new", isNew).Msg("an admin took somebody off the admins' emails")
	return nil
}

func (c *controller) Offered() bool { return c.On && c.lacks() == "" }

func (c *controller) Preference(ctx context.Context, personID int64) (entity.Preference, error) {
	email, err := c.chooses(ctx, personID)
	if err != nil || email == "" {
		return entity.Preference{}, err
	}
	u, err := c.unsubscribe(ctx, email)
	return entity.Preference{Offered: true, On: u.Hash == ""}, err
}

// chooses is the address of a person who can choose; "" for nobody.
func (c *controller) chooses(ctx context.Context, personID int64) (string, error) {
	if !c.Offered() {
		return "", nil
	}
	contacts, err := c.Contacts(ctx, []int64{personID})
	return contacts[personID].Email, err
}

func (c *controller) SavePreference(ctx context.Context, personID int64, on bool) (entity.Preference, error) {
	email, err := c.chooses(ctx, personID)
	if err != nil || email == "" {
		return entity.Preference{}, err
	}
	key, err := c.secret(ctx, true)
	if err != nil {
		return entity.Preference{}, err
	}
	change, action, msg := c.turnOff, AuditUnsubscribe, "somebody turned the admins' emails off in their settings"
	if on {
		change, action, msg = c.turnOn, AuditSubscribe, "somebody turned the admins' emails on again in their settings"
	}
	changed, err := change(ctx, personID, hexOf(key, email))
	if err != nil {
		return entity.Preference{}, err
	}
	if changed {
		audit.SuccessFromContext(ctx, action).Int64("person_id", personID).Str("how", "settings").Msg(msg)
	}
	return entity.Preference{Offered: true, On: on}, nil
}

func (c *controller) turnOff(ctx context.Context, _ int64, hash string) (bool, error) {
	return c.off(ctx, hash, model.BySettings)
}

// turnOn also writes down how long it was off, as the row that said so goes.
func (c *controller) turnOn(ctx context.Context, personID int64, hash string) (changed bool, err error) {
	err = c.Repository.Transaction(ctx, func(r repository.Repository) error {
		found, err := r.ListUnsubscribed(ctx, []string{hash})
		if err != nil {
			return err
		}
		if changed, err = r.DeleteUnsubscribe(ctx, hash); err != nil || !changed {
			return err
		}
		now, was := c.Now(), found[hash]
		return r.SaveOn(ctx, model.MailPerson{UserID: personID, CreatedAt: now, OnAt: &now, OffAt: &was.CreatedAt, OffHow: was.How})
	})
	return changed, err
}

// unsubscribed marks those whose address is.
func (c *controller) unsubscribed(ctx context.Context, all []entity.Lead) error {
	key, err := c.secret(ctx, false)
	if err != nil || key == "" {
		return err
	}
	hashes := make([]string, len(all))
	for i, l := range all {
		hashes[i] = hexOf(key, l.Email)
	}
	found, err := c.Repository.ListUnsubscribed(ctx, hashes)
	for i, hash := range hashes {
		_, all[i].Unsubscribed = found[hash]
	}
	return err
}

// unsubscribe is the row of an address that is unsubscribed, a new one for any
// other.
func (c *controller) unsubscribe(ctx context.Context, email string) (model.Unsubscribe, error) {
	key, err := c.secret(ctx, false)
	if err != nil || key == "" || email == "" {
		return model.Unsubscribe{}, err
	}
	hash := hexOf(key, email)
	found, err := c.Repository.ListUnsubscribed(ctx, []string{hash})
	return found[hash], err
}
