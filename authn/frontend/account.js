// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Going to an account: one just joined, or with '' one's own again, for who
// has left another. The app's own switch is used where this AgentRQ has one, as
// it drops what the browser kept of the last account; one without it has no
// account to switch to.
const core = import.meta.glob('../../agentrq/frontend/src/composables/useAccountSwitch.js')

export async function goToAccount(accountId, { switchers = core, location = globalThis.location, page = '/' } = {}) {
  const at = (path) => `${(window.__AGENTRQ_BASE_PATH__ || '').replace(/\/$/, '')}${path}`
  const load = Object.values(switchers)[0]
  if (load) {
    try {
      const { switchAccount } = await load()
      // The app's switch loads its start page: another page is asked of it.
      return await (page === '/' ? switchAccount(accountId) : switchAccount(accountId, { env: { location: { assign: () => location.assign(at(page)) } } }))
    } catch (err) {
      // Loaded again, the app says the account is not theirs, and offers theirs.
      console.error('Failed to switch account:', err)
    }
  }
  // Not switched: another page would be the last account's.
  location.assign(at('/'))
}
