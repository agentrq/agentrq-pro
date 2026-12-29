// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The app's switch to another account, loaded when it is used: it reads the
// app's add-ons, of which this is one, so a plain import would go in a circle.
export async function switchAccount(accountId) {
  const app = await import('../../agentrq/frontend/src/composables/useAccountSwitch')
  await app.switchAccount(accountId)
}
