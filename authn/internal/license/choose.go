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

// Choose is the license of the first key that covers the add-on, and logs it;
// ended is then whether that license is in its days of grace, as no other
// covers it. Without one the error is why none does. A key is tried once.
func Choose(c Choice) (l License, ended bool, err error) {
	var errs []error
	var last License
	for _, key := range distinct(c.Keys) {
		l, err := c.Cover(c.Edition, key, c.Names, c.Now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !l.ExpiresAt.IsZero() && l.ExpiresAt.Before(c.Now) {
			if last.ExpiresAt.Before(l.ExpiresAt) {
				last = l
			}
			continue
		}
		ev := zlog.Info().Str("server", l.ServerName).Str("type", l.Type).Str("public_key", PublicKey())
		if !l.ExpiresAt.IsZero() {
			ev = ev.Time("until", l.ExpiresAt)
		}
		ev.Msg("[authn] licensed")
		return l, false, nil
	}
	if !last.ExpiresAt.IsZero() {
		zlog.Warn().Str("server", last.ServerName).Time("ended", last.ExpiresAt).Time("off after", last.ExpiresAt.Add(Grace)).Str("public_key", PublicKey()).
			Msg("[authn] the license key has ended: renew it, or only root can sign in from the first start after its grace")
		return last, true, nil
	}
	if len(errs) == 0 {
		errs = append(errs, ErrNoKey)
	}
	err = errors.Join(errs...)
	if errors.Is(err, ErrNotThisServer) {
		zlog.Warn().Err(err).Strs("accepted", c.Names).
			Msg("[authn] off: the license key names another server; a key must name one of the names this server's own license accepts")
	}
	return License{}, false, err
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
