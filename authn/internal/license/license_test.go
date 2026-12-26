// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package license

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"

	jwtv5 "github.com/golang-jwt/jwt/v5"
)

var now = time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

// testKey stands in for the add-ons' key, whose private half only
// Contextual, Inc. holds.
func testKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	real := key
	t.Cleanup(func() { key = real })
	key = pub
	return priv
}

func sign(t *testing.T, priv ed25519.PrivateKey, l License, reg jwtv5.RegisteredClaims) string {
	t.Helper()
	s, e := jwtv5.NewWithClaims(jwtv5.SigningMethodEdDSA, claims{License: l, RegisteredClaims: reg}).SignedString(priv)
	if e != nil {
		t.Fatal(e)
	}
	return s
}

func good() License {
	return License{Type: "commercial", ServerName: "agentrq.example.com", AddOns: []string{"notes", "webhook"}}
}

func TestCheck(t *testing.T) {
	priv := testKey(t)
	exp := now.Add(24 * time.Hour)
	l, e := Check(" "+sign(t, priv, good(), jwtv5.RegisteredClaims{ExpiresAt: jwtv5.NewNumericDate(exp)})+"\n", now)
	if e != nil {
		t.Fatal(e)
	}
	if e := l.For("AgentRQ.example.com"); e != nil {
		t.Errorf("for its own server = %v", e)
	}
	if l.Type != "commercial" || !l.ExpiresAt.Equal(exp) || len(l.AddOns) != 2 {
		t.Errorf("license = %+v", l)
	}
	if l, e := Check(sign(t, priv, good(), jwtv5.RegisteredClaims{}), now); e != nil || !l.ExpiresAt.IsZero() {
		t.Errorf("a license that never ends = %+v, %v", l, e)
	}
}

// Any AgentRQ Pro key signs people in, whichever add-ons it names, so no
// server needs a new key for it.
func TestAnyKeyCovers(t *testing.T) {
	priv := testKey(t)
	for _, addOns := range [][]string{{"webhook"}, {"teams"}, {"projects"}, {"authn"}, {}, nil} {
		l := good()
		l.AddOns = addOns
		if _, e := Cover(Commercial, sign(t, priv, l, jwtv5.RegisteredClaims{}), []string{l.ServerName}, now); e != nil {
			t.Errorf("a key naming %q: %v", addOns, e)
		}
	}
}

func TestCheckRefuses(t *testing.T) {
	priv := testKey(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	hmac, _ := jwtv5.NewWithClaims(jwtv5.SigningMethodHS256, claims{License: good()}).SignedString([]byte(key))
	for name, c := range map[string]struct {
		token string
		want  string
		is    error
	}{
		"no key":            {"  ", "no license key", ErrNoKey},
		"not a JWT":         {"abc", "license key: token is malformed", nil},
		"another signer":    {sign(t, other, good(), jwtv5.RegisteredClaims{}), "signature is invalid", nil},
		"another algorithm": {hmac, "signing method HS256 is invalid", nil},
		"expired":           {sign(t, priv, good(), jwtv5.RegisteredClaims{ExpiresAt: jwtv5.NewNumericDate(now.Add(-time.Minute))}), "token is expired", ErrNotCurrent},
		"not yet":           {sign(t, priv, good(), jwtv5.RegisteredClaims{NotBefore: jwtv5.NewNumericDate(now.Add(time.Hour))}), "token is not valid yet", ErrNotCurrent},
	} {
		_, e := Check(c.token, now)
		if e == nil || !strings.Contains(e.Error(), c.want) || (c.is != nil && !errors.Is(e, c.is)) {
			t.Errorf("%s: err = %v", name, e)
		}
	}
	e := good().For("other.example.com")
	if !errors.Is(e, ErrNotThisServer) || !strings.Contains(e.Error(), `it names "agentrq.example.com", and this server is "other.example.com"`) {
		t.Errorf("another server: err = %v", e)
	}
}

// TestForNames: a key covers a server by any of its names, its domain or
// its web app's host, and by no other.
func TestForNames(t *testing.T) {
	for _, c := range []struct {
		key   string
		names []string
		ok    bool
	}{
		{"agentrq.com", []string{"agentrq.com", "eu.app.agentrq.com"}, true},
		{"EU.app.agentrq.com", []string{"agentrq.com", "eu.app.agentrq.com"}, true},
		{"app.agentrq.com", []string{"agentrq.com", "app.agentrq.com"}, true},
		{"us.app.agentrq.com", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		{"agentrq.example.com", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		// Look-alikes: a name is matched whole, never by a part of it.
		{"evilagentrq.com", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		{"agentrq.com.evil.com", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		{"agentrq.co", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		{"x.eu.app.agentrq.com", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		{"com", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		{"agentrq.com.", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		{"eu.app.agentrq.com:443", []string{"agentrq.com", "eu.app.agentrq.com"}, false},
		{"10.0.0.5:8080", []string{"10.0.0.5"}, false},
		{"10.0.0.5", []string{"10.0.0.5"}, true},
		{"", []string{"", "localhost"}, false},
		{"", nil, false},
	} {
		e := License{ServerName: c.key}.For(c.names...)
		if (e == nil) != c.ok || (!c.ok && !errors.Is(e, ErrNotThisServer)) {
			t.Errorf("a key for %q on %q: %v", c.key, c.names, e)
		}
	}
	e := License{ServerName: "us.app.agentrq.com"}.For("agentrq.com", "", "eu.app.agentrq.com")
	if want := `it names "us.app.agentrq.com", and this server is "agentrq.com" or "eu.app.agentrq.com"`; e == nil || !strings.HasSuffix(e.Error(), want) {
		t.Errorf("err = %v, want it to end %s", e, want)
	}
	if e := (License{ServerName: "a"}).For(); e == nil || !strings.HasSuffix(e.Error(), `this server is ""`) {
		t.Errorf("no names: %v", e)
	}
}

func TestThePublicKeyParses(t *testing.T) {
	if k, e := parsePublicKey(publicKey); e != nil || len(k) != ed25519.PublicKeySize {
		t.Fatalf("the add-ons' public key = %v, %v", k, e)
	}
}

func TestParsePublicKeyRefuses(t *testing.T) {
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&ec.PublicKey)
	for name, s := range map[string]string{
		"not PEM":            "garbage",
		"another block":      string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte{1}})),
		"not a key":          string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: []byte{1, 2, 3}})),
		"not an Ed25519 key": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
	} {
		if _, e := parsePublicKey(s); e == nil {
			t.Errorf("%s parsed", name)
		}
	}
}

func TestMustPublicKeyPanicsOnABadKey(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	mustPublicKey("garbage")
}

func TestErrorsReadAsText(t *testing.T) {
	if ErrNoKey.Error() != "no license key" {
		t.Error(ErrNoKey.Error())
	}
}

func TestCheckReturnsAKeyThatIsNotCurrent(t *testing.T) {
	priv := testKey(t)
	exp := now.Add(-time.Hour)
	l, e := Check(sign(t, priv, good(), jwtv5.RegisteredClaims{ExpiresAt: jwtv5.NewNumericDate(exp)}), now)
	if !errors.Is(e, ErrNotCurrent) || !l.ExpiresAt.Equal(exp) || l.Type != "commercial" {
		t.Fatalf("an expired key = %+v, %v", l, e)
	}
}

func TestCover(t *testing.T) {
	priv := testKey(t)
	server := "agentrq.example.com"
	key := func(typ string, reg jwtv5.RegisteredClaims) string {
		l := good()
		l.Type = typ
		return sign(t, priv, l, reg)
	}
	ended := func(ago time.Duration) jwtv5.RegisteredClaims {
		return jwtv5.RegisteredClaims{ExpiresAt: jwtv5.NewNumericDate(now.Add(-ago))}
	}
	for name, c := range map[string]struct {
		edition, token string
		is             error
	}{
		"commercial on commercial":       {Commercial, key(Commercial, jwtv5.RegisteredClaims{}), nil},
		"commercial on noncommercial":    {NonCommercial, key(Commercial, jwtv5.RegisteredClaims{}), nil},
		"noncommercial on noncommercial": {NonCommercial, key(NonCommercial, jwtv5.RegisteredClaims{}), nil},
		"in its grace":                   {Commercial, key(Commercial, ended(Grace-time.Minute)), nil},
		"no edition chosen":              {"", key(Commercial, jwtv5.RegisteredClaims{}), ErrEdition},
		"agplv3":                         {"agplv3", key(Commercial, jwtv5.RegisteredClaims{}), ErrEdition},
		"no key":                         {Commercial, "", ErrNoKey},
		"past its grace":                 {Commercial, key(Commercial, ended(Grace)), ErrNotCurrent},
		"not begun":                      {Commercial, key(Commercial, jwtv5.RegisteredClaims{NotBefore: jwtv5.NewNumericDate(now.Add(time.Hour)), ExpiresAt: jwtv5.NewNumericDate(now.Add(2 * time.Hour))}), ErrNotCurrent},
		"noncommercial on commercial":    {Commercial, key(NonCommercial, jwtv5.RegisteredClaims{}), ErrType},
		"another type":                   {NonCommercial, key("trial", jwtv5.RegisteredClaims{}), ErrType},
	} {
		l, e := Cover(c.edition, c.token, []string{server}, now)
		if c.is == nil && (e != nil || l.ServerName != server) {
			t.Errorf("%s: %+v, %v", name, l, e)
		}
		if c.is != nil && !errors.Is(e, c.is) {
			t.Errorf("%s: err = %v, want %v", name, e, c.is)
		}
	}
	if _, e := Cover(Commercial, key(Commercial, jwtv5.RegisteredClaims{}), []string{"other.example.com"}, now); !errors.Is(e, ErrNotThisServer) {
		t.Errorf("another server: %v", e)
	}
	// A key naming the app host, as keys before regions do, still covers
	// when the server is also known by its domain.
	if _, e := Cover(Commercial, key(Commercial, jwtv5.RegisteredClaims{}), []string{"example.com", server}, now); e != nil {
		t.Errorf("the app host, among the names: %v", e)
	}
	if _, e := Cover("", "", []string{server}, now); e == nil || !strings.HasSuffix(e.Error(), "it is none") {
		t.Errorf("no edition: %v", e)
	}
}

// A key Sign signs covers a server while its public half is trusted, and none
// once it no longer is.
func TestSign(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	restore := Trust(pub)
	defer restore()
	for name, ends := range map[string]time.Time{"never ends": {}, "ends": now.Add(time.Hour)} {
		token, err := Sign(priv, "agentrq.example", ends)
		if err != nil {
			t.Fatal(err)
		}
		if l, err := Cover(Commercial, token, []string{"agentrq.example"}, now); err != nil || !l.ExpiresAt.Equal(ends) {
			t.Errorf("%s: %+v, %v", name, l, err)
		}
		restore()
		if _, err := Cover(Commercial, token, []string{"agentrq.example"}, now); err == nil {
			t.Errorf("%s: a key signed with another key covers the server", name)
		}
		Trust(pub)
	}
}
