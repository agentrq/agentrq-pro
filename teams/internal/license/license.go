// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package license checks the Teams add-on's license key: a JWT that
// Contextual, Inc. signs with Ed25519, which the public key below verifies.
// Each add-on has a checker of its own, so none depends on another.
package license

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	jwtv5 "github.com/golang-jwt/jwt/v5"
)

// AddOn is this add-on as a license names it.
const AddOn = "teams"

// covers are the add-ons whose license covers this one: its own, and that of
// Projects, which does not run without Teams.
var covers = []string{AddOn, "projects"}

// publicKey verifies the add-ons' licenses. Its private key never leaves
// Contextual, Inc.
const publicKey = `-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEA3nRoXeRq1SyPoKMKAyCv28CNkN6kp802wXncZMCM1mw=
-----END PUBLIC KEY-----`

type (
	// License is what a key grants.
	License struct {
		Type string `json:"type"`
		// ServerName is the server it is for: its domain, or the host of
		// its web app.
		ServerName string `json:"serverName"`
		// AddOns are the add-ons it covers.
		AddOns         []string       `json:"addons"`
		Configurations map[string]any `json:"configurations,omitempty"`
		// ExpiresAt is when it ends; zero is never.
		ExpiresAt time.Time `json:"-"`
	}

	claims struct {
		License License `json:"license"`
		jwtv5.RegisteredClaims
	}

	err string
)

func (e err) Error() string { return string(e) }

const (
	ErrNoKey         err = "no license key"
	ErrNotThisAddOn  err = "the license does not cover the teams add-on"
	ErrNotThisServer err = "the license is for another server"
	// ErrEdition is a server whose admin chose no licensed edition.
	ErrEdition err = "the teams add-on needs the server's polyform-noncommercial or commercial edition, chosen on the admin's License tab"
	// ErrType is a key whose type does not cover the server's edition.
	ErrType err = "the license key's type does not cover the server's edition"
	// ErrNotCurrent is a key that is genuine but has ended, or not begun.
	ErrNotCurrent      err = "the license is not current"
	errMalformedPublic err = "the license public key is malformed"
)

var key = mustPublicKey(publicKey)

// PublicKey is the key licenses are verified with, in base64 (how its PEM
// line ends), for the line the add-on writes once at start: a cracked build
// verifies with another. Worked out on each call, since a QA build's init
// swaps key.
func PublicKey() string { return base64.StdEncoding.EncodeToString(key) }

func mustPublicKey(s string) ed25519.PublicKey {
	k, e := parsePublicKey(s)
	if e != nil {
		panic(e)
	}
	return k
}

func parsePublicKey(s string) (ed25519.PublicKey, error) {
	block, _ := pem.Decode([]byte(s))
	if block == nil || block.Type != "PUBLIC KEY" {
		return nil, errMalformedPublic
	}
	pub, e := x509.ParsePKIXPublicKey(block.Bytes)
	if e != nil {
		return nil, e
	}
	k, ok := pub.(ed25519.PublicKey)
	if !ok {
		return nil, errMalformedPublic
	}
	return k, nil
}

// Check verifies a license key at a time: signed with the add-ons' key and
// EdDSA alone, current, and naming an add-on that covers this one. For says whether it is for
// a server. A genuine key that is not current is returned too, with
// ErrNotCurrent.
func Check(token string, now time.Time) (License, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return License{}, ErrNoKey
	}
	var c claims
	_, e := jwtv5.ParseWithClaims(token, &c, func(*jwtv5.Token) (any, error) { return key, nil },
		jwtv5.WithValidMethods([]string{jwtv5.SigningMethodEdDSA.Alg()}),
		jwtv5.WithTimeFunc(func() time.Time { return now }))
	// The signature is verified before the times are: a key that is only
	// not current is genuine, and its claims are read.
	current := !errors.Is(e, jwtv5.ErrTokenExpired) && !errors.Is(e, jwtv5.ErrTokenNotValidYet)
	if e != nil && current {
		return License{}, fmt.Errorf("license key: %w", e)
	}
	if !slices.ContainsFunc(c.License.AddOns, func(a string) bool { return slices.Contains(covers, a) }) {
		return License{}, ErrNotThisAddOn
	}
	l := c.License
	if c.ExpiresAt != nil {
		l.ExpiresAt = c.ExpiresAt.Time
	}
	if !current {
		return l, fmt.Errorf("license key: %w: %w", ErrNotCurrent, e)
	}
	return l, nil
}

// The server's editions a key's type names: a commercial key covers either,
// a noncommercial one only a noncommercial server.
const (
	NonCommercial = "polyform-noncommercial"
	Commercial    = "commercial"
)

// Grace is how long a key runs on after it expires, as AgentRQ gives the
// server's own key before it locks.
const Grace = 7 * 24 * time.Hour

// Cover is nil when a server may run this add-on: one whose admin chose a
// licensed edition, with a key that covers the add-on and names the server, is
// current or in its grace, and whose type covers the edition. names are what
// a key may name the server by (For). The license is returned when it covers.
func Cover(edition, token string, names []string, now time.Time) (License, error) {
	if edition != NonCommercial && edition != Commercial {
		if edition == "" {
			edition = "none"
		}
		return License{}, fmt.Errorf("%w; it is %s", ErrEdition, edition)
	}
	l, e := Check(token, now)
	// Expired, not merely not begun, and in its grace.
	if errors.Is(e, ErrNotCurrent) && !l.ExpiresAt.IsZero() && !now.Before(l.ExpiresAt) && now.Before(l.ExpiresAt.Add(Grace)) {
		e = nil
	}
	if e == nil {
		e = l.For(names...)
	}
	if e == nil && l.Type != Commercial && (l.Type != NonCommercial || edition != NonCommercial) {
		e = fmt.Errorf("%w: a %q key, and the server is %s", ErrType, l.Type, edition)
	}
	if e != nil {
		return License{}, e
	}
	return l, nil
}

// For is nil when the license names one of names, the server's, as its own
// license accepts them (addon.Host's LicenseNames): the whole name, in any
// case.
func (l License) For(names ...string) error {
	if slices.ContainsFunc(names, func(n string) bool { return n != "" && strings.EqualFold(l.ServerName, n) }) {
		return nil
	}
	quoted := make([]string, 0, len(names))
	for _, n := range names {
		if n != "" {
			quoted = append(quoted, fmt.Sprintf("%q", n))
		}
	}
	if len(quoted) == 0 {
		quoted = append(quoted, `""`)
	}
	return fmt.Errorf("%w: it names %q, and this server is %s", ErrNotThisServer, l.ServerName, strings.Join(quoted, " or "))
}
