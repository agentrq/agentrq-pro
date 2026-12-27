// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Command sign-license issues an add-on license key: a JWT signed with the
// add-ons' Ed25519 private key, which each add-on's checker verifies.
//
//	go run ./scripts/sign-license -key agentrq-pro-license.key \
//	  -server agentrq.example.com -addons webhook -days 365 \
//	  -max-users 25 -max-running-agents-per-user 4
//
// -max-users is always given: a number of people, or unlimited. The key is
// printed on stdout, alone, and what it allows on stderr.
//
// The same key licenses the server itself, under the edition -type names:
// AgentRQ verifies it with the same public key, and holds the server to its
// limits. A key for the server alone names no add-on.
package main

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	jwtv5 "github.com/golang-jwt/jwt/v5"
)

type license struct {
	Type       string   `json:"type"`
	ServerName string   `json:"serverName"`
	AddOns     []string `json:"addons"`
	// MaxUsers is how many accounts the server may have, and
	// MaxRunningAgentsPerUser how many agents one account may run at once;
	// left out, no limit.
	MaxUsers                int `json:"maxUsers,omitempty"`
	MaxRunningAgentsPerUser int `json:"maxRunningAgentsPerUser,omitempty"`
}

// editions are the types a key may have: the server's licensed editions.
var editions = []string{"commercial", "polyform-noncommercial"}

type claims struct {
	License license `json:"license"`
	jwtv5.RegisteredClaims
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "sign-license:", err)
		os.Exit(2)
	}
}

// unlimited is how a key with no limit of people is asked for.
const unlimited = "unlimited"

// people is -max-users as the claim says it, 0 for no limit. It has no
// default: a key left without a limit by mistake cannot be taken back.
func people(s string) (int, error) {
	switch s {
	case "":
		return 0, fmt.Errorf("-max-users is required: how many people the server may have, or %q for no limit", unlimited)
	case unlimited:
		return 0, nil
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n, nil
	}
	return 0, fmt.Errorf("-max-users %q is not a number of people above 0, or %q", s, unlimited)
}

// allows says what the key with these claims allows, for whoever signs it to
// read before handing it out.
func allows(c claims) string {
	count := func(n int) string {
		if n == 0 {
			return "no limit"
		}
		return strconv.Itoa(n)
	}
	addOns, end := "none, the server alone", "never"
	if len(c.License.AddOns) > 0 {
		addOns = strings.Join(c.License.AddOns, ", ")
	}
	if c.ExpiresAt != nil {
		end = c.ExpiresAt.UTC().Format("2006-01-02 15:04 MST")
	}
	return fmt.Sprintf("A %s key for %s. It allows:\n  people: %s\n  running agents per account: %s\n  add-ons: %s\n  ends: %s\n",
		c.License.Type, c.License.ServerName, count(c.License.MaxUsers), count(c.License.MaxRunningAgentsPerUser), addOns, end)
}

func run(args []string, out, info io.Writer, now time.Time) error {
	fs := flag.NewFlagSet("sign-license", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	keyPath := fs.String("key", "", "the Ed25519 private key, PEM (openssl genpkey -algorithm ed25519)")
	server := fs.String("server", "", "the host of the server the license is for")
	addOns := fs.String("addons", "", "the add-ons it covers, comma separated; none for the server alone")
	typ := fs.String("type", "commercial", "the edition: commercial or polyform-noncommercial")
	maxUsers := fs.String("max-users", "", "required: how many people the server may have, or unlimited")
	maxAgents := fs.Int("max-running-agents-per-user", 0, "how many agents one account may run at once; 0 is no limit")
	days := fs.Int("days", 365, "how many days it lasts; 0 is forever")
	subject := fs.String("subject", "", "whom it is issued to")
	if err := fs.Parse(args); err != nil {
		return err
	}
	// Parsing stops at a stray word, leaving the rest at its default: "1 000"
	// would sign for one person.
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected %q: quote a value that has spaces", fs.Arg(0))
	}
	if *keyPath == "" || *server == "" || *days < 0 || *maxAgents < 0 {
		return errors.New("-key and -server are required, and -days and -max-running-agents-per-user may not be negative")
	}
	users, err := people(*maxUsers)
	if err != nil {
		return err
	}
	if !slices.Contains(editions, *typ) {
		return fmt.Errorf("-type %q is not one of %s", *typ, strings.Join(editions, ", "))
	}
	b, err := os.ReadFile(*keyPath)
	if err != nil {
		return err
	}
	key, err := privateKey(b)
	if err != nil {
		return err
	}
	list := []string{}
	for _, a := range strings.Split(*addOns, ",") {
		if a = strings.TrimSpace(a); a != "" {
			list = append(list, a)
		}
	}
	reg := jwtv5.RegisteredClaims{Subject: *subject, IssuedAt: jwtv5.NewNumericDate(now)}
	if *days > 0 {
		reg.ExpiresAt = jwtv5.NewNumericDate(now.AddDate(0, 0, *days))
	}
	c := claims{
		License: license{Type: *typ, ServerName: *server, AddOns: list,
			MaxUsers: users, MaxRunningAgentsPerUser: *maxAgents},
		RegisteredClaims: reg,
	}
	// An Ed25519 key always signs: SignedString fails only on a key of
	// another kind, which privateKey refuses.
	token, _ := jwtv5.NewWithClaims(jwtv5.SigningMethodEdDSA, c).SignedString(key)
	if _, err := fmt.Fprintln(out, token); err != nil {
		return err
	}
	_, err = io.WriteString(info, allows(c))
	return err
}

func privateKey(b []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(b)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("the key is not a PEM private key")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	ed, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("the key is not an Ed25519 key")
	}
	return ed, nil
}
