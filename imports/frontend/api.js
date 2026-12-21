// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// An account's data export brought into the account. The call goes through
// the app's apiFetch, so it renews the session and backs off as the app's own
// calls do.

import { API_BASE_URL, apiFetch } from '../../agentrq/frontend/src/api'

// MAX_UPLOAD is the most the server takes in a request body: 4 MB.
export const MAX_UPLOAD = 4 * 1024 * 1024

export const TOO_LARGE = 'Imports take up to 4 MB; this file is larger'

// Sends file, the .json.gz Export my data downloads, as it is, for the server
// to check at once: `{ status: 'checked', counts }`, where counts says what it
// would bring in, how many records it leaves as they are (`unchanged`) and why
// it leaves out each of `skipped`. With confirm, once the person approved
// that, the server checks it again and imports it in the background:
// `{ id, status: 'queued', counts }`.
// A refusal throws the server's sentence with its status, every reason the
// file has (`reasons`), and, past the daily cap, when to try again
// (`retryAt`).
export async function importAccountData(file, { confirm = false } = {}) {
  const res = await apiFetch(`${API_BASE_URL}/account/import${confirm ? '?confirm=true' : ''}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/gzip' },
    body: file,
  })
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    const fallback = res.status === 413 ? TOO_LARGE : 'Failed to import your data'
    const err = new Error(body?.error?.message || fallback)
    err.status = res.status
    err.reasons = Array.isArray(body?.reasons) ? body.reasons : []
    const wait = Number(res.headers.get('Retry-After'))
    if (res.status === 429 && wait > 0) err.retryAt = new Date(Date.now() + wait * 1000)
    throw err
  }
  return res.json()
}
