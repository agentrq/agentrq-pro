// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The signed-in person's organizations, read through the app's apiFetch, so it
// renews the session and backs off as the app's own calls do.
import { API_BASE_URL, apiFetch } from '../../agentrq/frontend/src/api'

export async function fetchOrganization() {
  const res = await apiFetch(`${API_BASE_URL}/organization`)
  // With its status: the page tries again only while the server is away.
  if (!res.ok) throw Object.assign(new Error('Failed to load your organization'), { status: res.status })
  return (await res.json()).organization
}

// Where the person can work, `{ accounts, ownDeleted? }`.
export async function fetchOrganizations() {
  const res = await apiFetch(`${API_BASE_URL}/organizations`)
  if (!res.ok) throw Object.assign(new Error('Failed to load your organizations'), { status: res.status })
  return res.json()
}

// Deletes the person's own organization with all it holds, for good. `name` is
// what they typed, which the server checks too.
export async function deleteOrganization(name) {
  const res = await apiFetch(`${API_BASE_URL}/organization`, {
    method: 'DELETE',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  })
  if (!res.ok) {
    const said = await res.json().catch(() => null)
    throw new Error(said?.error?.message || 'Failed to delete the organization')
  }
}
