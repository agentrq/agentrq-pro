// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package license

// qaPublicKey verifies keys in a server built with -tags agentrq_qa, for the
// end-to-end checks, which sign theirs with its published private half
// (qa/license-qa.key). A release is never built with the tag.
const qaPublicKey = `-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAmGcYk7edo8ndLUKTgX/0oPhgrlvfBgZg+Lt/tn2/GHQ=
-----END PUBLIC KEY-----`

func init() { key = mustPublicKey(qaPublicKey) }
