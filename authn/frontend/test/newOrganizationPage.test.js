// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The page that confirms an organization of one's own, from the profile menu. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { forgetUser } from '../../../agentrq/frontend/src/api'
import '../../../agentrq/frontend/src/addons'
import { bundledAddOns, setRegisteredAddOns } from '../../../agentrq/frontend/src/addOnRegistry'
import NewOrganizationPage from '../components/NewOrganizationPage.vue'
import { goToAccount } from '../account.js'

vi.mock('../account.js', () => ({ goToAccount: vi.fn(async () => {}) }))

const settled = async () => {
  for (let i = 0; i < 6; i++) await new Promise((r) => setTimeout(r, 0))
  await nextTick()
}

const PAT = { id: '8', accountId: '7', name: 'Pat Roe', email: 'pat@example.com', addons: ['paid', 'quiet'] }
const fay = { accountId: '7', name: 'Fay', role: 'member' }

describe('creating an organization', () => {
  let app, page, assign, reload, bundle, state

  beforeEach(() => {
    bundle = bundledAddOns()
    setRegisteredAddOns([{ name: 'paid', newOrganizationNote: 'It costs a plan.' }, { name: 'quiet' }])
    state = { user: PAT, accounts: [fay], canCreate: true, unsubscribed: undefined, refused: null, reason: undefined, made: 0, asked: [], broken: {} }
    vi.stubGlobal('fetch', vi.fn(async (url, init) => {
      const res = (status, body) => ({ ok: status < 300, status, headers: new Headers(), json: async () => body })
      // Signed out, there is nothing to renew either.
      if (url.endsWith('/auth/refresh')) return res(401, {})
      const broken = Object.entries(state.broken).find(([path]) => url.endsWith(path))
      if (broken) return res(broken[1], {})
      if (url.endsWith('/auth/user')) return state.user ? res(200, state.user) : res(401, {})
      if (url.endsWith('/organizations')) return res(200, { accounts: state.accounts, canCreate: state.canCreate, unsubscribed: state.unsubscribed })
      if (url.endsWith('/organization') && init?.method === 'POST') {
        if (state.refused) return res(409, { error: { message: state.refused, reason: state.reason } })
        state.made++
        const headers = new Headers(init.headers)
        state.asked.push([headers.get('Content-Type'), headers.get('X-Requested-With'), init.body])
        return res(200, { organization: {}, accountId: '90' })
      }
      return res(404, {})
    }))
    assign = vi.fn()
    reload = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign, reload })
    goToAccount.mockClear()
    forgetUser()
  })

  afterEach(() => {
    app?.unmount()
    page?.remove()
    setRegisteredAddOns(bundle)
    vi.unstubAllGlobals()
  })

  const type = async (text) => {
    const input = page.querySelector('[data-test="new-organization-name"]')
    input.value = text
    input.dispatchEvent(new Event('input'))
    await nextTick()
  }
  const opened = async (name = 'Acme') => {
    await open()
    await type(name)
  }
  const open = async () => {
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(NewOrganizationPage)
    app.mount(page)
    await settled()
  }
  const said = (el = page) => el.textContent.replace(/\s+/g, ' ').trim()
  const button = (label) => [...page.querySelectorAll('button')].find((b) => said(b) === label)
  const press = async (label) => {
    button(label).click()
    await settled()
  }

  it('says what happens, with what the add-ons that are on add, and makes nothing by opening', async () => {
    await open()
    expect(said(page.querySelector('h1'))).toBe('Create an organization')
    expect(said()).toContain('You are its admin and move to it. It starts empty, and you keep the organizations you are in.')
    expect(page.querySelector('[data-test="new-organization-note"]').textContent).toBe('It costs a plan.')
    expect(state.made).toBe(0)
    expect(assign).not.toHaveBeenCalled()
  })

  it('says nothing of an add-on that is off', async () => {
    state.user = { ...PAT, addons: [] }
    await open()
    expect(page.querySelector('[data-test="new-organization-note"]')).toBeNull()
  })

  it('creates it once, however often the button is pressed, and goes to it', async () => {
    await opened()
    button('Create organization').click()
    button('Create organization').click()
    await settled()
    expect(state.made).toBe(1)
    expect(state.asked).toEqual([['application/json', 'fetch', '{"name":"Acme"}']])
    expect(goToAccount).toHaveBeenCalledTimes(1)
    expect(goToAccount).toHaveBeenCalledWith('90')
  })

  const ACME = { accountId: '90', name: 'Acme', url: '/settings?tab=addon-stripe-billing' }
  const sentence = () => said(page.querySelector('[data-test="new-organization-unsubscribed"]'))

  it('sends somebody who is in no organization to the app, which has its own page for them', async () => {
    state.user = { ...PAT, noAccount: true }
    await open()
    expect(assign).toHaveBeenCalledWith('/')
    expect(page.querySelector('form')).toBeNull()
  })

  it('names the one without a subscription in place of the form, and leads to its Billing', async () => {
    state.canCreate = false
    state.unsubscribed = ACME
    await open()
    expect(sentence()).toBe('You can create another organization once “Acme” has a subscription.')
    expect(page.querySelector('form')).toBeNull()
    expect(assign).not.toHaveBeenCalled()
    await press('Go to its Billing')
    expect(goToAccount).toHaveBeenCalledWith('90', { page: '/settings?tab=addon-stripe-billing' })
    await press('Cancel')
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('says it can be deleted too to who is in another organization', async () => {
    state.canCreate = false
    state.unsubscribed = ACME
    state.accounts = [fay, { accountId: '90', name: 'Acme', role: 'admin' }]
    await open()
    expect(sentence()).toBe('You can create another organization once “Acme” has a subscription or is deleted.')
  })

  it('shows it when the server refuses for one that was made meanwhile', async () => {
    await opened()
    state.refused = 'your organization "Acme" has no subscription: subscribe for it, or delete it, before you create another'
    state.reason = 'unsubscribed'
    state.canCreate = false
    state.unsubscribed = ACME
    await press('Create organization')
    expect(sentence()).toBe('You can create another organization once “Acme” has a subscription.')
    expect(state.made).toBe(0)
  })

  it('says it on the form when the tenth was made meanwhile', async () => {
    await opened()
    state.refused = 'you have 10 organizations of your own, the most one user may have: delete one to create another'
    state.canCreate = false
    await press('Create organization')
    expect(said(page.querySelector('[role="alert"]'))).toContain('You have 10 organizations of your own')
    expect(assign).not.toHaveBeenCalled()
  })

  it('says why the server refused, and can be tried again', async () => {
    await opened()
    state.refused = 'your organization is still being deleted: try again in a minute'
    await press('Create organization')
    expect(said(page.querySelector('[role="alert"]'))).toBe('Your organization is still being deleted: try again in a minute.')
    expect(goToAccount).not.toHaveBeenCalled()
    state.refused = null
    await press('Create organization')
    expect(state.made).toBe(1)
  })

  it('creates nothing for somebody else who signed in meanwhile', async () => {
    await opened()
    state.user = { ...PAT, id: '9' }
    await press('Create organization')
    expect(state.made).toBe(0)
    expect(reload).toHaveBeenCalled()
  })

  it('goes back on Cancel', async () => {
    await open()
    await press('Cancel')
    expect(assign).toHaveBeenCalledWith('/')
    expect(state.made).toBe(0)
  })

  it('asks for a name, and makes nothing without one', async () => {
    await open()
    expect(button('Create organization').disabled).toBe(true)
    await type('   ')
    expect(button('Create organization').disabled).toBe(true)
    page.querySelector('form').dispatchEvent(new Event('submit'))
    await settled()
    expect(state.made).toBe(0)
    await type('  Acme  ')
    await press('Create organization')
    expect(state.asked[0][2]).toBe('{"name":"Acme"}')
  })

  it('sends who may not make one to the app, and who is signed out to the sign-in', async () => {
    state.canCreate = false
    await open()
    expect(assign).toHaveBeenCalledWith('/')
    app.unmount()
    page.remove()
    assign.mockClear()
    state.user = null
    forgetUser()
    await open()
    expect(assign).toHaveBeenCalledWith('/login')
  })

  it('says it could not be loaded, and reads again when asked', async () => {
    state.broken = { '/organizations': 500 }
    await open()
    expect(said(page.querySelector('h1'))).toBe('This page could not be loaded')
    state.broken = {}
    await press('Try again')
    expect(said(page.querySelector('h1'))).toBe('Create an organization')
    expect(goToAccount).not.toHaveBeenCalled()
  })

  it('goes to their own account when removed from the organization they were on', async () => {
    state.broken = { '/auth/user': 403 }
    await open()
    expect(goToAccount).toHaveBeenCalledWith('')
  })

  it('says the server did not answer when it cannot ask who is signed in', async () => {
    await opened()
    state.broken = { '/auth/user': 500 }
    await press('Create organization')
    expect(said(page.querySelector('[role="alert"]'))).toBe('The server did not answer. Try again.')
    expect(state.made).toBe(0)
  })

  it('waits out a server that is away, and says so', async () => {
    state.broken = { '/auth/user': 503 }
    await open()
    expect(said()).toContain('The server is not available right now')
    expect(said()).not.toContain('could not be loaded')
  })

  it('still says what an add-on adds when the first read of who is signed in failed', async () => {
    state.broken = { '/auth/user': 500 }
    await open()
    state.broken = {}
    await press('Try again')
    expect(page.querySelector('[data-test="new-organization-note"]')?.textContent).toBe('It costs a plan.')
  })

  it('goes to their own account when removed from the organization they were on, at the press too', async () => {
    await opened()
    state.broken = { '/auth/user': 403 }
    await press('Create organization')
    expect(goToAccount).toHaveBeenCalledWith('')
    expect(page.querySelector('[role="alert"]')).toBeNull()
    expect(state.made).toBe(0)
  })
})
