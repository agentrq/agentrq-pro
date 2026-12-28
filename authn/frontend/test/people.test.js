// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The people of an organization on the Settings page: who sees and changes what. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import { forgetUser } from '../../../agentrq/frontend/src/api'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { noteAccount } from '../../../agentrq/frontend/src/utils/closedAccount'
import addOn from '../index.js'
import { goToAccount } from '../account.js'
import { expiresIn, sentence } from '../words.js'

vi.mock('../account.js', async (load) => {
  const real = await load()
  return { goToAccount: vi.fn(real.goToAccount) }
})

const [tab] = addOn.accountSettingsTabs
const settled = async () => {
  for (let i = 0; i < 4; i++) await new Promise((r) => setTimeout(r, 0))
  await nextTick()
}

const person = (userId, name, role, joinedAt = '2027-01-03T12:00:00Z') => ({ userId, name, email: `${name.toLowerCase()}@example.com`, picture: '', role, joinedAt })
const FAY = person('7', 'Fay', 'admin')
const BOB = person('8', 'Bob', 'admin', '2027-02-10T12:00:00Z')
const CY = person('9', 'Cy', 'member', '2027-03-20T12:00:00Z')

const soon = () => new Date(Date.now() + 5 * 86400000).toISOString()

// The server, as the page reads and changes it. `refuse[method path]` answers
// that call with [status, error] instead.
function server({ as = FAY, people = [FAY, BOB, CY], inviting = true, seats = 0, invitations = [], link = '', machines = [], waiting = 0, paused = 0, left = [], unnamed = false, name, seatsUnknown = false, ordered = 0 } = {}) {
  const state = { people: [...people], invitations: [...invitations], refuse: {}, calls: [], name, unnamed }
  const organization = () => ({
    id: '70', name: state.name ?? (as === FAY ? 'Personal' : 'Fay'), plan: 'unknown', invitePeople: inviting,
    ...(state.unnamed ? { unnamed: true } : {}),
    people: state.people.length + state.invitations.length, invited: state.invitations.length, seats, members: state.people,
    ...(paused ? { pausedWork: paused, pausedWorkUrl: '/tasks/paused' } : {}),
    ...(seatsUnknown ? { seatsUnknown } : {}),
    ...(ordered ? { ordered } : {}),
    ...(seats || seatsUnknown || ordered ? { plansUrl: '/settings?tab=addon-stripe-billing' } : {}),
  })
  const res = (status, body) => ({ ok: status < 300, status, headers: new Headers(), json: async () => body })
  state.fetch = vi.fn(async (url, init) => {
    const method = init?.method ?? 'GET'
    const path = url.replace('/api/v1', '')
    if (path === '/auth/user') return res(200, { id: as.userId, ...(as === FAY ? {} : { accountId: FAY.userId }) })
    state.calls.push(`${method} ${path}${init?.body ? ` ${init.body}` : ''}`)
    const refusal = state.refuse[`${method} ${path}`]
    if (refusal) return res(refusal[0], { error: refusal[1] })
    if (path === '/organization' && method === 'PUT') {
      state.name = JSON.parse(init.body).name
      state.unnamed = false
      return res(204)
    }
    if (path === '/organization') return res(200, { organization: organization() })
    if (path === '/machines') return res(200, { machines })
    if (path === '/account/paused-work') return res(200, { leftUserIds: left })
    if (path.endsWith('/waiting')) return res(200, { waiting })
    if (path === '/organizations') return res(200, { accounts: [{ accountId: as.userId, name: 'Personal', role: 'admin' }, { accountId: '7', name: 'Fay', role: 'member' }] })
    if (path === '/organization-invitations') return res(200, { invitations: [{ id: '40', organizationName: 'Globex' }] })
    if (path === '/organization/invitations' && method === 'GET') return res(200, { invitations: state.invitations })
    if (path === '/organization/invitations') {
      const { email, role } = JSON.parse(init.body)
      const invitation = { id: '31', email, role, expiresAt: soon() }
      state.invitations.push(invitation)
      return res(201, { invitation, ...(link ? { link } : {}) })
    }
    if (path.endsWith('/send')) return res(200, { invitation: state.invitations[0], ...(link ? { link } : {}) })
    const [, , kind, id] = path.split('/')
    if (kind === 'invitations') state.invitations = state.invitations.filter((i) => i.id !== id)
    else if (method === 'DELETE') state.people = state.people.filter((p) => p.userId !== id)
    else state.people = state.people.map((p) => (p.userId === id ? { ...p, role: JSON.parse(init.body).role } : p))
    return res(204)
  })
  return state
}

let app, page
const toasts = () => useToasts().toasts.value.map((t) => t.message)
const all = (name) => [...document.body.querySelectorAll(`[data-test="${name}"]`)]
const one = (name) => all(name)[0]
const text = (name) => all(name).map((e) => e.textContent.replace(/\s+/g, ' ').trim())
const rowOf = (name) => all('organization-member').find((row) => row.textContent.includes(name))
const within = (el, name) => el.querySelector(`[data-test="${name}"]`)
const click = async (el) => {
  el.focus()
  el.click()
  await settled()
}
const choose = async (select, value) => {
  select.value = value
  select.dispatchEvent(new Event('change'))
  await settled()
}
const dialog = () => document.body.querySelector('[role="dialog"]')
const dialogButton = (label) => [...dialog().querySelectorAll('button')].find((b) => b.textContent.trim() === label)

async function open(options) {
  const state = options?.state ?? server(options)
  vi.stubGlobal('fetch', state.fetch)
  page = document.createElement('div')
  document.body.append(page)
  app = createApp(tab.component)
  app.component('router-link', { props: ['to'], setup: (props, { slots, attrs }) => () => h('a', { ...attrs, href: props.to }, slots.default?.()) })
  app.mount(page)
  await settled()
  return state
}

async function invite(email, role = 'member') {
  const field = one('invite-email')
  field.value = email
  field.dispatchEvent(new Event('input'))
  await choose(one('invite-role'), role)
  one('invite-form').dispatchEvent(new Event('submit', { cancelable: true }))
  await settled()
}

beforeEach(() => {
  useToasts().toasts.value = []
})
afterEach(() => {
  app?.unmount()
  page?.remove()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  forgetUser()
  noteAccount(null)
})

describe('what an admin sees', () => {
  const invitations = [{ id: '30', email: 'ada@example.com', role: 'member', expiresAt: soon() }]

  it('lists the people with since when they are in, and the open invitations', async () => {
    await open({ invitations })
    expect(text('organization-member')[1]).toContain('Bob')
    expect(text('member-since')).toEqual(['Since Jan 3, 2027', 'Since Feb 10, 2027', 'Since Mar 20, 2027'])
    expect(text('invitation')).toEqual(['ada@example.comMember · expires in 5 daysSend againTake back'])
    expect(one('invite-form')).toBeDefined()
    expect(one('organization-places')).toBeUndefined()
  })

  it('says nothing of since when to whom a server from before it answers', async () => {
    await open({ people: [FAY, { ...BOB, joinedAt: undefined }] })
    expect(text('member-since')).toEqual(['Since Jan 3, 2027', ''])
    expect(page.textContent).not.toContain('Invalid Date')
  })

  it('offers the founder nothing on their own row, and says why', async () => {
    await open()
    expect(within(rowOf('Fay'), 'member-role')).toBeNull()
    expect(within(rowOf('Fay'), 'member-leave')).toBeNull()
    expect(within(rowOf('Fay'), 'member-remove')).toBeNull()
    expect(within(rowOf('Bob'), 'member-role').value).toBe('admin')
    expect(within(rowOf('Cy'), 'member-remove')).not.toBeNull()
    expect(text('organization-founder')).toEqual(['This account is yours, so you stay its admin and cannot leave it or be removed.'])
  })

  it('says whose account it is to an admin who is not the founder, who can leave', async () => {
    await open({ as: BOB })
    expect(within(rowOf('Bob'), 'member-leave')).not.toBeNull()
    expect(within(rowOf('Fay'), 'member-remove')).toBeNull()
    expect(text('organization-founder')).toEqual(['The account is Fay’s, who stays its admin and cannot leave it or be removed.'])
  })

  it('says before an invitation what who is invited can reach', async () => {
    await open()
    const reach = () => one('invite-reach').textContent.replace(/\s+/g, ' ').trim()
    expect(reach()).toBe('People you invite can give work to your agents and open their terminals. They can reach what your agents can reach on your machines.')
    // Read out with the field, before anything is sent.
    expect(one('invite-email').getAttribute('aria-describedby')).toBe(one('invite-reach').id)
    app.unmount()
    page.remove()
    forgetUser()

    await open({ as: BOB })
    expect(reach()).toBe('People you invite can give work to Fay’s agents and open their terminals. They can reach what those agents can reach on Fay’s machines.')
  })

  it('counts the seats where there is a limit', async () => {
    await open({ seats: 5, invitations })
    expect(text('organization-places')).toEqual(['4 of 5 seats taken'])
    expect(one('invite-form')).toBeDefined()
  })

  it('says that nobody new can join while the seats are not known, and where that is seen to', async () => {
    await open({ seats: 2, seatsUnknown: true, invitations })
    expect(text('organization-seats-unknown')).toEqual(['How many seats there are is not known right now, so nobody new can join. Whoever is in stays.Billing'])
    expect(one('organization-look').getAttribute('href')).toContain('addon-stripe-billing')
    expect([one('invite-form'), one('organization-full'), one('organization-places')]).toEqual([undefined, undefined, undefined])
  })

  it('says that an order which is not paid yet has people wait, and still invites', async () => {
    await open({ ordered: 3, invitations })
    expect(text('organization-ordered')).toEqual(['An order for 3 seats is open on Stripe’s page. Until it is paid or runs out, no more than 3 people can be in.Billing'])
    expect(one('organization-order').getAttribute('href')).toContain('addon-stripe-billing')
    expect(one('invite-form')).toBeDefined()
  })

  it('counts apart where a plan has fewer seats than are in already', async () => {
    await open({ seats: 2 })
    expect(text('organization-places')).toEqual(['3 in or invited, 2 seats'])
    expect(text('organization-full')).toEqual(['There are more people than seats.Add seats'])
  })

  it.each([
    [1, '1 person is invited, and no seat is free: they can’t join yet. 1 more seat is needed.Add seats', 3],
    [2, '2 people are invited, and no seat is free: they can’t join yet. 3 more seats are needed.Add seats', 2],
    [4, '4 people are invited, and 3 seats are free: the first 3 to say yes can join. 1 more seat is needed for everybody.Add seats', 3],
  ])('says who is waiting for a seat, case %#', async (n, says, seats) => {
    // Three are in; with 4 invited and 6 seats the first three to say yes get in.
    const open4 = Array.from({ length: n }, (_, i) => ({ ...invitations[0], id: `4${i}`, email: `p${i}@example.com` }))
    await open({ seats: n === 4 ? 6 : seats, invitations: open4 })
    expect(text('organization-full')).toEqual([says])
    expect(one('organization-add-places').getAttribute('href')).toBe('/settings?tab=addon-stripe-billing')
  })

  it('counts apart for a single seat too', async () => {
    await open({ seats: 1 })
    expect(text('organization-places')).toEqual(['3 in or invited, 1 seat'])
  })

  it('says why nobody more can be invited when every seat is taken, and leads to where there are more', async () => {
    await open({ seats: 3 })
    expect(one('invite-form')).toBeUndefined()
    expect(text('organization-full')).toEqual(['All 3 seats are taken.Add seats'])
    expect(one('organization-add-places').getAttribute('href')).toBe('/settings?tab=addon-stripe-billing')
  })
})

describe('without a plan', () => {
  const NO_PLAN = { message: 'It needs a plan.', pages: ['/billing'] }

  it('leads to the plans instead of inviting, and lists who is invited to take back', async () => {
    noteAccount(NO_PLAN)
    const state = await open({ invitations: [{ id: '30', email: 'ada@example.com', role: 'member', expiresAt: soon() }] })
    expect(state.calls).toEqual(['GET /organization', 'GET /organization/invitations', 'GET /account/paused-work'])
    // Sending is refused without a plan, taking back is not.
    expect(text('invitation')).toEqual(['ada@example.comMember · expires in 5 daysTake back'])
    expect([one('invite-form'), one('organization-problem')]).toEqual([undefined, undefined])
    expect(text('organization-no-plan')).toEqual(['You need a running plan to invite people.Billing'])
    expect(one('organization-choose-plan').getAttribute('href')).toBe('/billing')
    expect(all('organization-member')).toHaveLength(3)
  })

  it('says it too where the plan went while the page was open', async () => {
    const state = server()
    const answer = state.fetch
    state.fetch = vi.fn(async (url, init) => {
      if (!url.endsWith('/organization/invitations')) return answer(url, init)
      noteAccount(NO_PLAN)
      return { ok: false, status: 403, headers: new Headers(), json: async () => ({ error: { message: 'It needs a plan.' } }) }
    })
    await open({ state })
    expect(one('organization-problem')).toBeUndefined()
    expect(text('organization-no-plan')).toHaveLength(1)
  })

  it('reads everything again once there is a plan, and once it is gone', async () => {
    noteAccount(NO_PLAN)
    const state = await open({ invitations: [{ id: '30', email: 'ada@example.com', role: 'member', expiresAt: soon() }] })
    expect([all('invitation-send').length, one('invite-form')]).toEqual([0, undefined])
    noteAccount(null)
    await settled()
    expect([all('invitation-send').length, !!one('invite-form')]).toEqual([1, true])
    noteAccount(NO_PLAN)
    await settled()
    expect([all('invitation').length, all('invitation-send').length, one('invite-form')]).toEqual([1, 0, undefined])
    state.refuse['GET /organization'] = [500, { message: 'away' }]
    noteAccount(null)
    await settled()
    expect(text('organization-problem')).toEqual(['The open invitations could not be loaded.'])
  })

  it('says nothing of it to a member, who can choose none', async () => {
    noteAccount(NO_PLAN)
    await open({ as: CY })
    expect(one('organization-no-plan')).toBeUndefined()
  })
})

describe('seats that invitations hold', () => {
  it('are taken too', async () => {
    await open({ people: [FAY], seats: 3, invitations: [{ id: '30', email: 'ada@example.com', role: 'member', expiresAt: soon() }, { id: '31', email: 'eve@example.com', role: 'member', expiresAt: soon() }] })
    expect(text('organization-places')).toEqual(['3 of 3 seats taken'])
    expect(text('organization-full')).toEqual(['All 3 seats are taken, open invitations included.Add seats'])
  })
})

describe('a seat of one', () => {
  it('is written as one', async () => {
    await open({ people: [FAY], seats: 1 })
    expect(text('organization-places')).toEqual(['1 of 1 seat taken'])
    expect(text('organization-full')).toEqual(['The only seat is taken.Add seats'])
  })
})

describe('what a member sees', () => {
  it('reads the list and can leave, and nothing else', async () => {
    const state = await open({ as: CY, seats: 9 })
    expect(state.calls).toEqual(['GET /organization'])
    expect(one('invite-form')).toBeUndefined()
    expect(all('member-role')).toHaveLength(0)
    expect(all('member-remove')).toHaveLength(0)
    expect(all('member-leave')).toHaveLength(1)
    expect(text('organization-places')).toEqual(['3 of 9 seats taken'])
    expect(page.querySelectorAll('[data-test="organization-role"]')).toHaveLength(3)
  })

  it('says whom to ask when no seat is free', async () => {
    await open({ as: CY, seats: 3 })
    expect(text('organization-full')).toEqual(['All 3 seats are taken. To add more, ask an admin: Fay, Bob.'])
    expect(one('organization-add-places')).toBeUndefined()
  })
})

describe('inviting', () => {
  it('posts the address with the role, and shows them invited', async () => {
    const state = await open()
    await invite('ada@example.com', 'admin')
    expect(state.calls).toContain('POST /organization/invitations {"email":"ada@example.com","role":"admin"}')
    expect(text('invitation')[0]).toContain('ada@example.comAdmin')
    expect(one('invite-email').value).toBe('')
    expect(toasts()).toEqual(['ada@example.com is invited'])
    expect(one('invite-link')).toBeUndefined()
  })

  it('shows the link to share where the server sent no email, until it is closed', async () => {
    await open({ link: 'https://example.com/organization-invitation#abc' })
    await invite('ada@example.com')
    expect(one('invite-link').value).toBe('https://example.com/organization-invitation#abc')
    expect(text('invite-link-text')).toEqual(['No email was sent. Share this link with ada@example.com. It works once, for that address.'])
    expect(toasts()).toEqual([])
    await click(one('invite-link-done'))
    expect(one('invite-link')).toBeUndefined()
  })

  it('says by the field why an address is refused, and keeps it', async () => {
    const state = await open()
    state.refuse['POST /organization/invitations'] = [409, { message: 'this address is invited already', reason: 'alreadyInvited' }]
    await invite('ada@example.com')
    expect(text('invite-error')).toEqual(['This address is invited already.'])
    expect(one('invite-email').value).toBe('ada@example.com')
    // Another address is not the one refused.
    one('invite-email').value = 'al@example.com'
    one('invite-email').dispatchEvent(new Event('input'))
    await nextTick()
    expect(one('invite-error')).toBeUndefined()
    delete state.refuse['POST /organization/invitations']
    await invite('ada@example.com')
    expect(one('invite-error')).toBeUndefined()
  })

  it('shows the seats taken when the last one went meanwhile', async () => {
    const state = await open({ seats: 4 })
    state.refuse['POST /organization/invitations'] = [403, { message: 'every seat of the organization is taken or invited', reason: 'noSeat' }]
    state.people.push(person('10', 'Di', 'member'))
    await invite('ada@example.com')
    expect(text('organization-full')).toEqual(['All 4 seats are taken.Add seats'])
  })
})

describe('open invitations', () => {
  const invitations = [{ id: '30', email: 'ada@example.com', role: 'member', expiresAt: soon() }]

  it('sends one again', async () => {
    const state = await open({ invitations })
    await click(one('invitation-send'))
    expect(state.calls).toContain('POST /organization/invitations/30/send')
    expect(toasts()).toEqual(['Sent again to ada@example.com'])
  })

  it('shows the new link where no email was sent', async () => {
    await open({ invitations, link: 'https://example.com/organization-invitation#new' })
    await click(one('invitation-send'))
    expect(one('invite-link').value).toBe('https://example.com/organization-invitation#new')
    expect(text('invite-link-text')[0]).toContain('Share this link with ada@example.com')
  })

  it('takes the link to share away with the invitation it was for', async () => {
    await open({ link: 'https://example.com/organization-invitation#abc' })
    await invite('ada@example.com')
    await click(one('invitation-take-back'))
    expect(one('invite-link')).toBeUndefined()
  })

  it('keeps the link while another invitation is taken back', async () => {
    await open({ invitations, link: 'https://example.com/organization-invitation#abc' })
    await invite('di@example.com')
    await click(all('invitation-take-back')[0])
    expect(one('invite-link')).toBeDefined()
  })

  it('takes one back, which frees its seat', async () => {
    const state = await open({ invitations, seats: 4 })
    await click(one('invitation-take-back'))
    expect(state.calls).toContain('DELETE /organization/invitations/30')
    expect(one('invitation')).toBeUndefined()
    expect(text('organization-places')).toEqual(['3 of 4 seats taken'])
  })

  it('says why one could not be sent or taken back, and reads them again', async () => {
    const state = await open({ invitations })
    state.refuse['POST /organization/invitations/30/send'] = [429, { message: 'sent a moment ago', reason: 'sentRecently' }]
    await click(one('invitation-send'))
    expect(text('organization-problem')).toEqual(['Not sent to ada@example.com. Sent a moment ago.'])
    state.refuse['DELETE /organization/invitations/30'] = [404, { message: 'no such invitation' }]
    state.invitations = []
    await click(one('invitation-take-back'))
    expect(text('organization-problem')).toEqual(['No such invitation.'])
    expect(one('invitation')).toBeUndefined()
  })

  it('says when they could not be read, with the people still shown', async () => {
    const state = server()
    state.refuse['GET /organization/invitations'] = [500, { message: 'internal server error' }]
    vi.stubGlobal('fetch', state.fetch)
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(tab.component)
    app.mount(page)
    await settled()
    expect(text('organization-problem')).toEqual(['The open invitations could not be loaded.'])
    expect(all('organization-member')).toHaveLength(3)
  })
})

describe('roles', () => {
  it('changes another one at once', async () => {
    const state = await open()
    await choose(within(rowOf('Cy'), 'member-role'), 'admin')
    expect(state.calls).toContain('PUT /organization/members/9 {"role":"admin"}')
    expect(within(rowOf('Cy'), 'member-role').value).toBe('admin')
  })

  it('puts the old one back when the change is refused', async () => {
    const state = await open()
    state.refuse['PUT /organization/members/9'] = [403, { message: 'only an admin of the organization can do this', reason: 'notAdmin' }]
    await choose(within(rowOf('Cy'), 'member-role'), 'admin')
    expect(within(rowOf('Cy'), 'member-role').value).toBe('member')
    expect(text('organization-problem')).toEqual(['Only an admin of the organization can do this.'])
  })

  it('asks before making oneself a member, who then manages nobody', async () => {
    const state = await open({ as: BOB })
    const own = within(rowOf('Bob'), 'member-role')
    own.focus()
    await choose(own, 'member')
    expect(dialog().textContent).toContain('You will no longer invite, remove or change anybody.')
    expect(dialog().querySelector('[data-test="question-icon"]')).not.toBeNull()
    await click(dialogButton('Cancel'))
    expect(own.value).toBe('admin')
    expect(state.calls.some((c) => c.startsWith('PUT'))).toBe(false)

    await choose(own, 'member')
    await click(dialogButton('Become a member'))
    expect(state.calls).toContain('PUT /organization/members/8 {"role":"member"}')
    expect(one('invite-form')).toBeUndefined()
  })
})

describe('removing and leaving', () => {

  it('asks first, says what happens, and gives the keyboard back', async () => {
    const state = await open()
    const remove = within(rowOf('Cy'), 'member-remove')
    expect(remove.getAttribute('aria-label')).toBe('Remove Cy')
    await click(remove)
    expect(dialog().textContent).toContain('Remove Cy?')
    expect(dialog().textContent).toContain('Their access ends within seconds. What they made here stays, and public links they created keep working.')
    expect(document.activeElement).toBe(dialogButton('Cancel'))
    await click(dialogButton('Cancel'))
    expect(dialog()).toBeNull()
    expect(document.activeElement).toBe(remove)
    expect(state.calls.some((c) => c.startsWith('DELETE'))).toBe(false)

    await click(remove)
    await click(dialogButton('Remove'))
    expect(state.calls).toContain('DELETE /organization/members/9')
    expect(rowOf('Cy')).toBeUndefined()
    // The button went with its row: the keyboard goes on from the list.
    expect(document.activeElement).toBe(one('organization-people'))
  })

  const KEYS = 'They could reach your machines through the agents: change the passwords and keys stored there.'

  it('says to change what is stored on machines, where there are any', async () => {
    await open({ machines: [{ id: 'm1' }] })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(dialog().textContent).toContain(KEYS)
    expect(dialog().querySelector('[data-test="question-icon"]')).toBeNull()
    expect(document.activeElement).toBe(dialogButton('Cancel'))
  })

  it('names whose machines to an admin who is not the founder', async () => {
    await open({ as: BOB, machines: [{ id: 'm1' }] })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(dialog().textContent).toContain('They could reach Fay’s machines through the agents: change the passwords and keys stored there.')
  })

  it('says nothing of machines where there are none, or when leaving', async () => {
    await open()
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(dialog().textContent).not.toContain('terminal')
    app.unmount()
    page.remove()
    forgetUser()

    const state = await open({ as: CY, machines: [{ id: 'm1' }] })
    await click(one('member-leave'))
    expect(dialog().textContent).not.toContain('terminal')
    expect(state.calls).not.toContain('GET /machines')
  })

  // Which of their machines are renewed by themselves, and which wait.
  // As the server gives it, to the nanosecond: it goes back as it came.
  const since = (id) => `2026-01-02T03:04:05.123456789+02:00#${id}`
  const machine = (id, name, more = {}) => ({ id, name, online: true, connectedSince: since(id), ...more })
  const renews = (...ids) => JSON.stringify({ renewMachines: ids.map((id) => ({ id, connectedSince: since(id) })) })
  const MACHINES = [
    machine('m1', 'build-server'),
    machine('m2', '', { hostname: 'fay-laptop' }),
    machine('m3', 'old-mac', { online: false, willNeedConfirmation: true }),
  ]
  // As read, however it is wrapped.
  const said = (el) => el.textContent.replace(/\s+/g, ' ')
  const choices = () => [...dialog().querySelectorAll('input[type="checkbox"]')]
  const removed = (state) => state.calls.find((c) => c.startsWith('DELETE /organization/members/'))

  it('names the machines that renew themselves, each to be asked about, and those that wait', async () => {
    const state = await open({ machines: MACHINES })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('These machines get a new login by themselves. If you know one of them is switched off, tick Ask first: somebody may be using its login.')
    expect(choices().map((box) => [box.getAttribute('aria-label'), box.checked])).toEqual([['Ask first: build-server', false], ['Ask first: fay-laptop', false]])
    expect(said(dialog())).toContain('old-mac gets its own when you confirm it on its page under Machines.')
    await click(dialogButton('Remove'))
    // Only what was shown as connected renews: not m3, nor one that was not here.
    expect(removed(state)).toBe(`DELETE /organization/members/${CY.userId} ${renews('m1', 'm2')}`)
  })

  it('leaves out the machines ticked, and starts with none ticked each time', async () => {
    const state = await open({ machines: MACHINES })
    await click(within(rowOf('Cy'), 'member-remove'))
    await click(choices()[1])
    await click(dialogButton('Cancel'))
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(choices().map((box) => box.checked)).toEqual([false, false])
    await click(choices()[0])
    await click(dialogButton('Remove'))
    expect(removed(state)).toBe(`DELETE /organization/members/${CY.userId} ${renews('m2')}`)
  })

  it('names who confirms to an admin who is not the founder, and counts what does not fit', async () => {
    const waiting = ['a', 'b', 'c', 'd', 'e'].map((n) => machine(n, n, { online: false, willNeedConfirmation: true }))
    await open({ as: BOB, machines: waiting })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('a, b, c and 2 more get a new login when Fay confirms them on their page under Machines.')
    expect(choices()).toEqual([])
    expect(said(dialog())).not.toContain('Ask first')
  })

  it('names two that wait, and who confirms them for an admin', async () => {
    await open({ as: BOB, machines: [machine('m1', 'build-server'), machine('m2', 'ci-box'), machine('x', 'x', { willNeedConfirmation: true }), machine('y', 'y', { willNeedConfirmation: true })] })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('x and y get theirs when Fay confirms them on their page under Machines.')
  })

  it('speaks of one machine as one', async () => {
    const state = await open({ machines: [machine('m1', 'build-server')] })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('This machine gets a new login by itself. If you know it is switched off, tick Ask first: somebody may be using its login.')
    await click(dialogButton('Remove'))
    expect(removed(state)).toBe(`DELETE /organization/members/${CY.userId} ${renews('m1')}`)
    app.unmount()
    page.remove()
    forgetUser()

    // Alone, it has no other login to be compared with.
    await open({ machines: [machine('x', 'x', { willNeedConfirmation: true })] })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('x gets a new login when you confirm it on its page under Machines.')
  })

  it('says how much of theirs is paused, and nothing where there is none', async () => {
    const state = await open({ waiting: 3 })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(state.calls).toContain(`GET /organization/members/${CY.userId}/waiting`)
    expect(said(dialog())).toContain(' 3 schedules and waiting tasks of theirs are paused until an admin starts them again.')
    app.unmount()
    page.remove()
    forgetUser()

    // After the machines, where there are some.
    await open({ waiting: 2, machines: MACHINES })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(one('removal-paused').textContent).toBe('2 schedules and waiting tasks of theirs are paused until an admin starts them again.')
    expect(said(dialog()).match(/are paused/g)).toHaveLength(1)
    expect(one('removal-paused').previousElementSibling.textContent).toContain('old-mac')
    app.unmount()
    page.remove()
    forgetUser()

    await open({ waiting: 1, as: CY })
    await click(one('member-leave'))
    expect(said(dialog())).toContain(' One schedule or waiting task of yours is paused until an admin starts it again.')
    app.unmount()
    page.remove()
    forgetUser()

    await open()
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).not.toContain('paused')
  })

  it('says it may pause some where they cannot be counted', async () => {
    const state = await open()
    state.refuse[`GET /organization/members/${CY.userId}/waiting`] = [500, { message: 'internal server error' }]
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('Any schedules and waiting tasks of theirs are paused until an admin starts them again.')
  })

  it('leads to what is paused, and says nothing where nothing is', async () => {
    await open({ paused: 4 })
    expect(text('organization-paused')).toEqual(['4 schedules, tasks and triggers of people who left are paused. See and start them'])
    expect(one('organization-paused-link').getAttribute('href')).toBe('/tasks/paused')
    app.unmount()
    page.remove()
    forgetUser()

    await open({ paused: 1 })
    expect(text('organization-paused')).toEqual(['One schedule, task or trigger of somebody who left is paused. See and start it'])
    app.unmount()
    page.remove()
    forgetUser()

    await open()
    expect(all('organization-paused')).toEqual([])
  })

  it('tells two machines of one name apart', async () => {
    await open({ machines: [
      machine('m1', 'build', { hostname: 'east' }),
      machine('m2', 'build', { hostname: 'west' }),
      machine('00000000abc', 'ci', { hostname: 'ci' }),
      machine('00000000xyz', 'ci', { hostname: 'ci' }),
      machine('m5', 'only', { hostname: 'only-host' }),
    ] })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(choices().map((box) => box.getAttribute('aria-label'))).toEqual(['Ask first: build · east', 'Ask first: build · west', 'Ask first: ci · 0abc', 'Ask first: ci · 0xyz', 'Ask first: only'])
    expect(said(dialog())).toContain('build · east')
  })

  it('says what is ticked will wait, and stops promising it a new login', async () => {
    await open({ as: BOB, machines: [machine('m1', 'build'), machine('m2', 'ci'), machine('m3', 'old', { willNeedConfirmation: true })] })
    await click(within(rowOf('Cy'), 'member-remove'))
    await click(choices()[0])
    expect(said(dialog())).toContain('Machines not ticked get a new login by themselves. If you know one of them is switched off, tick Ask first: somebody may be using its login.')
    expect(said(dialog())).toContain('old and build get theirs when Fay confirms them on their page under Machines.')
    await click(choices()[1])
    expect(said(dialog())).not.toContain('by themselves')
    expect(said(dialog())).toContain('old, build and ci get a new login when Fay confirms them on their page under Machines.')
  })

  it('tells who confirms the only machine once it is ticked', async () => {
    await open({ as: BOB, machines: [machine('m1', 'build')] })
    await click(within(rowOf('Cy'), 'member-remove'))
    await click(choices()[0])
    expect(said(dialog())).not.toContain('by itself')
    expect(said(dialog())).toContain('build gets a new login when Fay confirms it on its page under Machines.')
    await click(choices()[0])
    expect(said(dialog())).toContain('This machine gets a new login by itself.')
    await click(choices()[0])
  })

  it('says which machines need an update before they can renew', async () => {
    const old = (n) => machine(n, n, { willNeedConfirmation: true, needsUpdate: true })
    const state = await open({ machines: [old('old-mac')] })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('old-mac gets a new login when you confirm it on its page under Machines. old-mac needs an agentrqd update first.')
    expect(choices()).toEqual([])
    await click(dialogButton('Remove'))
    expect(removed(state)).toBe(`DELETE /organization/members/${CY.userId}`)
    app.unmount()
    page.remove()
    forgetUser()

    await open({ machines: [machine('m1', 'ci'), old('a'), old('b')] })
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('a and b need an agentrqd update first.')
  })

  it('leads an admin to what somebody who left can reach, with nothing paused', async () => {
    const link = () => one('organization-left-link')?.getAttribute('href')
    await open({ left: [CY.userId] })
    expect(link()).toBe('/tasks/paused')
    app.unmount()
    page.remove()
    forgetUser()

    // The paused sentence leads there already.
    await open({ left: [CY.userId], paused: 2 })
    expect(all('organization-left')).toEqual([])
    app.unmount()
    page.remove()
    forgetUser()

    const state = server()
    state.refuse['GET /account/paused-work'] = [503, { message: 'away' }]
    await open({ state })
    expect(all('organization-left')).toEqual([])
  })

  it('asks nobody but an admin who left', async () => {
    const state = await open({ as: CY, left: [BOB.userId] })
    expect(all('organization-left')).toEqual([])
    expect(state.calls.filter((c) => c.includes('paused-work'))).toEqual([])
  })

  it('says it too where the machines cannot be read', async () => {
    const state = await open()
    state.refuse['GET /machines'] = [500, { message: 'internal server error' }]
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(dialog().textContent).toContain(KEYS)
    expect(said(dialog())).toContain('The machines could not be listed here, so each one waits until you confirm it on its page under Machines. To let them renew by themselves, press Cancel and try again.')
    // None was shown, so none renews by itself.
    await click(dialogButton('Remove'))
    expect(removed(state)).toBe(`DELETE /organization/members/${CY.userId}`)
  })

  it('names who confirms in an unread list to an admin who is not the founder', async () => {
    const state = await open({ as: BOB })
    state.refuse['GET /machines'] = [500, { message: 'internal server error' }]
    await click(within(rowOf('Cy'), 'member-remove'))
    expect(said(dialog())).toContain('so each one waits until Fay confirms it on its page under Machines.')
  })

  it('leaves for one’s own account', async () => {
    const assign = vi.fn()
    goToAccount.mockImplementationOnce(async () => assign('/'))
    const state = await open({ as: CY })
    await click(one('member-leave'))
    expect(dialog().textContent).toContain('Leave this organization?')
    expect(dialog().querySelector('[data-test="question-icon"]')).not.toBeNull()
    expect(dialog().textContent).toContain('Your access ends within seconds. What you made here stays, and public links you created keep working.')
    await click(dialogButton('Leave'))
    expect(state.calls).toContain('DELETE /organization/members/9')
    expect(assign).toHaveBeenCalled()
    // What was left is not read again: that would only be refused.
    expect(state.calls.filter((c) => c === 'GET /organization')).toHaveLength(1)
  })

  it('stays, and says why, when leaving is refused', async () => {
    const state = await open({ as: CY })
    state.refuse['DELETE /organization/members/9'] = [500, { message: 'internal server error' }]
    await click(one('member-leave'))
    await click(dialogButton('Leave'))
    expect(goToAccount).not.toHaveBeenCalled()
    expect(text('organization-problem')).toEqual(['Internal server error.'])
  })

  it('closes on Escape without doing anything', async () => {
    const state = await open()
    await click(within(rowOf('Cy'), 'member-remove'))
    dialog().querySelector('[data-test="modal-close"]').click()
    await settled()
    expect(dialog()).toBeNull()
    expect(state.calls.some((c) => c.startsWith('DELETE'))).toBe(false)
  })
})

describe('a change that could not be read back', () => {
  it('keeps what is shown and says so', async () => {
    const state = await open()
    state.refuse['GET /organization'] = [500, { message: 'internal server error' }]
    await choose(within(rowOf('Cy'), 'member-role'), 'admin')
    expect(all('organization-member')).toHaveLength(3)
    expect(text('organization-problem')).toEqual(['The page could not be refreshed. Reload it to see the latest.'])
  })
})

describe('with inviting off', () => {
  it('shows nothing of it while the person is alone', async () => {
    const state = await open({ people: [FAY], inviting: false })
    expect(state.calls).toEqual(['GET /organization', 'GET /account/paused-work'])
    expect(page.querySelectorAll('button, a, select, input:not([readonly])')).toHaveLength(0)
    expect(page.textContent).not.toMatch(/invite|since|seat/i)
  })

  it('still removes who is in, lists no invitations and counts nothing', async () => {
    const state = await open({ inviting: false, seats: 3, invitations: [{ id: '30', email: 'ada@example.com', role: 'member', expiresAt: soon() }] })
    expect(one('invite-form')).toBeUndefined()
    expect(one('organization-places')).toBeUndefined()
    expect(one('organization-full')).toBeUndefined()
    expect(one('invitation')).toBeUndefined()
    expect(state.calls).not.toContain('GET /organization/invitations')
    await click(within(rowOf('Cy'), 'member-remove'))
    await click(dialogButton('Remove'))
    expect(state.calls).toContain('DELETE /organization/members/9')
  })
})

describe('the accounts for the profile menu', () => {
  it('lists each with the person’s part in it', async () => {
    const state = server({ as: CY })
    vi.stubGlobal('fetch', state.fetch)
    expect(await addOn.accounts()).toEqual([
      { id: '9', name: 'Personal', note: 'Admin' },
      { id: '7', name: 'Fay', note: 'Member' },
      { id: 'invitation-40', name: 'Globex', note: 'Invited', to: '/organization-invitation?list=1' },
    ])
  })

  it('lists the accounts alone where invitations cannot be read', async () => {
    const state = server({ as: CY })
    state.refuse['GET /organization-invitations'] = [404, { message: 'not found' }]
    vi.stubGlobal('fetch', state.fetch)
    expect((await addOn.accounts()).map((a) => a.id)).toEqual(['9', '7'])
  })

  it('fails when they cannot be read, so that the menu says so', async () => {
    const state = server()
    state.refuse['GET /organizations'] = [500, { message: 'internal server error' }]
    vi.stubGlobal('fetch', state.fetch)
    await expect(addOn.accounts()).rejects.toThrow('internal server error')
  })
})

describe('going to an account', () => {
  const location = () => ({ assign: vi.fn() })

  it('uses the app’s switch', async () => {
    const at = location()
    const switchAccount = vi.fn(async () => {})
    await goToAccount('', { switchers: { x: async () => ({ switchAccount }) }, location: at })
    expect(switchAccount).toHaveBeenCalledWith('')
    expect(at.assign).not.toHaveBeenCalled()
  })

  it('goes by what this page has, when told nothing', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { assign })
    await goToAccount('')
    // The AgentRQ these pages are built with here has no switch to use.
    expect(assign).toHaveBeenCalledWith('/')
  })

  it('loads the app at the path it is served under', async () => {
    window.__AGENTRQ_BASE_PATH__ = '/rq/'
    const at = location()
    await goToAccount('', { switchers: {}, location: at })
    delete window.__AGENTRQ_BASE_PATH__
    expect(at.assign).toHaveBeenCalledWith('/rq/')
  })

  it('loads the app again where the switch fails or there is none', async () => {
    for (const switchers of [{ x: async () => ({ switchAccount: async () => { throw new Error('away') } }) }, {}]) {
      const at = location()
      await goToAccount('', { switchers, location: at })
      expect(at.assign).toHaveBeenCalledWith('/')
    }
  })
})

describe('how long an invitation counts', () => {
  it('is said in days, or within a day', () => {
    const now = Date.parse('2027-01-01T00:00:00Z')
    expect(expiresIn('2027-01-08T00:00:00Z', now)).toBe('expires in 7 days')
    expect(expiresIn('2027-01-01T20:00:00Z', now)).toBe('expires within a day')
  })
})

describe('a refusal as a sentence', () => {
  it('gets a capital, and a period where it ends with none', () => {
    expect(sentence('wait a minute')).toBe('Wait a minute.')
    expect(sentence('Who are you?')).toBe('Who are you?')
  })
})

describe('what happens meanwhile', () => {
  const held = () => {
    let go
    const promise = new Promise((resolve) => { go = resolve })
    return { promise, go }
  }
  // Holds back the server's answer to `key` until released.
  const hold = (state, key) => {
    const gate = held()
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => {
      if (`${init?.method ?? 'GET'} ${url.replace('/api/v1', '')}` === key) await gate.promise
      return served(url, init)
    })
    return gate
  }

  it('drops the link with its invitation, however the address was typed', async () => {
    const state = await open({ link: 'https://example.com/organization-invitation#abc' })
    const served = state.fetch.getMockImplementation()
    // The server keeps an address in small letters.
    state.fetch.mockImplementation((url, init) => served(url, init?.body ? { ...init, body: init.body.toLowerCase() } : init))
    await invite('Ada@Example.com')
    expect(one('invite-link')).toBeDefined()
    await click(one('invitation-take-back'))
    expect(one('invite-link')).toBeUndefined()
  })

  it('keeps the question asked last, though an earlier one is still being read', async () => {
    const state = await open({ as: BOB })
    const gate = hold(state, 'GET /machines')
    within(rowOf('Cy'), 'member-remove').click()
    await choose(within(rowOf('Bob'), 'member-role'), 'member')
    expect(dialog().textContent).toContain('Stop being an admin?')
    gate.go()
    await settled()
    expect(dialog().textContent).toContain('Stop being an admin?')
  })

  it('still says nobody was invited where the form went with the right to', async () => {
    const state = await open({ as: BOB })
    state.refuse['POST /organization/invitations'] = [403, { message: 'only an admin of the organization can do this', reason: 'notAdmin' }]
    state.people = state.people.map((p) => (p.userId === BOB.userId ? { ...p, role: 'member' } : p))
    await invite('new@example.com')
    expect(one('invite-form')).toBeUndefined()
    expect(text('organization-problem')).toEqual(['Not invited: new@example.com. Only an admin of the organization can do this.'])
  })

  it('shows the role there is now after a change that failed', async () => {
    const state = await open()
    state.refuse['PUT /organization/members/9'] = [500, { message: 'internal server error' }]
    // Somebody else has made Cy an admin since the list was read.
    state.people = state.people.map((p) => (p.userId === CY.userId ? { ...p, role: 'admin' } : p))
    await choose(within(rowOf('Cy'), 'member-role'), 'admin')
    expect(within(rowOf('Cy'), 'member-role').value).toBe('admin')
  })

  it('copes with a failed change to somebody gone meanwhile', async () => {
    const state = await open()
    state.refuse['PUT /organization/members/9'] = [404, { message: 'no such member' }]
    state.people = state.people.filter((p) => p.userId !== CY.userId)
    await choose(within(rowOf('Cy'), 'member-role'), 'admin')
    expect(rowOf('Cy')).toBeUndefined()
    expect(text('organization-problem')).toEqual(['No such member.'])
  })
})

describe('the name of an organization', () => {
  const field = () => one('organization-name')
  const type = (name, value) => {
    one(name).value = value
    one(name).dispatchEvent(new Event('input'))
    return settled()
  }
  const save = async () => {
    one('organization-rename').dispatchEvent(new Event('submit', { cancelable: true }))
    await settled()
  }
  const changes = (state) => state.calls.filter((c) => !c.startsWith('GET '))

  it('is changed by an admin, with Save only for a change', async () => {
    const state = await open()
    expect([field().value, field().readOnly, one('organization-save')]).toEqual(['Personal', false, undefined])
    await type('organization-name', 'Acme ')
    expect(one('organization-save')).toBeDefined()
    await type('organization-name', 'Personal')
    expect(one('organization-save')).toBeUndefined()
    await save() // Enter, with nothing changed
    expect(changes(state)).toEqual([])
    await type('organization-name', ' Acme ')
    await save()
    expect(changes(state)).toEqual(['PUT /organization {"name":"Acme"}'])
    expect([field().value, one('organization-save')]).toEqual(['Acme', undefined])
    expect(toasts()).toEqual(['Organization renamed'])
  })

  it('follows the server again once typed back to what it is', async () => {
    const state = await open({ people: [FAY], unnamed: true })
    await type('organization-name', 'Acme')
    await type('organization-name', 'Personal')
    await invite('ada@example.com')
    expect([field().value, one('organization-save')]).toEqual(['Fay’s organization', undefined])
    expect(changes(state)).toHaveLength(2)
  })

  it('takes no typing while it saves', async () => {
    const state = await open()
    let go
    const gate = new Promise((resolve) => { go = resolve })
    const served = state.fetch.getMockImplementation()
    state.fetch.mockImplementation(async (url, init) => {
      if (init?.method === 'PUT') await gate
      return served(url, init)
    })
    await type('organization-name', 'Acme')
    await save()
    expect(field().readOnly).toBe(true)
    go()
    await settled()
    expect(field().readOnly).toBe(false)
  })

  it('says why a name is refused, and keeps what was typed', async () => {
    const state = await open()
    state.refuse['PUT /organization'] = [422, { reason: 'name', message: 'a name is 1 to 60 characters' }]
    await type('organization-name', 'acme.example')
    await save()
    expect(text('organization-name-error')).toEqual(['A name is 1 to 60 characters.'])
    expect([field().value, field().getAttribute('aria-invalid') ?? field().getAttribute('aria-describedby')]).toEqual(['acme.example', 'organization-name-error'])
    await type('organization-name', 'Acme')
    expect(one('organization-name-error')).toBeUndefined()
  })

  it('is read by a member, and by whom nothing of inviting shows', async () => {
    for (const options of [{ as: CY }, { inviting: false, people: [FAY] }]) {
      await open(options)
      expect([field().readOnly, one('organization-rename')]).toEqual([true, undefined])
      app.unmount()
      page.remove()
      forgetUser()
    }
    await open({ inviting: false })
    expect(one('organization-rename')).toBeDefined()
  })

  it('is asked for where the first person is invited, with a name to keep', async () => {
    const state = await open({ people: [{ ...FAY, name: 'Fay Stone' }], unnamed: true })
    expect(one('invite-name')).toBeUndefined()
    await type('invite-email', 'ada@example.com')
    expect(one('invite-name').value).toBe('Fay’s organization')
    await invite('ada@example.com')
    expect(changes(state)).toEqual([
      'PUT /organization {"name":"Fay’s organization"}',
      'POST /organization/invitations {"email":"ada@example.com","role":"member"}',
    ])
    expect([field().value, one('invite-name')]).toEqual(['Fay’s organization', undefined])
  })

  it('is the one typed instead', async () => {
    const state = await open({ people: [FAY], unnamed: true })
    await type('invite-email', 'ada@example.com')
    await type('invite-name', ' Engine Works ')
    await invite('ada@example.com')
    expect(changes(state)[0]).toBe('PUT /organization {"name":"Engine Works"}')
  })

  it('invites nobody while the name is refused', async () => {
    const state = await open({ people: [FAY], unnamed: true })
    state.refuse['PUT /organization'] = [422, { reason: 'name', message: 'no such name' }]
    await invite('ada@example.com')
    expect(changes(state)).toHaveLength(1)
    expect(text('invite-error')).toEqual(['No such name.'])
    expect(one('invite-name').getAttribute('aria-describedby')).toContain('invite-error')
    expect(one('invite-email').getAttribute('aria-describedby')).toBe('invite-reach')
    expect(one('invite-email').value).toBe('ada@example.com')
    await type('invite-name', 'Acme')
    expect(one('invite-error')).toBeUndefined()
  })

  it('stays when the invitation after it is refused', async () => {
    const state = await open({ people: [FAY], unnamed: true })
    state.refuse['POST /organization/invitations'] = [409, { reason: 'alreadyInvited', message: 'this address is invited already' }]
    await invite('ada@example.com')
    expect([field().value, one('invite-name')]).toEqual(['Fay’s organization', undefined])
    expect(text('invite-error')).toEqual(['This address is invited already.'])
  })

  it('is suggested after the founder, or not at all', async () => {
    await open({ as: BOB, unnamed: true })
    await type('invite-email', 'ada@example.com')
    expect(one('invite-name').value).toBe('Fay’s organization')
    app.unmount()
    page.remove()
    forgetUser()
    await open({ people: [{ ...FAY, name: '' }], unnamed: true })
    await type('invite-email', 'ada@example.com')
    expect(one('invite-name').value).toBe('')
  })

  it('is not put over one given elsewhere while the page was open', async () => {
    const state = await open({ people: [FAY], unnamed: true })
    await type('invite-email', 'ada@example.com')
    Object.assign(state, { unnamed: false, name: 'Acme' })
    await invite('ada@example.com')
    expect(changes(state)).toEqual(['POST /organization/invitations {"email":"ada@example.com","role":"member"}'])
    expect(field().value).toBe('Acme')
  })

  it('is saved, and shown so, when the page cannot be read again after it', async () => {
    const state = await open()
    state.refuse['GET /organization'] = [500, { message: 'down' }]
    await type('organization-name', 'Acme')
    await save()
    expect([field().value, one('organization-save'), one('organization-name-error')]).toEqual(['Acme', undefined, undefined])
    expect(toasts()).toEqual(['Organization renamed'])
  })

  it('is not suggested where the server would refuse the suggestion', async () => {
    for (const name of ['john.smith', 'J'.repeat(48), 'Ali\u200cReza', 'AgentRQ']) {
      await open({ people: [{ ...FAY, name }], unnamed: true })
      await type('invite-email', 'ada@example.com')
      expect(one('invite-name').value).toBe('')
      app.unmount()
      page.remove()
      forgetUser()
    }
  })

  it('comes before the button that sends it, for a keyboard too', async () => {
    await open({ people: [FAY], unnamed: true })
    await type('invite-email', 'ada@example.com')
    const order = [...one('invite-form').querySelectorAll('input, select, button')].map((e) => e.dataset.test ?? e.textContent)
    expect(order).toEqual(['invite-email', 'invite-role', 'invite-name', 'Invite'])
  })
})
