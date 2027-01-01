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
	"time"

	"github.com/agentrq/agentrq-pro/internal/people"
	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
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
	isNew, err := c.Repository.CreateUnsubscribe(ctx, hash, c.Now())
	if err != nil || !isNew {
		return err
	}
	c.Count(ctx, addon.Count{Action: ActionUnsubscribe, Actor: "human"})
	audit.SuccessFromContext(ctx, AuditUnsubscribe).Msg("somebody unsubscribed from the admins' emails, with the link in one")
	return nil
}

// unsubscribed marks those whose address is.
func (c *controller) unsubscribed(ctx context.Context, all []entity.Lead) error {
	key, err := c.secret(ctx, false)
	if err != nil || key == "" {
		return err
	}
	hashes := make([]string, len(all))
	for i, l := range all {
		hashes[i] = hex.EncodeToString(hashOf(key, l.Email))
	}
	found, err := c.Repository.ListUnsubscribed(ctx, hashes)
	for i, hash := range hashes {
		_, all[i].Unsubscribed = found[hash]
	}
	return err
}

// unsubscribedAt is when the address was; zero for never.
func (c *controller) unsubscribedAt(ctx context.Context, email string) (time.Time, error) {
	key, err := c.secret(ctx, false)
	if err != nil || key == "" || email == "" {
		return time.Time{}, err
	}
	hash := hex.EncodeToString(hashOf(key, email))
	found, err := c.Repository.ListUnsubscribed(ctx, []string{hash})
	return found[hash], err
}
