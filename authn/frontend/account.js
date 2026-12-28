// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Going back to one's own account, for who has left another. The app's own
// switch is used where this AgentRQ has one, as it drops what the browser
// kept of the other account; one without it cannot be on another at all.
const core = import.meta.glob('../../agentrq/frontend/src/composables/useAccountSwitch.js')

export async function goToOwnAccount({ switchers = core, location = globalThis.location } = {}) {
  const load = Object.values(switchers)[0]
  if (load) {
    try {
      const { switchAccount } = await load()
      return await switchAccount('')
    } catch (err) {
      // Loaded again, the app says the account is not theirs, and offers theirs.
      console.error('Failed to switch account:', err)
    }
  }
  location.assign(`${(window.__AGENTRQ_BASE_PATH__ || '').replace(/\/$/, '')}/`)
}
