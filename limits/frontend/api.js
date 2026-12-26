// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The system defaults, over the admins' API. Every answer is all of them as
// they are now: { defaults: [{ kind, value }], kinds: [{ key, label, help }] },
// a value being a number as text, or "unlimited". Null once the admin session
// has ended.
import { ADMIN_BASE_URL } from '../../agentrq/frontend/src/api'

// For a refusal that says no reason of its own.
const NOT_SAVED = 'Not saved. Reload the page and try again.'

async function defaults(path, init, fallback) {
  const res = await fetch(`${ADMIN_BASE_URL}/addons/limits/defaults${path}`, init)
  if (res.status === 401) return null
  if (res.ok) return res.json()
  const body = await res.json().catch(() => null)
  // A 5xx says only "internal server error", which is worth less than this.
  const said = res.status < 500 && body?.error?.message
  // With its status: a first read is tried again while the server is away.
  throw Object.assign(new Error(said || fallback), { status: res.status })
}

export const fetchDefaults = () => defaults('', undefined, 'Failed to load the limits')

export const saveDefault = (kind, value) =>
  defaults(`/${kind}`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ value }) }, NOT_SAVED)

// What a number of days would delete now: { shorter, tasks, all }. Nothing
// unless it is shorter than the time now, else that many finished tasks, or
// more unless all were counted. It changes nothing.
export const previewDefault = (kind, value) => defaults(`/${kind}/preview?value=${value}`, undefined, 'Failed to count what would be deleted')

export const deleteDefault = (kind) => defaults(`/${kind}`, { method: 'DELETE' }, NOT_SAVED)
