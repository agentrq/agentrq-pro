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
	"maps"
	"slices"
	"strings"
	"time"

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
	return c.secretOf(ctx, c.Repository, make)
}

// secretOf is secret read with r, whose transaction may have the one connection.
func (c *controller) secretOf(ctx context.Context, r repository.Repository, make bool) (string, error) {
	if key := c.key.Load(); key != nil {
		return *key, nil
	}
	sealed, err := r.GetKey(ctx)
	if err != nil || sealed == "" && !make {
		return "", err
	}
	if sealed == "" {
		if sealed, err = c.Seal(rand.Text() + rand.Text()); err != nil {
			return "", err
		}
		if err := r.CreateKey(ctx, sealed, c.Now()); err != nil {
			return "", err
		}
		// Another server may have been first.
		if sealed, err = r.GetKey(ctx); err != nil {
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
	if err != nil {
		return err
	}
	if isNew {
		audit.SuccessFromContext(ctx, AuditUnsubscribe).Str("how", "link").Msg("somebody unsubscribed from the admins' emails, with the link in one")
	}
	// The link was read with the key.
	return c.noNews(ctx, *c.key.Load(), hash)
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
	hash := hexOf(key, who.Email)
	isNew, err := c.off(ctx, hash, model.ByAdmin)
	if err != nil {
		return err
	}
	audit.SuccessFromContext(ctx, AuditTakeOff).Int64("id", who.ID).Bool("new", isNew).Msg("an admin took somebody off the admins' emails")
	return c.noNews(ctx, key, hash)
}

func (c *controller) Offered() bool { return c.On && c.lacks() == "" }

func (c *controller) Refused(ctx context.Context, r repository.Repository, people map[int64]string) ([]int64, error) {
	key, err := c.secretOf(ctx, r, false)
	if err != nil || key == "" || len(people) == 0 {
		return nil, err
	}
	hashes := make([]string, 0, len(people))
	for _, email := range people {
		hashes = append(hashes, hexOf(key, email))
	}
	found, err := r.ListUnsubscribed(ctx, hashes)
	var out []int64
	for id, email := range people {
		if _, off := found[hexOf(key, email)]; off {
			out = append(out, id)
		}
	}
	return out, err
}

func (c *controller) Chose(ctx context.Context, personID int64, email string, on, byLink bool) error {
	// While nobody is written to there is nothing to take somebody off, and a
	// server that never does it keeps nothing. What they chose is found later
	// (carry). One who unsubscribed before is heard all the same.
	if !on && !c.Offered() || email == "" {
		return nil
	}
	key, err := c.secret(ctx, c.Offered())
	if err != nil || key == "" {
		return err
	}
	how, said := model.BySettings, "settings"
	if byLink {
		how, said = model.ByLink, "link"
	}
	hash := hexOf(key, email)
	action, msg, changed := AuditUnsubscribe, "somebody turned our emails off", false
	if on {
		action, msg = AuditSubscribe, "somebody turned our emails on again"
		changed, err = c.turnOn(ctx, personID, hash)
	} else {
		changed, err = c.off(ctx, hash, how)
	}
	if err == nil && changed {
		audit.SuccessFromContext(ctx, action).Int64("person_id", personID).Str("how", said).Msg(msg)
	}
	return err
}

// justNow is how long somebody who turned the emails on is taken at their word:
// AgentRQ hears it here first, and saves it after.
const justNow = 10 * time.Minute

// carry has whoever turned AgentRQ's news off be unsubscribed, also where that was
// before anybody followed up here. It counts for the address, unless another
// account with it turned the emails on by itself.
func (c *controller) carry(ctx context.Context) error {
	refused, err := c.NewsRefused(ctx)
	if err != nil || len(refused) == 0 {
		return err
	}
	all, err := c.Repository.ListAddresses(ctx)
	if err != nil {
		return err
	}
	key, err := c.secret(ctx, true)
	if err != nil {
		return err
	}
	no, others := map[string][]int64{}, map[string][]int64{}
	for _, id := range refused {
		if email := people.FoldEmail(all[id]); email != "" {
			no[email] = append(no[email], id)
		}
		delete(all, id)
	}
	for id, email := range all {
		if email = people.FoldEmail(email); no[email] != nil {
			others[email] = append(others[email], id)
		}
	}
	for emails := range slices.Chunk(slices.Sorted(maps.Keys(no)), 500) {
		hashes := make([]string, len(emails))
		for i, email := range emails {
			hashes[i] = hexOf(key, email)
		}
		known, err := c.Repository.ListUnsubscribed(ctx, hashes)
		if err != nil {
			return err
		}
		for i, email := range emails {
			if _, ok := known[hashes[i]]; ok {
				continue
			}
			if err := c.carryOne(ctx, hashes[i], no[email], others[email]); err != nil {
				return err
			}
		}
	}
	return nil
}

// carryOne is carry for the address of hash, which refused had turned off and
// others have too. It holds them, as turnOn does, so that it goes before or after
// one who turns the emails on.
func (c *controller) carryOne(ctx context.Context, hash string, refused, others []int64) error {
	return c.Repository.Transaction(ctx, func(r repository.Repository) error {
		ids := slices.Sorted(slices.Values(slices.Concat(refused, others)))
		for _, id := range ids {
			if err := r.HoldPerson(ctx, id); err != nil {
				return err
			}
		}
		kept, err := r.ListPeople(ctx, ids...)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if on := kept[id].OnAt; on != nil && (slices.Contains(others, id) || on.After(c.Now().Add(-justNow))) {
				return nil
			}
		}
		_, err = r.CreateUnsubscribe(ctx, model.Unsubscribe{Hash: hash, CreatedAt: c.Now(), How: model.ByNews})
		return err
	})
}

// noNews turns AgentRQ's news off for whoever has the address of hash, so that
// it stays off without this add-on too.
func (c *controller) noNews(ctx context.Context, key, hash string) error {
	all, err := c.Repository.ListAddresses(ctx)
	if err != nil {
		return err
	}
	for id, email := range all {
		if hexOf(key, email) != hash {
			continue
		}
		if err := c.RefuseNews(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// turnOn is whether they were off. It writes down when, and how long they were, as
// the row that said so goes.
func (c *controller) turnOn(ctx context.Context, personID int64, hash string) (changed bool, err error) {
	err = c.Repository.Transaction(ctx, func(r repository.Repository) error {
		if err := r.HoldPerson(ctx, personID); err != nil {
			return err
		}
		found, err := r.ListUnsubscribed(ctx, []string{hash})
		if err != nil {
			return err
		}
		if changed, err = r.DeleteUnsubscribe(ctx, hash); err != nil {
			return err
		}
		kept, err := r.ListPeople(ctx, personID)
		if err != nil {
			return err
		}
		now := c.Now()
		p := model.MailPerson{UserID: personID, CreatedAt: now, OnAt: &now, OffAt: kept[personID].OffAt, OffHow: kept[personID].OffHow}
		if was, ok := found[hash]; ok {
			p.OffAt, p.OffHow = &was.CreatedAt, was.How
		}
		return r.SaveOn(ctx, p)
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
