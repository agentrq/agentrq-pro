// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"

	"github.com/agentrq/agentrq-pro/webhook/internal/model"
)

// A message waits for its attempts on the disk of whichever instance queued
// it, for up to a day, or as long as the add-on is off. It is encrypted under
// a key in its webhook's row, so deleting the webhook, or its account,
// leaves nothing readable on any of them.

// sealedMark starts a sealed payload; one queued before payloads were sealed
// is JSON, and starts with a brace.
const sealedMark = 1

var errSealed = errors.New("the payload is not one its webhook's key sealed")

// newPayloadKey is a fresh AES-256 key, in hex.
func newPayloadKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

func payloadCipher(key string) (cipher.AEAD, error) {
	b, err := hex.DecodeString(key)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(b)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func sealPayload(key string, payload []byte) ([]byte, error) {
	aead, err := payloadCipher(key)
	if err != nil {
		return nil, err
	}
	return aead.Seal([]byte{sealedMark}, nil, payload, nil), nil
}

func openPayload(key string, b []byte) ([]byte, error) {
	if len(b) == 0 || b[0] != sealedMark {
		return b, nil
	}
	aead, err := payloadCipher(key)
	if err != nil {
		return nil, err
	}
	payload, err := aead.Open(nil, nil, b[1:], nil)
	if err != nil {
		return nil, errSealed
	}
	return payload, nil
}

// payloadKey is the key w's messages are sealed under, made now for a
// webhook that has none.
func (c *controller) payloadKey(ctx context.Context, w model.Webhook) (string, error) {
	if w.PayloadKey != "" {
		return w.PayloadKey, nil
	}
	return c.repo.SetWebhookPayloadKey(ctx, w.ID, newPayloadKey())
}
