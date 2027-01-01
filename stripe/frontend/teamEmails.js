// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The emails that the admins write to people by hand: whether somebody gets
// them, and whether the server has any.
import { API_BASE_URL, apiFetch } from '../../agentrq/frontend/src/api'

async function ask(init) {
  const res = await apiFetch(`${API_BASE_URL}/team-emails`, init)
  // A server on which nobody writes any has no such setting.
  if (res.status === 404) return { offered: false }
  if (!res.ok) throw new Error('That did not work. Try again.')
  return res.json()
}

// { offered, on }: whether there is anything to choose, and what the person chose.
export const fetchTeamEmails = () => ask()
export const saveTeamEmails = (on) => ask({ method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ on }) })

/** Whether whoever signs up may get them. It asks signed out. */
export async function teamEmailsOffered() {
  const res = await fetch(`${API_BASE_URL}/public/addons/stripe/emails`)
  return res.ok && (await res.json()).offered === true
}
