// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The emails that the admins write to people by hand.
import { API_BASE_URL } from '../../agentrq/frontend/src/api'

/** Whether whoever signs up may get them. It asks signed out. */
export async function teamEmailsOffered() {
  const res = await fetch(`${API_BASE_URL}/public/addons/stripe/emails`)
  return res.ok && (await res.json()).offered === true
}
