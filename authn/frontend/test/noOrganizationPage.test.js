// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The page of a person who is in no organization: what they can still do. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { forgetUser } from '../../../agentrq/frontend/src/api'
import addOn from '../index.js'
import '../../../agentrq/frontend/src/addons'
import { bundledAddOns, setRegisteredAddOns } from '../../../agentrq/frontend/src/addOnRegistry'
import NoOrganizationPage from '../components/NoOrganizationPage.vue'
import { goToAccount } from '../account.js'

vi.mock('../account.js', () => ({ goToAccount: vi.fn(async () => {}) }))

const settled = async () => {
  for (let i = 0; i < 6; i++) await new Promise((r) => setTimeout(r, 0))
  await nextTick()
}

const PAT = { id: '8', name: 'Pat Roe', email: 'pat@example.com', noAccount: { pages: ['/no-organization'] } }
const invitation = (more = {}) => ({ id: '30', organizationName: 'Engine Works', invitedByName: 'Fay', role: 'member', email: 'pat@example.com', expiresAt: '2027-01-04T12:00:00Z', ...more })

// The server as the page calls it. `refuse[method path]` answers that call
// with [status, error] instead.
function server({ user = PAT, mine = [] } = {}) {
  const state = { mine: [...mine], refuse: {}, calls: [], signedIn: user, asked: {}, joined: null, renewed: [] }
  const res = (status, body, headers = {}) => ({ ok: status < 300, status, headers: new Headers(headers), json: async () => body, blob: async () => new Blob(['x']) })
  state.fetch = vi.fn(async (url, init) => {
    const method = init?.method ?? 'GET'
    const path = url.replace('/api/v1', '')
    // A renewal puts the session of who joined, and never switched, where they
    // joined.
    if (path === '/auth/refresh') {
      if (!state.signedIn) return res(401, {})
      state.renewed.push(new Headers(init?.headers).get('X-Requested-With'))
      if (state.refuse['POST /auth/refresh']) return res(state.refuse['POST /auth/refresh'][0], {})
      state.signedIn = state.joined ?? state.signedIn
      return res(200, {})
    }
    if (path.startsWith('/push')) return res(404, {})
    const refusal = state.refuse[`${method} ${path}`]
    if (path === '/auth/user') {
      if (refusal) return res(refusal[0], { error: refusal[1] })
      return state.signedIn ? res(200, state.signedIn) : res(401, {})
    }
    state.calls.push(`${method} ${path}${init?.body ? ` ${init.body}` : ''}`)
    state.asked[`${method} ${path}`] = new Headers(init?.headers).get('X-Requested-With')
    if (refusal) return res(refusal[0], { error: refusal[1] })
    if (path === '/organization-invitations') return res(200, { invitations: state.mine })
    if (path === '/organization') return res(200, { organization: { id: '70', name: 'Personal' } })
    if (path === '/account/export') return res(200, {}, { 'Content-Disposition': 'attachment; filename="mine.json.gz"' })
    if (path.endsWith('/accept')) return res(200, { accountId: '7' })
    if (path.endsWith('/decline')) state.mine = state.mine.filter((i) => !path.includes(`/${i.id}/`))
    return res(204)
  })
  return state
}

let app, page, assign, reload
const one = (name) => document.body.querySelector(`[data-test="${name}"]`)
const all = (name) => [...document.body.querySelectorAll(`[data-test="${name}"]`)]
const said = (el = page) => el.textContent.replace(/\s+/g, ' ').trim()
const title = () => said(page.querySelector('h1'))
const button = (label, root = document.body) => [...root.querySelectorAll('button')].find((b) => said(b) === label)
const press = async (label, root) => {
  button(label, root).click()
  await settled()
}
const dialog = () => document.body.querySelector('[role="dialog"]')
const typed = async (value) => {
  const field = dialog().querySelector('input')
  field.value = value
  field.dispatchEvent(new Event('input'))
  await nextTick()
}

async function open(options, prepare) {
  const state = server(options)
  prepare?.(state)
  vi.stubGlobal('fetch', state.fetch)
  assign = vi.fn()
  reload = vi.fn()
  vi.stubGlobal('location', { pathname: '/no-organization', search: '', hash: '', origin: 'http://localhost', assign, reload })
  page = document.createElement('div')
  document.body.append(page)
  app = createApp(NoOrganizationPage)
  app.mount(page)
  await settled()
  return state
}

const close = () => {
  app?.unmount()
  app = null
  page?.remove()
  forgetUser()
}

beforeEach(() => {
  URL.createObjectURL = vi.fn(() => 'blob:mine')
  URL.revokeObjectURL = vi.fn()
})
afterEach(() => {
  close()
  document.body.innerHTML = ''
  sessionStorage.clear()
  localStorage.clear()
  vi.unstubAllGlobals()
  vi.useRealTimers()
  vi.clearAllMocks()
})

describe('the page’s place', () => {
  it('is outside the app, which has nothing to show them', async () => {
    const route = addOn.pages.find((p) => p.path === '/no-organization')
    expect(route.meta.public).toBe(true)
    expect((await route.component()).default).toBe(NoOrganizationPage)
  })

  it('goes to sign in for nobody, and to the app for who has an account', async () => {
    let state = await open({ user: null })
    expect(assign).toHaveBeenCalledWith('/login')
    expect(state.calls).toEqual([])
    close()
    state = await open({ user: { id: '8', email: 'pat@example.com' } })
    expect(assign).toHaveBeenCalledWith('/')
    expect(state.calls).toEqual([])
  })
})

describe('somebody in no organization', () => {
  it('is told who is signed in and what they can do, and nothing is made', async () => {
    const state = await open()
    expect(title()).toBe('You are not in an organization')
    expect(said()).toContain('Signed in as Pat Roe · pat@example.com')
    expect(said()).toContain('If you were removed from one, what is yours there is kept, closed, and yours again if you are invited and join once more.')
    expect([all('invitation-row'), !!button('Create an organization'), !!button('Export my data'), !!button('Delete my account'), !!button('Sign out')])
      .toEqual([[], true, true, true, true])
    expect(state.calls).toEqual(['GET /organization-invitations'])
  })

  it('goes by the address alone without a name', async () => {
    await open({ user: { ...PAT, name: '' } })
    expect(said()).toContain('Signed in as pat@example.com')
    expect(said()).not.toContain('·')
  })

  it('makes an organization of their own by the button, and loads the app anew', async () => {
    const state = await open()
    await press('Create an organization')
    expect(state.calls).toContain('POST /organization')
    // The server answers only its own pages.
    expect(state.asked['POST /organization']).toBe('fetch')
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('says why none could be made, and stays', async () => {
    await open({}, (s) => { s.refuse['POST /organization'] = [500, {}] })
    await press('Create an organization')
    expect(said(one('no-organization-problem'))).toBe('Failed to create your organization.')
    expect(assign).not.toHaveBeenCalled()
  })

  it('joins who invited them, or says no', async () => {
    const state = await open({ mine: [invitation(), invitation({ id: '31', organizationName: 'Globex', invitedByName: '', role: 'admin' })] })
    expect(all('invitation-row').map((r) => said(r))).toEqual([
      'Engine WorksFay · as a member · until Jan 4, 2027JoinNo, thanks',
      'GlobexAs an admin · until Jan 4, 2027JoinNo, thanks',
    ])
    await press('No, thanks')
    expect(state.calls).toContain('POST /organization-invitations/30/decline')
    expect(all('invitation-row')).toHaveLength(1)
    await press('Join')
    expect(state.calls).toContain('POST /organization-invitations/31/accept')
    expect(goToAccount).toHaveBeenCalledWith('7')
  })

  it('leaves for the app when the no gave them an organization of their own', async () => {
    const state = await open({ mine: [invitation()] })
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => {
      if (url.endsWith('/decline')) state.signedIn = { id: '8', email: 'pat@example.com' }
      return served(url, init)
    })
    await press('No, thanks')
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('says why an invitation was not taken, with those there are now', async () => {
    const state = await open({ mine: [invitation()] }, (s) => { s.refuse['POST /organization-invitations/30/accept'] = [403, { message: 'every seat of the organization is taken or invited' }] })
    state.mine = []
    await press('Join')
    expect(said(one('no-organization-problem'))).toBe('Every seat of the organization is taken or invited.')
    expect(all('invitation-row')).toEqual([])
  })

  // An invitation taken back gives somebody new an organization of their own.
  it('goes on into the app when the refusal left them one', async () => {
    const state = await open({ mine: [invitation()] }, (s) => { s.refuse['POST /organization-invitations/30/accept'] = [404, { message: 'no such invitation' }] })
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => {
      if (url.endsWith('/accept')) state.signedIn = { id: '8', email: 'pat@example.com' }
      return served(url, init)
    })
    await press('Join')
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('goes to sign in when the session ended meanwhile', async () => {
    const state = await open({ mine: [invitation()] })
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => {
      if (url.endsWith('/decline')) state.signedIn = null
      return served(url, init)
    })
    await press('No, thanks')
    expect(assign).toHaveBeenCalledWith('/login')
    expect(said()).toContain('Signed in as Pat Roe')
  })

  it('keeps the invitations it has when they cannot be read after a refusal', async () => {
    const state = await open({ mine: [invitation()] }, (s) => { s.refuse['POST /organization-invitations/30/accept'] = [500, {}] })
    state.refuse['GET /organization-invitations'] = [500, {}]
    // Nor can who they are.
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => {
      if (url.endsWith('/accept')) state.refuse['GET /auth/user'] = [500, {}]
      return served(url, init)
    })
    await press('Join')
    expect(said(one('no-organization-problem'))).toBe('Failed to join.')
    expect(all('invitation-row')).toHaveLength(1)
  })

  it('says so when their invitations could not be read, until they are', async () => {
    const state = await open({ mine: [invitation()] }, (s) => { s.refuse['GET /organization-invitations'] = [500, {}] })
    expect(said(one('no-organization-unread'))).toBe('Your invitations could not be loaded.')
    // Something else they do leaves it there.
    await press('Create an organization')
    state.refuse['POST /organization'] = [500, {}]
    await press('Create an organization')
    expect(said(one('no-organization-unread'))).toBe('Your invitations could not be loaded.')
    delete state.refuse['GET /organization-invitations']
    await press('Try again')
    expect(one('no-organization-unread')).toBeNull()
    expect(all('invitation-row')).toHaveLength(1)
  })

  it('takes a declined invitation off the list even when who they are is not told after it', async () => {
    const state = await open({ mine: [invitation()] })
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => {
      if (url.endsWith('/decline')) state.refuse['GET /auth/user'] = [500, {}]
      return served(url, init)
    })
    await press('No, thanks')
    expect(all('invitation-row')).toEqual([])
    expect(one('no-organization-problem')).toBeNull()
  })

  // Another tab signed somebody else in: this page still names the last person.
  it.each([
    ['somebody else', { ...PAT, id: '9', email: 'pat@elsewhere.example' }],
    ['nobody', null],
  ])('does nothing for %s who is signed in by now, and loads anew', async (_, now) => {
    const state = await open()
    await press('Delete my account')
    await typed('DELETE ALL MY DATA')
    state.signedIn = now
    await press('Delete my account', dialog())
    expect(state.calls.some((c) => c.startsWith('DELETE'))).toBe(false)
    expect(reload).toHaveBeenCalled()
  })

  it('does nothing while the server does not say who is signed in', async () => {
    const state = await open()
    state.refuse['GET /auth/user'] = [500, {}]
    await press('Create an organization')
    expect(said(one('no-organization-problem'))).toBe('The server did not answer. Try again.')
    expect(state.calls).not.toContain('POST /organization')
  })

  // Joined, then left the page before the app switched to the organization.
  it('goes into the app for who joined and whose session never followed', async () => {
    const state = await open({}, (s) => { s.joined = { id: '8', email: 'pat@example.com', accountId: '70' } })
    expect(state.renewed).toEqual(['fetch'])
    expect(assign).toHaveBeenCalledWith('/')
    expect(state.calls).toEqual([])
  })

  it.each([
    ['is refused', (s) => { s.refuse['POST /auth/refresh'] = [500, {}] }],
    ['never gets there', (s) => {
      const served = s.fetch.getMockImplementation()
      s.fetch.mockImplementation(async (url, init) => {
        if (url.endsWith('/auth/refresh')) throw new TypeError('offline')
        return served(url, init)
      })
    }],
  ])('shows the page all the same when renewing the session %s', async (_, set) => {
    await open({}, set)
    expect(title()).toBe('You are not in an organization')
  })

  // Another tab joined them to one: nothing here is theirs to do any more.
  it.each([
    ['creating', async () => press('Create an organization')],
    ['deleting', async () => {
      await press('Delete my account')
      await typed('DELETE ALL MY DATA')
      await press('Delete my account', dialog())
    }],
  ])('goes into the app instead of %s once they have an organization', async (_, act) => {
    const state = await open()
    state.signedIn = { id: '8', email: 'pat@example.com', accountId: '70' }
    await act()
    expect(assign).toHaveBeenCalledWith('/')
    expect(state.calls.filter((c) => !c.startsWith('GET'))).toEqual([])
    expect(one('no-organization-problem')).toBeNull()
  })

  // Removed from their last organization, their session is still on it.
  it('goes to their own account when the server refuses the one they are on', async () => {
    await open({}, (s) => { s.refuse['GET /auth/user'] = [403, 'account_not_allowed'] })
    expect(goToAccount).toHaveBeenCalledWith('')
  })

  it('offers to try again, never an empty page, when who they are is not told', async () => {
    const state = await open({}, (s) => { s.refuse['GET /auth/user'] = [500, {}] })
    expect(title()).toBe('This page could not be loaded')
    delete state.refuse['GET /auth/user']
    await press('Try again')
    expect(title()).toBe('You are not in an organization')
  })
})

describe('their data', () => {
  it('is saved to a file', async () => {
    const clicked = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    await open()
    const later = vi.spyOn(window, 'setTimeout')
    await press('Export my data')
    expect(clicked).toHaveBeenCalledTimes(1)
    expect(clicked.mock.instances[0].download).toBe('mine.json.gz')
    // The file's address is given back once the browser had time to read it.
    expect(URL.revokeObjectURL).not.toHaveBeenCalled()
    later.mock.calls.find(([, ms]) => ms === 40_000)[0]()
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:mine')
    later.mockRestore()
    clicked.mockRestore()
  })

  it('is deleted only for who typed the words, and they are signed out', async () => {
    const state = await open()
    await press('Delete my account')
    expect(said(dialog())).toContain('What is yours in an organization is not deleted: it is kept there, closed, and nobody sees it.')
    await press('Delete my account', dialog())
    expect(state.calls.some((c) => c.startsWith('DELETE'))).toBe(false)
    await typed('DELETE ALL MY DATA')
    await press('Delete my account', dialog())
    expect(state.calls).toContain('DELETE /account {"confirmation":"DELETE ALL MY DATA"}')
    expect(state.calls).toContain('POST /auth/logout')
    expect(title()).toBe('Your account is deleted')
    await press('Done')
    expect(assign).toHaveBeenCalledWith('/login')
  })

  it('is not deleted when they think again', async () => {
    const state = await open()
    await press('Delete my account')
    await press('Cancel', dialog())
    expect([dialog(), state.calls.some((c) => c.startsWith('DELETE'))]).toEqual([null, false])
  })

  it('says beside the button that creates one what the add-ons that are on add', async () => {
    const bundle = bundledAddOns()
    setRegisteredAddOns([{ name: 'paid', newOrganizationNote: 'It costs a plan.' }])
    await open({ user: { ...PAT, addons: ['paid'] } })
    expect(said(one('new-organization-note'))).toBe('It costs a plan.')
    close()
    await open()
    expect(one('new-organization-note')).toBeNull()
    setRegisteredAddOns(bundle)
  })

  it('says what the add-ons that are on keep, and nothing where none does', async () => {
    const bundle = bundledAddOns()
    setRegisteredAddOns([{ name: 'paid', keptAtDeletion: 'Receipts are kept.' }])
    await open({ user: { ...PAT, addons: ['paid'] } })
    await press('Delete my account')
    expect(said(one('delete-account-kept'))).toBe('Receipts are kept.')
    close()
    await open()
    await press('Delete my account')
    expect(one('delete-account-kept')).toBeNull()
    setRegisteredAddOns(bundle)
  })

  it('stays, and says why, when the server refuses', async () => {
    const state = await open({}, (s) => { s.refuse['DELETE /account'] = [409, { message: 'other people work in your organization' }] })
    await press('Delete my account')
    await typed('DELETE ALL MY DATA')
    await press('Delete my account', dialog())
    expect(said(one('no-organization-problem'))).toBe('Other people work in your organization.')
    expect(state.calls).not.toContain('POST /auth/logout')
    expect(title()).toBe('You are not in an organization')
  })

  it('is said deleted even where signing out gets no answer', async () => {
    await open({}, (s) => { s.refuse['POST /auth/logout'] = [500, {}] })
    await press('Delete my account')
    await typed('DELETE ALL MY DATA')
    await press('Delete my account', dialog())
    expect(title()).toBe('Your account is deleted')
  })
})

describe('signing out', () => {
  it('ends the session and loads anew', async () => {
    const state = await open()
    await press('Sign out')
    expect(state.calls).toContain('POST /auth/logout')
    expect(reload).toHaveBeenCalled()
  })

  it('asks first when unsent messages would be deleted', async () => {
    localStorage.setItem('agentrq:queued:w1:t1', JSON.stringify([{ id: 'a', text: 'hi' }]))
    const state = await open()
    await press('Sign out')
    expect(said(dialog())).toContain('1 message not sent yet will be deleted.')
    await press('Cancel', dialog())
    expect([dialog(), state.calls.includes('POST /auth/logout')]).toEqual([null, false])
    await press('Sign out')
    await press('Sign out', dialog())
    expect(state.calls).toContain('POST /auth/logout')
    expect(localStorage.getItem('agentrq:queued:w1:t1')).toBeNull()
  })

  it('says so when the server did not end it', async () => {
    await open({}, (s) => { s.refuse['POST /auth/logout'] = [500, {}] })
    await press('Sign out')
    expect(said(one('no-organization-problem'))).toBe('You are still signed in. Try again.')
    expect(reload).not.toHaveBeenCalled()
  })
})

// Last: the app holds its calls back after an answer that says the server is
// away, or when to come back.
describe('an export that is refused', () => {
  it('says why it was not, and when to ask again', async () => {
    const state = await open({}, (s) => { s.refuse['GET /account/export'] = [500, {}] })
    await press('Export my data')
    expect(said(one('no-organization-problem'))).toBe('Failed to export your data.')
    state.refuse['GET /account/export'] = [429, { message: 'too many exports today' }]
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => {
      const res = await served(url, init)
      if (url.endsWith('/account/export')) res.headers = new Headers({ 'Retry-After': '3600' })
      return res
    })
    await press('Export my data')
    expect(said(one('no-organization-problem'))).toMatch(/^Too many exports today\. Try again after \w{3}.*\d{2}:\d{2}.*\.$/)
  })
})

describe('a server that does not answer', () => {
  it('is said so, never an empty page', async () => {
    await open({}, (s) => { s.refuse['GET /auth/user'] = [503, {}] })
    expect(said()).toContain('The server is not available right now. Trying again…')
  })
})
