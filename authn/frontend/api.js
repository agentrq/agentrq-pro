// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The signed-in person's organization, read through the app's apiFetch, so it
// renews the session and backs off as the app's own calls do.
import { API_BASE_URL, apiFetch } from '../../agentrq/frontend/src/api'

export async function fetchOrganization() {
  const res = await apiFetch(`${API_BASE_URL}/organization`)
  if (!res.ok) throw new Error('Failed to load your organization')
  return (await res.json()).organization
}
