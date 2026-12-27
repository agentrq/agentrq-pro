// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package license

import (
	"errors"
	"slices"
	"strings"
	"time"

	zlog "github.com/rs/zerolog/log"
)

// Choice is what Choose chooses from.
type Choice struct {
	// Edition is the server's, Keys the license keys it has, in the order
	// they are tried, and Names those a key may name it by.
	Edition string
	Keys    []string
	Names   []string
	Now     time.Time
	// Cover checks one key, as this package's Cover does.
	Cover func(edition, key string, names []string, now time.Time) (License, error)
}

// Choose is nil when one of the keys covers the add-on, and logs the license;
// otherwise it is why none does. A key is tried once: one key from
// Contextual, Inc. may license the server and its add-ons together.
func Choose(c Choice) error {
	var errs []error
	for _, key := range distinct(c.Keys) {
		l, err := c.Cover(c.Edition, key, c.Names, c.Now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !l.ExpiresAt.IsZero() && l.ExpiresAt.Before(c.Now) {
			zlog.Warn().Str("server", l.ServerName).Time("ended", l.ExpiresAt).Time("off after", l.ExpiresAt.Add(Grace)).Str("public_key", PublicKey()).
				Msg("[projects] the license key has ended: renew it, or the add-on is off at the first start after its grace")
			return nil
		}
		ev := zlog.Info().Str("server", l.ServerName).Str("type", l.Type).Str("public_key", PublicKey())
		if !l.ExpiresAt.IsZero() {
			ev = ev.Time("until", l.ExpiresAt)
		}
		ev.Msg("[projects] licensed")
		return nil
	}
	if len(errs) == 0 {
		errs = append(errs, ErrNoKey)
	}
	err := errors.Join(errs...)
	if errors.Is(err, ErrNotThisServer) {
		zlog.Warn().Err(err).Strs("accepted", c.Names).
			Msg("[projects] off: the license key names another server; a key must name one of the names this server's own license accepts")
	}
	return err
}

// distinct are the keys that are set, each once.
func distinct(keys []string) []string {
	var out []string
	for _, k := range keys {
		if k = strings.TrimSpace(k); k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// CheckSaved refuses a license key an admin may not save: one that is set and
// is not genuine, or not for this add-on. One that has merely ended passes,
// since the server runs this check at every start too. check is Check.
func CheckSaved(key string, now time.Time, check func(string, time.Time) (License, error)) error {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	_, err := check(key, now)
	if errors.Is(err, ErrNotCurrent) {
		return nil
	}
	return err
}
