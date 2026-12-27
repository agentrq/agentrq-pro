// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The system defaults, over the admins' API. Every answer is all of them as
// they are now: { defaults: [{ kind, value }], kinds: [{ key, label, help }],
// plans: [{ id, name, agentsIncluded, limits }] }, a value being a number as
// text, "unlimited", or "__DEFAULT__" for a plan that follows the default, and
// plans missing where there are none. Null once the admin session has ended.
import { ADMIN_BASE_URL } from '../../agentrq/frontend/src/api'

const UNCOUNTED = 'Failed to count what would be deleted'
// For a refusal that says no reason of its own.
const NOT_SAVED = 'Not saved. Reload the page and try again.'

async function ask(path, init, fallback) {
  const res = await fetch(`${ADMIN_BASE_URL}/addons/limits${path}`, init)
  if (res.status === 401) return null
  if (res.ok) return res.json()
  const body = await res.json().catch(() => null)
  // A 5xx says only "internal server error", which is worth less than this.
  const said = res.status < 500 && body?.error?.message
  // With its status: a first read is tried again while the server is away.
  throw Object.assign(new Error(said || fallback), { status: res.status, conflict: body?.conflict, kinds: body?.kinds })
}

const put = (changes) => ({ method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ changes }) })

export const fetchDefaults = () => ask('/defaults', undefined, 'Failed to load the limits')

// What a number of days would delete now: { shorter, days, tasks, all }. Nothing
// unless it is shorter than the time now, else that many finished tasks, or
// more unless all were counted. It changes nothing.
export const previewDefault = (kind, value) => ask(`/defaults/${kind}/preview?value=${value}`, undefined, UNCOUNTED)

// Sets several at once, all of them or none: [{ kind, value, was }], was being
// the value each was set over. Refused, with `conflict` and the `kinds`, where
// one is another by now.
export const saveDefaults = (changes) =>
  ask('/defaults', put(changes), NOT_SAVED)

// The same for the limits a plan has of its own.
export const savePlanLimits = (plan, changes) => ask(`/plans/${plan}`, put(changes), NOT_SAVED)
export const previewPlan = (plan, kind, value) => ask(`/plans/${plan}/${kind}/preview?value=${value}`, undefined, UNCOUNTED)

// What numbers { kind: value } would mean for the plan: how many organizations
// are on it, and how many of them have more: { organizations, over, all }.
export const planImpact = (plan, values) => ask(`/plans/${plan}/impact?${new URLSearchParams(values)}`, undefined, 'Failed to count whom it concerns')
