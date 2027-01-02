// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The page behind an invitation: nobody joins without having said yes. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import { forgetUser } from '../../../agentrq/frontend/src/api'
import addOn from '../index.js'
import InvitationPage from '../components/InvitationPage.vue'
import { goToAccount } from '../account.js'
import { acceptInvitation, askLater, declineInvitation } from '../api.js'
import { NOT_NOW } from '../words.js'

// The line of another add-on on what signing up means.
vi.mock('../../../agentrq/frontend/src/addons', () => ({ signUpNotes: () => [{ render: () => h('p', { 'data-test': 'note' }, 'We may write.') }] }))
vi.mock('../account.js', () => ({ goToAccount: vi.fn(async () => {}) }))

const settled = async () => {
  for (let i = 0; i < 4; i++) await new Promise((r) => setTimeout(r, 0))
  await nextTick()
}

const TOKEN = 'tok-123'
const KEY = 'agentrq:invitation'
const WENT = 'agentrq:invitation-signin'
const invitation = (more = {}) => ({ id: '30', organizationName: 'Acme', invitedByName: 'Fay', role: 'member', email: 'bob@example.com', expiresAt: '2027-01-04T12:00:00Z', ...more })
const masked = invitation({ id: undefined, email: 'b•••@example.com' })

// The server as the page calls it. `refuse[method path]` answers that call
// with [status, error] instead.
function server({ user = null, mine = [invitation()], matches = true, config = { googleLoginEnabled: true, githubLoginEnabled: true, oauth2Providers: [{ id: 'ac me', name: 'Acme SSO' }] } } = {}) {
  const state = { mine: [...mine], refuse: {}, calls: [], signedIn: user }
  const res = (status, body) => ({ ok: status < 300, status, headers: new Headers(), json: async () => body })
  state.fetch = vi.fn(async (url, init) => {
    const method = init?.method ?? 'GET'
    const path = url.replace('/api/v1', '')
    if (path === '/auth/user') return state.signedIn ? res(200, state.signedIn) : res(401, {})
    if (path === '/auth/refresh') return res(401, {})
    if (path.startsWith('/push')) return res(404, {})
    state.calls.push(`${method} ${path}${init?.body ? ` ${init.body}` : ''}`)
    const refusal = state.refuse[`${method} ${path}`]
    if (refusal) return res(refusal[0], { error: refusal[1] })
    if (path === '/auth/config') return res(200, config)
    if (path === '/auth/invitation') return res(200, { invitation: masked })
    if (path === '/organization-invitations/open') return res(200, { invitation: matches ? invitation() : masked, emailMatches: matches })
    if (path === '/organization-invitations') return res(200, { invitations: state.mine })
    if (path.endsWith('/accept')) return res(200, { accountId: '7' })
    if (path.endsWith('/decline')) state.mine = state.mine.filter((i) => !path.includes(`/${i.id}/`))
    return res(204)
  })
  return state
}

let app, page, assign, reload
const one = (name) => page.querySelector(`[data-test="${name}"]`)
const all = (name) => [...page.querySelectorAll(`[data-test="${name}"]`)]
const said = (el = page) => el.textContent.replace(/\s+/g, ' ').trim()
const title = () => said(page.querySelector('h1'))
const button = (label) => [...page.querySelectorAll('button')].find((b) => said(b) === label)
const press = async (label) => {
  button(label).click()
  await settled()
}

async function open(address = `/organization-invitation#${TOKEN}`, options) {
  const state = server(options)
  vi.stubGlobal('fetch', state.fetch)
  const url = new URL(address, 'http://localhost')
  assign = vi.fn()
  reload = vi.fn()
  vi.stubGlobal('location', { pathname: url.pathname, search: url.search, hash: url.hash, origin: url.origin, assign, reload })
  page = document.createElement('div')
  document.body.append(page)
  app = createApp(InvitationPage)
  app.mount(page)
  await settled()
  return state
}

const BOB = { id: '8', email: 'bob@example.com' }

let replaced
beforeEach(() => {
  replaced = vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})
})
afterEach(() => {
  app?.unmount()
  page?.remove()
  replaced.mockRestore()
  sessionStorage.clear()
  localStorage.clear()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  forgetUser()
})

describe('the page’s place', () => {
  it('opens without a sign-in', async () => {
    const [route] = addOn.pages
    expect(route.path).toBe('/organization-invitation')
    expect(route.meta.public).toBe(true)
    expect((await route.component()).default).toBe(InvitationPage)
  })

  it('takes the token out of the address bar and keeps it for the trip to the provider', async () => {
    await open()
    expect(sessionStorage.getItem(KEY)).toBe(TOKEN)
    expect(replaced).toHaveBeenCalledWith(window.history.state, '', '/organization-invitation')
  })

  it('reads again when another link is opened in the same tab, and stops listening with the page', async () => {
    await open()
    window.dispatchEvent(new Event('hashchange'))
    expect(reload).toHaveBeenCalledTimes(1)
    app.unmount()
    app = null
    window.dispatchEvent(new Event('hashchange'))
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('goes to sign in when there is nothing to show', async () => {
    const state = await open('/organization-invitation')
    expect(assign).toHaveBeenCalledWith('/login')
    expect(state.calls).toEqual([])
  })
})

describe('not signed in', () => {
  it('names the operator’s terms under the buttons, and none where there are none', async () => {
    await open(undefined, { config: { googleLoginEnabled: true, termsUrl: 'https://acme.example/terms', privacyUrl: 'https://acme.example/privacy' } })
    expect(said(one('terms-line'))).toBe('By continuing, you agree to the Terms of Service and the Privacy Policy.')
    expect(one('invitation-signin').compareDocumentPosition(one('terms-line')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    app.unmount()
    page.remove()
    await open()
    expect(all('invitation-signin')).toHaveLength(3)
    expect(one('terms-line')).toBeNull()
  })

  it('says who invites, as what and until when, with the address half hidden', async () => {
    const state = await open()
    expect(title()).toBe('Fay invites you to join Acme')
    expect(said()).toContain('You would join as a member, by signing in as b•••@example.com. If you already have an account, you keep it, and switch between the two in the profile menu. The invitation holds until Jan 4, 2027.')
    expect(all('invitation-signin').map((b) => said(b))).toEqual(['Continue with Google', 'Continue with GitHub', 'Continue with Acme SSO'])
    expect(state.calls).toContain(`POST /auth/invitation {"token":"${TOKEN}"}`)
  })

  it('takes a sign-in button as the yes, and only then leaves', async () => {
    const state = await open()
    expect(state.calls.some((c) => c.includes('/yes'))).toBe(false)
    await press('Continue with Acme SSO')
    expect(state.calls).toContain(`POST /auth/invitation/yes {"token":"${TOKEN}"}`)
    expect(assign).toHaveBeenCalledWith('/api/v1/auth/oauth2/ac%20me/login?invitation=yes')
  })

  it('goes to each provider’s own sign-in, with a yes for every press', async () => {
    // The server binds a yes to the sign-in started next, so one does not do
    // for two tries.
    const state = await open()
    await press('Continue with Google')
    expect(assign).toHaveBeenLastCalledWith('/api/v1/auth/google/login?invitation=yes')
    await press('Continue with GitHub')
    expect(assign).toHaveBeenLastCalledWith('/api/v1/auth/github/login?invitation=yes')
    expect(state.calls.filter((c) => c.startsWith('POST /auth/invitation/yes'))).toHaveLength(2)
  })

  it('stays, and says why, when the yes is refused', async () => {
    const state = await open()
    state.refuse['POST /auth/invitation/yes'] = [429, { message: 'too many tries, wait a minute' }]
    await press('Continue with Google')
    expect(assign).not.toHaveBeenCalled()
    expect(said(one('invitation-problem'))).toBe('Too many tries, wait a minute.')
  })

  it('says when this server has no way to sign in', async () => {
    await open(undefined, { config: {} })
    expect(all('invitation-signin')).toHaveLength(0)
    expect(said()).toContain('Signing in with a provider is not available on this server.')
  })

  it('says nobody’s name where none is given', async () => {
    const state = server()
    state.fetch.mockImplementation(async (url) => ({
      ok: !url.endsWith('/auth/user') && !url.endsWith('/refresh'),
      status: url.endsWith('/auth/user') || url.endsWith('/refresh') ? 401 : 200,
      headers: new Headers(),
      json: async () => (url.endsWith('/config') ? {} : { invitation: { ...masked, invitedByName: '', role: 'admin' } }),
    }))
    vi.stubGlobal('fetch', state.fetch)
    vi.stubGlobal('location', { pathname: '/organization-invitation', search: '', hash: `#${TOKEN}`, assign: vi.fn() })
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(InvitationPage)
    app.mount(page)
    await settled()
    expect(title()).toBe('You are invited to join Acme')
    expect(said()).toContain('You would join as an admin,')
  })
})

describe('an organization that goes by the name of who invites', () => {
  // What one that was never named is called to others: its founder's name.
  const own = invitation({ organizationName: 'Fay' })

  it('is not named twice', async () => {
    const state = server({ user: BOB, mine: [own] })
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => (url.endsWith('/open')
      ? { ok: true, status: 200, headers: new Headers(), json: async () => ({ invitation: own, emailMatches: true }) }
      : served(url, init)))
    vi.stubGlobal('fetch', state.fetch)
    vi.stubGlobal('location', { pathname: '/organization-invitation', search: '', hash: `#${TOKEN}`, assign: vi.fn() })
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(InvitationPage)
    app.mount(page)
    await settled()
    expect(title()).toBe('Fay invites you to join their organization')
    await press('No, thanks')
    expect(title()).toBe('You did not join Fay’s organization')
  })

  it('is not named twice in the list', async () => {
    await open('/organization-invitation?list=1', { user: BOB, mine: [own] })
    expect(said(one('invitation-row'))).toBe('FayAs a member · until Jan 4, 2027JoinNo, thanks')
  })
})

describe('an invitation that no longer counts', () => {
  it('says so, with one answer for every way it ended', async () => {
    sessionStorage.setItem(KEY, 'old')
    const state = server()
    state.refuse['POST /auth/invitation'] = [410, { message: 'this invitation is no longer valid', reason: 'invitationGone' }]
    vi.stubGlobal('fetch', state.fetch)
    assign = vi.fn()
    vi.stubGlobal('location', { pathname: '/organization-invitation', search: '', hash: '', assign })
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(InvitationPage)
    app.mount(page)
    await settled()
    expect(title()).toBe('This invitation is no longer valid')
    expect(said()).toContain('Ask whoever invited you for a new one.')
    expect(sessionStorage.getItem(KEY)).toBeNull()
    await press('Go to AgentRQ')
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('says so when it ends between the page and the yes', async () => {
    const state = await open()
    state.refuse['POST /auth/invitation/yes'] = [410, { message: 'gone', reason: 'invitationGone' }]
    await press('Continue with Google')
    expect(title()).toBe('This invitation is no longer valid')
    expect(assign).not.toHaveBeenCalled()
  })

  it('waits for a server that is away', async () => {
    const state = server()
    state.refuse['POST /auth/invitation'] = [503, { message: 'restarting' }]
    vi.stubGlobal('fetch', state.fetch)
    vi.stubGlobal('location', { pathname: '/organization-invitation', search: '', hash: `#${TOKEN}` })
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(InvitationPage)
    app.mount(page)
    await settled()
    expect(said()).toContain('The server is not available right now.')
  })

  it.each([500, 404])('keeps the link where the server only failed, or does not know the route (%i)', async (status) => {
    const state = server()
    state.refuse['POST /auth/invitation'] = [status, { message: 'internal server error' }]
    vi.stubGlobal('fetch', state.fetch)
    vi.stubGlobal('location', { pathname: '/organization-invitation', search: '', hash: `#${TOKEN}` })
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(InvitationPage)
    app.mount(page)
    await settled()
    expect(title()).toBe('The invitation could not be loaded')
    expect(sessionStorage.getItem(KEY)).toBe(TOKEN)
    delete state.refuse['POST /auth/invitation']
    await press('Try again')
    expect(title()).toBe('Fay invites you to join Acme')
  })
})

describe('signed in with the invited address', () => {
  it('joins at one press, and goes to that account', async () => {
    const state = await open(undefined, { user: BOB })
    expect(title()).toBe('Fay invites you to join Acme')
    expect(said()).toContain('You would join as a member. The invitation holds until Jan 4, 2027.')
    expect(all('invitation-signin')).toHaveLength(0)
    expect(button('Not now')).toBeUndefined()
    expect(state.calls).toEqual([`POST /organization-invitations/open {"token":"${TOKEN}"}`])
    await press('Join')
    expect(state.calls).toContain('POST /organization-invitations/30/accept')
    expect(sessionStorage.getItem(KEY)).toBeNull()
    expect(goToAccount).toHaveBeenCalledWith('7')
  })

  it('takes no for an answer', async () => {
    const state = await open(undefined, { user: BOB })
    await press('No, thanks')
    expect(state.calls).toContain('POST /organization-invitations/30/decline')
    expect(goToAccount).not.toHaveBeenCalled()
    expect(title()).toBe('You did not join Acme')
    expect(sessionStorage.getItem(KEY)).toBeNull()
    await press('Continue')
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('says why when joining is refused', async () => {
    const state = await open(undefined, { user: BOB })
    state.refuse['POST /organization-invitations/30/accept'] = [403, { message: 'every seat of the organization is taken', reason: 'noSeat' }]
    await press('Join')
    expect(said(one('invitation-problem'))).toBe('Every seat of the organization is taken.')
    expect(goToAccount).not.toHaveBeenCalled()
  })

  it('says at once that it did not work to who said yes by signing in, and lets them try again', async () => {
    sessionStorage.setItem(KEY, TOKEN)
    const state = await open('/organization-invitation?wait=1', { user: BOB })
    expect(said(one('invitation-problem'))).toBe(NOT_NOW)
    // A reload says it no more: there may be a seat by then.
    expect(replaced).toHaveBeenCalledWith(window.history.state, '', '/organization-invitation')
    state.refuse['POST /organization-invitations/30/accept'] = [409, { message: NOT_NOW.charAt(0).toLowerCase() + NOT_NOW.slice(1, -1), reason: 'notNow' }]
    await press('Join')
    expect(said(one('invitation-problem'))).toBe(NOT_NOW)
    expect(goToAccount).not.toHaveBeenCalled()
    // A way on that keeps the invitation, as it says that it does.
    await press('Not now')
    expect(assign).toHaveBeenCalledWith('/')
    expect(state.calls.filter((c) => /decline|later/.test(c))).toEqual([])
    delete state.refuse['POST /organization-invitations/30/accept']
    await press('Join')
    expect(goToAccount).toHaveBeenCalledWith('7')
  })

  it('says it above all their invitations where the browser keeps no link', async () => {
    await open('/organization-invitation?wait=1', { user: BOB })
    expect(one('invitation-problem').textContent).toBe(NOT_NOW)
    expect(button('Not now')).toBeDefined()
  })

  it('says nothing of seats to who is invited with another address', async () => {
    sessionStorage.setItem(KEY, TOKEN)
    await open('/organization-invitation?wait=1', { user: { id: '9', email: 'eve@example.com' }, matches: false })
    expect(one('invitation-problem')).toBeNull()
  })

  it('has a way on for who is invited with another address, and where the read fails', async () => {
    // Going on without it is what makes somebody new an organization of their
    // own, so the server is told, when no invitation of their own waits.
    const eve = await open(undefined, { user: { id: '9', email: 'eve@example.com' }, matches: false, mine: [] })
    // Refused or not, they go on.
    eve.refuse['POST /organization-invitations/later'] = [500, {}]
    await press('Go to AgentRQ')
    expect(eve.calls).toContain('POST /organization-invitations/later')
    expect(assign).toHaveBeenCalledWith('/')
    app.unmount()
    page.remove()
    forgetUser()

    const state = server({ user: BOB })
    state.refuse['POST /organization-invitations/open'] = [500, { message: 'internal server error' }]
    vi.stubGlobal('fetch', state.fetch)
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(InvitationPage)
    app.mount(page)
    await settled()
    assign.mockClear()
    await press('Go to AgentRQ')
    expect(state.calls).not.toContain('POST /organization-invitations/later')
    expect(assign).toHaveBeenCalledWith('/')
  })

  it.each([
    ['one of their own waits', (s) => s],
    ['that cannot be told', (s) => { s.refuse['GET /organization-invitations'] = [500, {}]; return s }],
  ])('tells the server nothing on the way past a link for another address when %s', async (_, set) => {
    const state = set(await open(undefined, { user: { id: '9', email: 'eve@example.com' }, matches: false }))
    await press('Go to AgentRQ')
    expect(state.calls).not.toContain('POST /organization-invitations/later')
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('says the invitation is gone when it was answered meanwhile', async () => {
    const state = await open(undefined, { user: BOB })
    state.refuse['POST /organization-invitations/30/accept'] = [404, { message: 'no such invitation' }]
    await press('Join')
    expect(title()).toBe('This invitation is no longer valid')
  })
})

describe('signed in with another address', () => {
  const EVE = { id: '9', email: 'eve@example.com' }

  it('never offers to join, and names both addresses', async () => {
    await open(undefined, { user: EVE, matches: false })
    expect(said()).toContain('This invitation is for b•••@example.com, and you are signed in as eve@example.com.')
    expect(button('Join')).toBeUndefined()
  })

  it('signs out and keeps the invitation, to sign in with the other', async () => {
    const state = await open(undefined, { user: EVE, matches: false })
    await press('Sign in with another account')
    expect(state.calls).toContain('POST /auth/logout')
    expect(reload).toHaveBeenCalled()
    expect(sessionStorage.getItem(KEY)).toBe(TOKEN)
  })

  it('asks first when unsent messages would be deleted, and deletes them', async () => {
    localStorage.setItem('agentrq:queued:w1:t1', JSON.stringify([{ id: 'a', text: 'hi' }]))
    const state = await open(undefined, { user: EVE, matches: false })
    await press('Sign in with another account')
    expect(state.calls).not.toContain('POST /auth/logout')
    const dialog = () => document.body.querySelector('[role="dialog"]')
    expect(dialog().textContent).toContain('1 message not sent yet will be deleted.')
    expect(said(document.activeElement)).toBe('Cancel')
    ;[...dialog().querySelectorAll('button')].find((b) => said(b) === 'Cancel').click()
    await settled()
    expect(dialog()).toBeNull()
    expect(localStorage.getItem('agentrq:queued:w1:t1')).not.toBeNull()

    await press('Sign in with another account')
    ;[...dialog().querySelectorAll('button')].find((b) => said(b) === 'Sign out').click()
    await settled()
    expect(state.calls).toContain('POST /auth/logout')
    expect(localStorage.getItem('agentrq:queued:w1:t1')).toBeNull()
    expect(sessionStorage.getItem(KEY)).toBe(TOKEN)
    expect(reload).toHaveBeenCalled()
  })

  it.each([
    ['is refused', () => ({ ok: false, status: 500 })],
    ['never gets there', () => { throw new TypeError('offline') }],
  ])('says when signing out %s', async (_, answer) => {
    const state = await open(undefined, { user: EVE, matches: false })
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => (url.endsWith('/auth/logout') ? answer() : served(url, init)))
    await press('Sign in with another account')
    expect(reload).not.toHaveBeenCalled()
    expect(said(one('invitation-problem'))).toBe('You are still signed in. Try again.')
  })
})

describe('asked once after signing in', () => {
  const two = [invitation(), invitation({ id: '31', organizationName: 'Globex', invitedByName: '', role: 'admin' })]
  const address = '/organization-invitation?ask=1&redirect_url=%2Fworkspaces%3Fa%3D1'

  it('lists what is open to the address, whatever link was kept', async () => {
    sessionStorage.setItem(KEY, TOKEN)
    const state = await open(address, { user: BOB, mine: two })
    expect(title()).toBe('You are invited')
    expect(all('invitation-row').map((r) => said(r))).toEqual([
      'AcmeFay · as a member · until Jan 4, 2027JoinNo, thanks',
      'GlobexAs an admin · until Jan 4, 2027JoinNo, thanks',
    ])
    expect(state.calls).toEqual(['GET /organization-invitations'])
  })

  it('leaves them open with Later, and goes where the sign-in was going', async () => {
    const state = await open(address, { user: BOB })
    await press('Later')
    expect(state.calls).toContain('POST /organization-invitations/later')
    expect(assign).toHaveBeenCalledWith('http://localhost/workspaces?a=1')
  })

  it('goes on after the last No', async () => {
    await open(address, { user: BOB, mine: two })
    all('invitation-row')[0].querySelectorAll('button')[1].click()
    await settled()
    expect(all('invitation-row')).toHaveLength(1)
    expect(assign).not.toHaveBeenCalled()
    await press('No, thanks')
    expect(assign).toHaveBeenCalledWith('http://localhost/workspaces?a=1')
  })

  it('joins from the list', async () => {
    await open(address, { user: BOB })
    await press('Join')
    expect(goToAccount).toHaveBeenCalledWith('7')
  })

  it.each(['https://evil.example/x', '//evil.example/x', '/\\evil.example', ''])('never goes on to another site (%s)', async (to) => {
    await open(`/organization-invitation?ask=1&redirect_url=${encodeURIComponent(to)}`, { user: BOB, mine: [] })
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('keeps the list where it cannot be read again', async () => {
    const state = await open(address, { user: BOB, mine: two })
    state.refuse['POST /organization-invitations/30/accept'] = [500, { message: 'internal server error' }]
    state.refuse['GET /organization-invitations'] = [500, { message: 'internal server error' }]
    all('invitation-row')[0].querySelector('button').click()
    await settled()
    expect(all('invitation-row')).toHaveLength(2)
  })

  it('goes on with Later even when that could not be saved', async () => {
    const state = await open(address, { user: BOB })
    state.refuse['POST /organization-invitations/later'] = [500, { message: 'internal server error' }]
    await press('Later')
    expect(assign).toHaveBeenCalledWith('http://localhost/workspaces?a=1')
  })

  it('says the invitation is gone when the only one went meanwhile', async () => {
    const state = await open(address, { user: BOB })
    state.refuse['POST /organization-invitations/30/accept'] = [404, { message: 'no such invitation' }]
    state.mine = []
    await press('Join')
    expect(title()).toBe('This invitation is no longer valid')
  })

  it('says why one could not be answered, and reads the list again', async () => {
    const state = await open(address, { user: BOB, mine: two })
    state.refuse['POST /organization-invitations/30/accept'] = [404, { message: 'no such invitation' }]
    state.mine = [two[1]]
    all('invitation-row')[0].querySelector('button').click()
    await settled()
    expect(said(one('invitation-problem'))).toBe('No such invitation.')
    expect(all('invitation-row')).toHaveLength(1)
  })
})

describe('from the menu', () => {
  it('lists the open invitations, and Not now goes back to the app', async () => {
    const state = await open('/organization-invitation?list=1', { user: BOB })
    await press('Not now')
    expect(state.calls).toEqual(['GET /organization-invitations'])
    expect(assign).toHaveBeenCalledWith('/')
  })
})

describe('after the provider', () => {
  it('goes straight to the account joined, and forgets the link', async () => {
    sessionStorage.setItem(KEY, TOKEN)
    sessionStorage.setItem(WENT, TOKEN)
    const state = await open('/organization-invitation?joined=7')
    expect(goToAccount).toHaveBeenCalledWith('7')
    expect(sessionStorage.getItem(KEY)).toBeNull()
    expect(state.calls).toEqual([])
  })

  it.each(['/organization-invitation?joined=7', '/organization-invitation?joined=7#made-up'])(
    'switches nobody who did not come from a link of this tab (%s)', async (address) => {
      await open(address, { user: BOB, mine: [] })
      expect(goToAccount).not.toHaveBeenCalled()
    })
})

describe('a link that was only looked at', () => {
  it('switches nobody, whatever the address says', async () => {
    sessionStorage.setItem(KEY, TOKEN)
    await open('/organization-invitation?joined=7', { user: BOB })
    expect(goToAccount).not.toHaveBeenCalled()
    expect(title()).toBe('Fay invites you to join Acme')
  })

  it('is one once a sign-in button was pressed for it', async () => {
    await open()
    await press('Continue with Google')
    expect(sessionStorage.getItem(WENT)).toBe(TOKEN)
  })
})

describe('a browser that keeps nothing', () => {
  it('still shows the invitation of the link', async () => {
    const refuse = () => { throw new Error('denied') }
    vi.stubGlobal('sessionStorage', { getItem: refuse, setItem: refuse, removeItem: refuse, clear: () => {} })
    await open()
    expect(title()).toBe('Fay invites you to join Acme')
    await press('Continue with Google')
    expect(assign).toHaveBeenCalled()
  })
})

describe('an answer to an invitation', () => {
  it('says the server’s own page made it, as a proxy that changes the Host needs', async () => {
    const state = server({ user: BOB })
    vi.stubGlobal('fetch', state.fetch)
    await acceptInvitation('30')
    await declineInvitation('30')
    await askLater()
    const answers = state.fetch.mock.calls.filter(([url]) => url.includes('/organization-invitations/'))
    expect(answers.map(([, init]) => init.headers['X-Requested-With'])).toEqual(['fetch', 'fetch', 'fetch'])
  })

  it('is refused in the server’s words', async () => {
    const state = server({ user: BOB })
    state.refuse['POST /organization-invitations/later'] = [403, { message: 'answer the invitation in AgentRQ itself', reason: 'anotherSite' }]
    vi.stubGlobal('fetch', state.fetch)
    await expect(askLater()).rejects.toMatchObject({ message: 'answer the invitation in AgentRQ itself', status: 403, reason: 'anotherSite' })
  })
})

