// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The Organization tab of a workspace's settings: moves it to another organization of the person's. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick, reactive } from 'vue'
import { forgetUser } from '../../../agentrq/frontend/src/api'
import { workspaceSettingsTabs } from '../../../agentrq/frontend/src/addons'
import { forgetPersonState } from '../../../agentrq/frontend/src/utils/personState'
import { goToAccount } from '../account.js'
import addOn from '../index.js'
import { places } from '../places'

vi.mock('../account.js', () => ({ goToAccount: vi.fn(async () => {}) }))

const own = { accountId: '7', name: 'Personal', role: 'admin', founder: true }
const acme = { accountId: '8', name: 'Acme', role: 'member' }
const engine = { accountId: '9', name: 'Engine Works', role: 'member' }
const settled = async () => {
  for (let i = 0; i < 6; i++) await new Promise((r) => setTimeout(r, 0))
  await nextTick()
}

describe('moving a workspace to another organization', () => {
  let app, page, state

  beforeEach(() => {
    state = { user: { id: '7' }, accounts: [own, acme, engine], refused: null, moves: [] }
    vi.stubGlobal('fetch', vi.fn(async (url, init) => {
      const res = (status, body) => ({ ok: status < 300, status, headers: new Headers(), json: async () => body })
      if (url.endsWith('/auth/user')) return state.user ? res(200, state.user) : res(500, { error: { message: 'the server is away' } })
      if (url.endsWith('/organizations')) return res(200, { accounts: state.accounts })
      if (url.endsWith('/organization-invitations')) return res(200, { invitations: [] })
      state.moves.push([url, init.method, new Headers(init.headers).get('X-Requested-With'), init.body])
      return state.refused ? res(409, { error: { message: state.refused } }) : res(204)
    }))
    goToAccount.mockClear()
    forgetUser()
  })
  afterEach(() => {
    app?.unmount()
    page?.remove()
    places.value = []
    vi.unstubAllGlobals()
  })

  const open = async (props = {}) => {
    await addOn.accounts()
    page = document.createElement('div')
    document.body.append(page)
    const [tab] = workspaceSettingsTabs([addOn])
    app = createApp(tab.component, reactive({ workspaceId: 'w1', ...props }))
    app.mount(page)
    await settled()
  }
  const one = (name) => document.querySelector(`[data-test="${name}"]`)
  const button = (text) => [...document.querySelectorAll('button')].filter((b) => b.textContent.trim() === text).at(-1)
  const choose = async (id) => {
    one('move-organization').value = id
    one('move-organization').dispatchEvent(new Event('change'))
    await nextTick()
  }
  const ask = async () => {
    one('move-workspace').click()
    await settled()
  }

  it('is there only for who is in two or more organizations', async () => {
    const tabs = () => workspaceSettingsTabs([addOn]).map((t) => t.label)
    expect(tabs()).toEqual([])
    state.accounts = [own]
    await addOn.accounts()
    expect(tabs()).toEqual([])
    state.accounts = [own, acme]
    await addOn.accounts()
    expect(tabs()).toEqual(['Organization'])
    forgetPersonState()
    expect(tabs()).toEqual([])
  })

  it('knows nothing of who was signed in before, nor an older list', async () => {
    const answers = []
    const read = () => {
      const done = addOn.accounts()
      return { done, answer: answers.shift() }
    }
    const fetched = globalThis.fetch
    vi.stubGlobal('fetch', vi.fn((url, init) => (url.endsWith('/organizations')
      ? new Promise((resolve) => answers.push((accounts) => resolve({ ok: true, status: 200, headers: new Headers(), json: async () => ({ accounts }) })))
      : fetched(url, init))))
    const before = read()
    forgetPersonState()
    before.answer([own, acme])
    await before.done
    expect(places.value).toEqual([])
    const [older, newer] = [read(), read()]
    newer.answer([own, engine])
    await newer.done
    older.answer([own, acme])
    await older.done
    expect(places.value).toEqual([own, engine])
  })

  it('offers the other organizations, and moves it once confirmed', async () => {
    await open()
    expect([...one('move-organization').options].map((o) => o.textContent)).toEqual(['Choose an organization', 'Acme', 'Engine Works'])
    expect(one('move-workspace').disabled).toBe(true)
    await choose('9')
    await ask()
    expect(one('move-target').textContent).toBe('Engine Works')
    button('Cancel').click()
    await settled()
    expect(state.moves).toEqual([])
    await ask()
    button('Move workspace').click()
    await settled()
    expect(state.moves).toEqual([['/api/v1/organization/workspaces/w1/move', 'POST', 'fetch', '{"accountId":"9"}']])
    expect(goToAccount).toHaveBeenCalledWith('9', { page: '/workspaces/w1?moved=w1' })
  })

  it('leaves out the organization worked on', async () => {
    state.user = { id: '7', accountId: '8' }
    await open()
    expect([...one('move-organization').options].map((o) => o.value)).toEqual(['', '7', '9'])
  })

  it('says why it was refused, and stays', async () => {
    state.refused = 'an agent is still running'
    await open()
    await choose('8')
    await ask()
    button('Move workspace').click()
    await settled()
    expect(one('move-error').textContent).toBe('An agent is still running.')
    expect(goToAccount).not.toHaveBeenCalled()
    expect(one('move-workspace').disabled).toBe(false)
    await choose('9')
    expect(one('move-error')).toBeNull()
  })

  it('offers nothing where the account worked on cannot be read', async () => {
    state.user = null
    await open()
    expect(one('move-organization').options).toHaveLength(1)
    expect(one('move-error').textContent).not.toBe('')
  })

  it('moves no fork alone', async () => {
    await open({ isFork: true })
    expect(one('move-fork')).not.toBeNull()
    expect(one('move-organization')).toBeNull()
  })
})
