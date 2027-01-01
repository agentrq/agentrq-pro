// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** Moving everything to another organization, on the Organization tab. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import { forgetUser } from '../../../agentrq/frontend/src/api'
import { goToAccount } from '../account.js'
import { closedAccount } from '../../../agentrq/frontend/src/utils/closedAccount'
import addOn from '../index.js'
import { places } from '../places'

vi.mock('../account.js', () => ({ goToAccount: vi.fn(async () => {}) }))

const own = { accountId: '7', name: 'Personal', role: 'admin', founder: true }
const acme = { accountId: '8', name: 'Acme', role: 'member' }
const organization = { id: '18', name: 'Personal', plan: 'licensed', members: [{ userId: '7', name: 'Ada', email: '', picture: '', role: 'admin', founder: true }] }
const [tab] = addOn.accountSettingsTabs
const settled = async () => {
  for (let i = 0; i < 8; i++) await vi.advanceTimersByTimeAsync(0)
  await nextTick()
}

describe('moving everything to another organization', () => {
  let app, page, state

  beforeEach(() => {
    vi.useFakeTimers()
    state = {
      user: { id: '7' }, move: { state: '' }, asked: [], refused: null,
      preview: { name: 'Acme', refusals: [], staying: [{ title: 'Teams', names: ['Crew', 'Ops'] }] },
      machines: { machines: [{ id: 'm1', name: 'build-box', online: true, sessions: 2 }, { id: 'm2', hostname: 'laptop', online: false }, { id: 'm3', name: 'idle', online: true }] },
      workspaces: { workspaces: [{ id: 'a' }, { id: 'b' }, { id: 'c' }] },
    }
    vi.stubGlobal('fetch', vi.fn(async (url, init) => {
      const res = (status, body) => ({ ok: status < 300, status, headers: new Headers(), json: async () => body })
      if (url.endsWith('/auth/user')) return res(200, state.user)
      if (url.endsWith('/machines')) return res(200, state.machines)
      if (url.includes('/workspaces')) return res(200, state.workspaces)
      if (url.endsWith('/organization')) return res(200, { organization })
      if (init?.method === 'POST') {
        state.asked.push([url.replace(/.*\/api\/v1/, ''), new Headers(init.headers).get('X-Requested-With'), JSON.parse(init.body)])
        if (state.refused) return res(409, { error: { message: state.refused } })
        state.move = { state: 'stopping', accountId: '8' }
        return res(202, state.move)
      }
      if (url.endsWith('/organization/move')) return state.status ? res(state.status, { error: 'another_account' }) : state.move ? res(200, state.move) : res(500, { error: { message: 'away' } })
      return state.preview ? res(200, state.preview) : res(404, { error: { message: 'not found' } })
    }))
    places.value = [own, acme]
    goToAccount.mockClear()
    forgetUser()
    closedAccount.value = null
  })
  afterEach(() => {
    app?.unmount()
    page?.remove()
    places.value = []
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  const open = async () => {
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(tab.component)
    app.component('RouterLink', { props: ['to'], setup: (p, { slots }) => () => h('a', { href: p.to }, slots.default()) })
    app.mount(page)
    await settled()
  }
  const one = (name) => document.querySelector(`[data-test="${name}"]`)
  const said = (name) => one(name)?.textContent.replace(/\s+/g, ' ').trim()
  const confirm = () => [...document.querySelectorAll('button')].filter((b) => b.textContent.trim() === 'Move everything').at(-1)
  const look = async () => {
    one('move-everything-to').value = '8'
    one('move-everything-to').dispatchEvent(new Event('change'))
    await nextTick()
    one('move-everything-look').click()
    await settled()
  }
  const agree = async (name = 'Acme') => {
    one('confirm-text').value = name
    one('confirm-text').dispatchEvent(new Event('input'))
    await nextTick()
    confirm().click()
    await settled()
  }
  const later = async (ms = 1000) => {
    await vi.advanceTimersByTimeAsync(ms)
    await settled()
  }

  it('is there only for who is in two or more organizations', async () => {
    places.value = [own]
    await open()
    expect(one('organization-people')).not.toBeNull()
    expect(one('move-everything')).toBeNull()
    places.value = [own, acme]
    await settled()
    expect([...one('move-everything-to').options].map((o) => o.textContent)).toEqual(['Choose an organization', 'Acme'])
    expect(one('organization-arrived')).toBeNull()
  })

  it('says what happens, takes the name and goes there once all has moved', async () => {
    await open()
    await look()
    expect(said('move-everything-goes')).toContain('3 workspaces, archived ones and forks too, and all else that is yours here move to Acme.')
    expect(said('move-everything-machines')).toBe('All your agents stop. After the move you have to start them again yourself. Your machines come along:build-box, 2 agentslaptop, offlineidle, 0 agents')
    expect(said('move-everything-stays')).toBe('What belongs to others too stays in this organization:Teams: Crew, Ops')
    expect(confirm().disabled).toBe(true)

    await agree()
    expect(state.asked).toEqual([['/organization/move', 'fetch', { accountId: '8', name: 'Acme' }]])
    expect(said('move-everything-progress')).toContain('everything then moves to Acme. You can close this page')
    expect(document.activeElement).toBe(one('move-everything-progress'))
    expect(one('move-everything-to')).toBeNull()

    await later()
    state.move = null // the server restarts
    await later()
    expect(goToAccount).not.toHaveBeenCalled()
    state.move = { state: 'moved', accountId: '8' }
    await later()
    expect(goToAccount.mock.calls).toEqual([['8', { page: '/settings?tab=addon-authn-organization&moved=all' }]])
  })

  it('moves one with nothing on it', async () => {
    state.machines = {}
    state.workspaces = {}
    state.preview.staying = []
    await open()
    await look()
    expect(said('move-everything-goes')).toContain('0 workspaces')
    expect(one('move-everything-machines').querySelector('ul')).toBeNull()
    expect(said('move-everything-machines')).toBe('All your agents stop. After the move you have to start them again yourself.')
    expect(one('move-everything-gitlab')).toBeNull()
    expect(one('move-everything-stays')).toBeNull()
    // Closed, nothing is asked.
    ;[...document.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Cancel').click()
    await settled()
    expect(one('confirm-text')).toBeNull()
    expect(state.asked).toEqual([])
  })

  it('says why it cannot, and by how much', async () => {
    state.preview.refusals = ['You would have 2 machines too many there.', 'nothing can run there']
    await open()
    await look()
    expect(one('confirm-text')).toBeNull()
    expect([...one('move-everything-refused').children].map((p) => p.textContent)).toEqual(['You would have 2 machines too many there.', 'Nothing can run there.'])
    one('move-everything-to').dispatchEvent(new Event('change'))
    await nextTick()
    expect(one('move-everything-refused')).toBeNull()

    state.preview = null
    await look()
    expect(said('move-everything-refused')).toBe('Not found.')
  })

  it('says what the server refuses at the last moment', async () => {
    await open()
    await look()
    state.refused = 'an export is running'
    await agree()
    expect(said('move-everything-refused')).toBe('An export is running.')
    expect(one('move-everything-look').disabled).toBe(false)
    expect(one('move-everything-progress')).toBeNull()
  })

  it('follows one that runs already, and says why it failed', async () => {
    state.move = { state: 'stopping', accountId: '8' }
    await open()
    expect(said('move-everything-progress')).toContain('moves to Acme')
    state.move = { state: 'failed', accountId: '8', why: 'an agent did not stop' }
    await later()
    expect(said('move-everything-refused')).toBe('An agent did not stop.')
    expect(one('move-everything-to')).not.toBeNull()
  })

  it('no longer follows one it is refused to see, but does one it may ask about later', async () => {
    state.move = { state: 'stopping', accountId: '8' }
    await open()
    for (state.status of [408, 429, 503]) {
      await later()
      expect(one('move-everything-progress')).not.toBeNull()
    }
    state.status = 409
    await later()
    expect(said('move-everything-refused')).toBe('This page can no longer follow the move. Load it again to see where it is.')
    const asked = fetch.mock.calls.length
    await later(5000)
    expect(fetch.mock.calls.length).toBe(asked)
  })

  it('is there for who has no plan here, whose lists are closed', async () => {
    await open()
    closedAccount.value = { message: 'It has no plan.', pages: ['/no-plan'] }
    const asked = fetch.mock.calls.length
    await look()
    expect(fetch.mock.calls.slice(asked).filter(([url]) => /\/(machines|workspaces)/.test(url))).toEqual([])
    expect(said('move-everything-goes')).toContain('All your workspaces, archived ones and forks too,')
    expect(said('move-everything-machines')).toContain('Your machines come along.')
    await agree()
    expect(state.asked).toHaveLength(1)
  })

  it('says that a GitLab connection is lost', async () => {
    state.preview.losesGitLab = true
    await open()
    await look()
    expect(said('move-everything-gitlab')).toContain('Your GitLab connection here is removed, as you have one there already.')
  })

  it('names an organization it does not know', async () => {
    state.move = { state: 'stopping', accountId: '9' }
    await open()
    expect(said('move-everything-progress')).toContain('moves to the other organization')
  })

  it('tells of one that failed while nobody looked', async () => {
    state.move = { state: 'failed', accountId: '8', why: 'an agent did not stop' }
    await open()
    expect(said('move-everything-refused')).toBe('An agent did not stop.')
  })

  it('offers it where how far the last one is cannot be read', async () => {
    state.move = null
    await open()
    expect(one('move-everything-to')).not.toBeNull()
    expect(one('move-everything-refused')).toBeNull()
  })

  it('stops asking once the page is left', async () => {
    state.move = { state: 'stopping', accountId: '8' }
    await open()
    const before = fetch.mock.calls.length
    // Left while it asks, and while it waits to.
    let answer
    fetch.mockImplementationOnce(() => new Promise((resolve) => { answer = resolve }))
    await later()
    app.unmount()
    answer({ ok: true, status: 200, headers: new Headers(), json: async () => ({ state: 'moved', accountId: '8' }) })
    await later(5000)
    expect(fetch.mock.calls.length).toBe(before + 1)
    expect(goToAccount).not.toHaveBeenCalled()
  })

  it('asks nothing more when it is left before the first answer, or as the move begins', async () => {
    await open()
    await look()
    let answer
    fetch.mockImplementationOnce(() => new Promise((resolve) => { answer = resolve }))
    await agree()
    app.unmount()
    answer({ ok: true, status: 202, headers: new Headers(), json: async () => ({ state: 'stopping' }) })
    const asked = fetch.mock.calls.length
    await later(5000)
    expect(fetch.mock.calls.length).toBe(asked)
  })

  it('says where the agents are started once all is there', async () => {
    window.history.replaceState(null, '', '/settings?tab=addon-authn-organization&moved=all')
    await open()
    expect(said('organization-arrived')).toContain('Your agents are stopped: start them again from Machines or from a workspace.')
    expect(one('organization-arrived-machines').getAttribute('href')).toBe('/machines')
    window.history.replaceState(null, '', '/')
  })
})
