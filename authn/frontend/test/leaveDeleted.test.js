// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** Whoever deleted their own organization is moved on when their sign-in starts on it. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp } from 'vue'
import addOn from '../index.js'
import { switchAccount } from '../../../agentrq/frontend/src/composables/useAccountSwitch'
import { startPageAccount } from '../../../agentrq/frontend/src/utils/pageAccount'

vi.mock('../../../agentrq/frontend/src/composables/useAccountSwitch', () => ({ switchAccount: vi.fn() }))

const settled = () => new Promise((r) => setTimeout(r, 0))
const fay = { accountId: '00000000009', name: 'Fay', role: 'member' }
const answer = (body) => ({ ok: true, status: 200, json: async () => body })

describe('leaving a deleted organization', () => {
  let app, page
  beforeEach(() => {
    startPageAccount('') // the person's own
    switchAccount.mockReset()
  })
  afterEach(() => {
    app?.unmount()
    startPageAccount(null)
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  const open = async (reply) => {
    vi.stubGlobal('fetch', vi.fn(async () => reply))
    page = document.createElement('div')
    app = createApp(addOn.shell.switcher, { class: 'px-2 mt-3', collapsed: false })
    app.mount(page)
    await settled()
    await settled()
  }

  it('moves on to another organization, and shows nothing', async () => {
    await open(answer({ accounts: [fay], ownDeleted: true }))
    expect(fetch.mock.calls.map(([url]) => url)).toEqual(['/api/v1/organizations'])
    expect(switchAccount).toHaveBeenCalledWith(fay.accountId)
    expect(page.textContent).toBe('')
  })

  it.each([
    ['the own one is there', { accounts: [fay] }],
    ['no other is left', { accounts: [], ownDeleted: true }],
  ])('stays where %s', async (_, body) => {
    await open(answer(body))
    expect(switchAccount).not.toHaveBeenCalled()
  })

  it('asks nothing on another account', async () => {
    startPageAccount(fay.accountId)
    await open(answer({ accounts: [fay], ownDeleted: true }))
    expect(fetch).not.toHaveBeenCalled()
  })

  it('stays and says so in the log where the list cannot be read', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {})
    await open({ ok: false, status: 500, headers: new Headers(), json: async () => ({}) })
    expect(switchAccount).not.toHaveBeenCalled()
    expect(logged).toHaveBeenCalled()
  })
})
