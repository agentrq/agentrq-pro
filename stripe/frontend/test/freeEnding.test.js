// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The end of the Free plan on the admins' Plans page: a date set for all or one, moved and taken back. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { SERVER_AWAY } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import addOn from '../index.js'

const BASE = '/admin/v1/addons/stripe'
const PLAN = { id: 1, name: 'Free', description: '', state: 'given', position: 0, trialDays: 0, agentsIncluded: 0, agentsMost: 0, seatMonth: 0, seatYear: 0, agentMonth: 0, agentYear: 0, revision: 1, organizations: 3, missing: false }
const { toasts } = useToasts()
const settled = async () => { for (let i = 0; i < 8; i++) await new Promise((r) => setTimeout(r, 0)) }
const json = (body, status = 200) => new Response(JSON.stringify(body), { status })
const refusal = (status, message, field) => () => json({ error: { message, code: status }, field }, status)
// A date some days ahead, at noon here.
const ahead = (days) => { const d = new Date(Date.now() + days * 864e5); d.setHours(12, 0, 0, 0); return d }
const shown = (d) => new Date(d - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)

let app, page, router, free, found, list, calls, over, later

function serve(url, init) {
  const path = url.slice(BASE.length), method = init?.method ?? 'GET', body = init?.body && JSON.parse(init.body)
  calls.push([`${method} ${path}`, ...(body ? [body] : [])])
  const other = over[`${method} ${path}`]
  if (other) return other(body)
  if (path === '/free/find') return json({ organizations: found })
  if (path.startsWith('/free/organizations')) return json(list)
  if (path.startsWith('/free')) return json(method === 'PUT' ? { ...free, changed: 1 } : free)
  if (url.includes('/limits/')) return json({}, 404)
  return json({ plans: [PLAN], undecided: 0, unknownPrice: 0 })
}

beforeEach(() => {
  free = { organizations: 3, kept: 0, endings: [], ended: [], deleted: 0, mail: true, selling: true }
  found = [{ id: '00000000007', name: 'Acme', status: 'free' }]
  list = { organizations: [], count: 0 }
  calls = []
  over = {}
  toasts.value = []
  Element.prototype.scrollIntoView = vi.fn()
  vi.stubGlobal('fetch', vi.fn(async (url, init) => serve(url, init)))
  // What the page does a moment after a save, called by hand.
  later = []
  const real = globalThis.setTimeout
  vi.stubGlobal('setTimeout', (f, ms, ...rest) => (ms === 3000 ? later.push(f) : real(f, ms, ...rest)))
})
afterEach(() => {
  app.unmount()
  page.remove()
  vi.unstubAllGlobals()
})

async function open(query = '?plan=1&ending=1') {
  const { default: component } = await addOn.adminPage.component()
  router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/admin/stripe', component }, { path: '/:rest(.*)', component: { render: () => h('p', 'elsewhere') } }],
  })
  await router.push(`/admin/stripe${query}`)
  page = document.createElement('div')
  document.body.append(page)
  app = createApp({ render: () => h(RouterView) })
  app.use(router)
  app.mount(page)
  await settled()
}
const all = (name) => [...document.querySelectorAll(`[data-test="${name}"]`)]
const click = async (name, i = 0) => { all(name)[i].click(); await settled() }
const text = (name, i = 0) => all(name)[i]?.textContent.replace(/\s+/g, ' ').trim()
const dialog = () => [...document.querySelectorAll('[role="dialog"]')].at(-1)?.textContent.replace(/\s+/g, ' ').trim()
const type = async (el, value) => { el.value = value; el.dispatchEvent(new Event('input')); await settled() }
const setDate = (d, field = 'free-at') => type(document.querySelector(`#${field} input[type="date"]`), shown(d))
const whom = async (label, of = 'For') => {
  const at = document.querySelector(`[aria-label="${of}"]`);
  [...at.querySelectorAll('button, label')].find((b) => b.textContent.trim().startsWith(label)).click()
  await settled()
}
const submit = async () => { document.querySelector('[data-test="free-ending"] form, form[data-test="free-ending"]').dispatchEvent(new Event('submit', { cancelable: true })); await settled() }
/** Has the data be deleted that many days ahead. */
const deleted = async (d) => { await whom('Is deleted', 'Their data'); await setDate(d, 'free-gone') }
const find = async (email) => { await type(document.getElementById('free-email'), email); await click('free-find') }
const sent = (start) => calls.filter(([c]) => c === start).map(([, body]) => body)
const midnight = (d) => new Date(`${shown(d)}T00:00`).toISOString()
const said = () => toasts.value.map((t) => t.message)

describe('the end of Free', () => {
  it('opens from the plan, and closes to it', async () => {
    await open('?plan=1')
    await click('plan-end-free')
    expect(router.currentRoute.value.fullPath).toBe('/admin/stripe?plan=1&ending=1')
    expect(text('free-ending')).toContain('Every admin gets an email at once, and again 7 days and 1 day before.')
    expect(text('free-ending')).toContain('None so far.')
    expect([all('free-set')[0].disabled, all('plan-end-free')]).toEqual([true, []])
    await click('free-cancel')
    expect(router.currentRoute.value.fullPath).toBe('/admin/stripe?plan=1')
  })

  it('is set for all, once it was asked, and shows who was told a moment later', async () => {
    await open()
    const d = ahead(30)
    await setDate(d)
    await submit()
    expect(dialog()).toContain('End Free for all 3 organizations?')
    expect(dialog()).toContain('Nothing is deleted while there is none.')
    expect(dialog()).toContain('Every admin gets an email now.')
    expect(dialog()).not.toContain('replaces')
    expect(sent('PUT /free')).toEqual([])
    free.endings = [{ endsAt: midnight(d), organizations: 3, untold: 3 }]
    await click('free-confirm')
    expect(sent('PUT /free')).toEqual([{ endsAt: midnight(d) }])
    expect(text('free-date')).toContain('3 organizations, not told by email yet')
    expect(said()[0]).toMatch(/^Free ends on .+ for 1 organization\.$/)
    expect(all('free-asking')).toEqual([])
    // One of them could not be told; then the server is away.
    free = { ...free, endings: [{ ...free.endings[0], untold: 1 }] }
    later.pop()()
    await settled()
    expect(text('free-date')).toContain('3 organizations, 1 of them not told by email yet')
    await setDate(d)
    await submit()
    expect(dialog()).toContain('3 organizations have a date already, which this one replaces.')
    await click('free-confirm')
    over['GET /free'] = refusal(500, 'down')
    later.pop()()
    await settled()
    expect(text('free-date')).toContain('1 of them')
  })

  it('says that nobody is told on a server without email', async () => {
    free = { ...free, organizations: 1, mail: false, endings: [{ endsAt: midnight(ahead(20)), organizations: 1, untold: 1 }] }
    await open()
    expect(text('free-ending')).toContain('This server sends no email, so nobody is told by one')
    expect(text('free-date')).not.toContain('told')
    await setDate(ahead(30))
    await submit()
    expect(dialog()).toContain('End Free for the only organization?')
    expect(dialog()).toContain('1 organization has a date already')
    expect(dialog()).toContain('The Billing page shows the date.')
    await click('free-confirm')
    expect(later).toEqual([])
    await click('free-keep')
    expect(dialog()).toContain('The plan goes on without an end.')
    expect(dialog()).not.toContain('email')
  })

  it('is set for one organization, found by the address of an admin', async () => {
    const until = midnight(ahead(20))
    found = [...found, { id: '00000000008', name: 'Borealis', status: 'free', endsAt: until }, { id: '00000000009', name: 'Corvus', status: 'free', endsAt: until, deletesAt: until }]
    await open()
    await whom('One')
    await setDate(ahead(30))
    await submit()
    expect(text('free-ending')).toContain('Find the organization first.')
    await find(' ')
    expect(text('free-ending')).toContain('Type an email address.')
    expect(document.activeElement.id).toBe('free-email')
    await find('ada@example.com')
    expect(sent('POST /free/find')).toEqual([{ email: 'ada@example.com' }])
    expect(all('free-found').map((o) => o.querySelector('span').textContent.split(',')[0])).toEqual(['Acme', 'Borealis', 'Corvus'])
    expect(text('free-found')).toContain('no date')
    expect([text('free-found', 1), text('free-found', 2)].map((says) => says.includes('data deleted from'))).toEqual([false, true])
    await submit()
    expect(dialog()).toContain('End Free for Acme?')
    await click('free-confirm')
    expect(sent('PUT /free')).toEqual([{ endsAt: midnight(ahead(30)), organizationId: '00000000007' }])
    // Theirs alone is taken back.
    await whom('One')
    await find('ada@example.com')
    const second = all('free-found')[1].querySelector('input')
    second.checked = true
    second.dispatchEvent(new Event('change'))
    await click('free-keep-one')
    expect(dialog()).toContain('Keep Free for Borealis?')
    expect(dialog()).toContain('Every admin who was told of the date gets an email.')
    await click('free-confirm')
    expect(sent('PUT /free')[1]).toEqual({ organizationId: '00000000008' })
    expect(said()[1]).toBe('Free goes on for 1 organization.')
  })

  it('says it when nobody is found', async () => {
    await open()
    await whom('One')
    over['POST /free/find'] = refusal(404, 'Nobody here has this email address.')
    const field = document.getElementById('free-email')
    await type(field, 'eve@example.com')
    field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await settled()
    expect(text('free-ending')).toContain('Nobody here has this email address.')
    delete over['POST /free/find']
    found = []
    await find('bob@example.com')
    expect(text('free-ending')).toContain('They are an admin of no organization that has this plan or could get it.')
    expect(all('free-found')).toEqual([])
  })

  it('shows nothing for an address that was changed while it was looked for', async () => {
    await open()
    await whom('One')
    const field = document.getElementById('free-email')
    for (const says of [() => json({ organizations: found }), refusal(404, 'Nobody here has this email address.')]) {
      let answer
      over['POST /free/find'] = () => new Promise((r) => { answer = r })
      await find('ada@example.com')
      await type(field, 'bob@example.com')
      field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
      answer(says())
      await settled()
      expect([all('free-found').length, field.getAttribute('aria-invalid')]).toEqual([0, null])
    }
    // Enter began no second one before the first was answered.
    expect(sent('POST /free/find')).toHaveLength(2)
    delete over['POST /free/find']
    await find('bob@example.com')
    expect(all('free-found')).toHaveLength(1)
  })

  it('moves a date, and takes it back, for those that have it', async () => {
    const first = midnight(ahead(20)), second = midnight(ahead(40))
    free.endings = [{ endsAt: first, organizations: 1, untold: 0 }, { endsAt: second, organizations: 2, untold: 0 }]
    await open()
    expect(all('free-date').map((_, i) => text('free-date', i)).join()).not.toContain('told')
    await click('free-move', 1)
    expect(document.querySelector('#free-at input[type="date"]').value).toBe(shown(ahead(40)))
    expect(document.activeElement.id).toBe('free-at')
    await setDate(ahead(50))
    await submit()
    expect(dialog()).toContain('End Free for 2 organizations?')
    await click('free-confirm')
    expect(sent('PUT /free')).toEqual([{ endsAt: midnight(ahead(50)), was: second }])
    over['PUT /free'] = () => json({ ...free, changed: 0 })
    await click('free-keep')
    await click('free-confirm')
    expect(sent('PUT /free')[1]).toEqual({ was: first })
    expect(said()[1]).toBe('Nothing was changed: nobody there has the plan any more, or it goes on already.')
  })

  it('says so when the date was there already', async () => {
    over['PUT /free'] = () => json({ ...free, changed: 0 })
    await open()
    await setDate(ahead(30))
    await submit()
    await click('free-confirm')
    expect(said()).toEqual(['Nothing was changed: nobody there has the plan any more, or it ends then already.'])
  })

  it('stays as it was when it is not saved', async () => {
    await open()
    await setDate(ahead(2))
    await submit()
    over['PUT /free'] = refusal(400, 'Choose a time at least 7 days from now.', 'endsAt')
    await click('free-confirm')
    expect(all('free-asking')).toEqual([])
    expect(text('free-ending')).toContain('Choose a time at least 7 days from now.')
    await setDate(ahead(30))
    expect(text('free-ending')).not.toContain('Choose a time')
    await submit()
    over['PUT /free'] = () => { throw new TypeError('Failed to fetch') }
    await click('free-confirm')
    expect(text('free-asking')).toContain('The server could not confirm it. Reload to see what is stored.')
    ;[...document.querySelectorAll('[role="dialog"] button')].find((b) => b.textContent.trim() === 'Cancel').click()
    await settled()
    expect([all('free-asking'), said()]).toEqual([[], []])
    await submit()
    expect(text('free-asking')).not.toContain('could not confirm')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await settled()
    expect(all('free-asking')).toEqual([])
  })

  it('deletes the data on a date too, once it was asked how many lose it', async () => {
    await open()
    expect(text('free-ending')).toContain('No data is going to be deleted.')
    const ends = ahead(33), gone = ahead(47)
    await setDate(ends)
    await whom('Is deleted', 'Their data')
    expect(all('free-set')[0].disabled).toBe(true)
    await setDate(gone, 'free-gone')
    await submit()
    expect(dialog()).toContain('Whoever has no plan by')
    expect(dialog()).toContain('loses their data from then on, with everything in it: 3 organizations as of now. Nobody can bring it back.')
    expect(dialog()).toContain('no earlier than 14 days after an email that names the date')
    expect(dialog()).not.toContain('Nothing is deleted')
    free.endings = [{ endsAt: midnight(ends), deletesAt: midnight(gone), organizations: 3, untold: 0 }]
    await click('free-confirm')
    expect(sent('PUT /free')).toEqual([{ endsAt: midnight(ends), deletesAt: midnight(gone) }])
    expect(text('free-date')).toContain('Data deleted from')
    expect(text('free-ending')).toContain('3 organizations lose their data, unless they choose a plan before.')
    // Moved by itself, and taken back by itself.
    await click('free-move')
    expect(document.querySelector('#free-gone input[type="date"]').value).toBe(shown(gone))
    await setDate(ahead(60), 'free-gone')
    await submit()
    await click('free-confirm')
    const was = { was: midnight(ends), wasDeletes: midnight(gone) }
    expect(sent('PUT /free')[1]).toEqual({ endsAt: midnight(ends), deletesAt: midnight(ahead(60)), ...was })
    await click('free-move')
    await whom('Stays', 'Their data')
    await submit()
    expect(dialog()).toContain('Nothing is deleted while there is none.')
    await click('free-confirm')
    expect(sent('PUT /free')[2]).toEqual({ endsAt: midnight(ends), ...was })
    await click('free-keep')
    await click('free-confirm')
    expect(sent('PUT /free')[3]).toEqual(was)
  })

  it.each([
    [{ mail: false }, 'this server sends no email'],
    [{ selling: false }, 'no plan is on sale'],
  ])('deletes nothing where %o', async (lacks, why) => {
    Object.assign(free, lacks)
    await open()
    expect(text('free-ending')).toContain(why)
    expect(document.querySelector('[aria-label="Their data"] input:disabled, [aria-label="Their data"] button:disabled')).toBeTruthy()
  })

  it('lets a date for the data stay that is near, as the end moves', async () => {
    const ends = midnight(ahead(5)), gone = midnight(ahead(9))
    free.endings = [{ endsAt: ends, deletesAt: gone, organizations: 3, untold: 0 }]
    await open()
    await click('free-move')
    const field = document.querySelector('#free-gone input[type="date"]')
    expect([field.min <= shown(ahead(9)), field.min > shown(ahead(7))]).toEqual([true, true])
    await setDate(ahead(8))
    await submit()
    await click('free-confirm')
    expect(sent('PUT /free')).toEqual([{ endsAt: midnight(ahead(8)), deletesAt: gone, was: ends, wasDeletes: gone }])
  })

  it('says what is wrong with the date for the data at its field', async () => {
    await open()
    await setDate(ahead(8))
    await deleted(ahead(9))
    await submit()
    over['PUT /free'] = refusal(400, 'Pick a time at least 14 days from now.', 'deletesAt')
    await click('free-confirm')
    expect(text('free-ending')).toContain('Pick a time at least 14 days from now.')
    expect(document.activeElement.id).toBe('free-gone')
    await setDate(ahead(20), 'free-gone')
    expect(text('free-ending')).not.toContain('Pick a time')
  })

  it('sets, moves and takes back the date for the data after the end', async () => {
    const gone = midnight(ahead(20))
    free = { ...free, organizations: 0, deleted: 2, ended: [{ organizations: 1, untold: 0 }, { deletesAt: gone, organizations: 5, untold: 2 }] }
    await open()
    expect(text('free-ending')).toContain('The data of 2 organizations was deleted.')
    expect([text('free-over'), text('free-over-move'), text('free-over-move', 1)]).toEqual(['Data stays1 organizationSet date', 'Set date', 'Change'])
    expect(text('free-over', 1)).toContain('5 organizations, 2 of them not told by email yet')
    await click('free-over-move')
    expect([all('free-set')[0].disabled, document.getElementById('free-at')]).toEqual([true, null])
    await setDate(ahead(30), 'free-gone')
    await submit()
    expect(dialog()).toContain('Delete the data of 1 organization?')
    await click('free-confirm')
    expect(sent('PUT /free/deletion')).toEqual([{ deletesAt: midnight(ahead(30)) }])
    expect(said()[0]).toMatch(/^The data of 1 organization is deleted from .+ on\.$/)
    // Who was told by then is read a moment later.
    expect(later).toHaveLength(1)
    await click('free-over-move', 1)
    await whom('Stays', 'Their data')
    expect(text('free-set')).toBe('Save')
    await submit()
    expect(dialog()).toContain('Keep the data of 5 organizations?')
    await click('free-confirm')
    expect(sent('PUT /free/deletion')[1]).toEqual({ was: gone })
    expect(said()[1]).toBe('The data of 1 organization stays.')
    over['PUT /free/deletion'] = () => json({ ...free, changed: 0 })
    await click('free-over-move', 1)
    await submit()
    await click('free-confirm')
    expect(said()[2]).toContain('it is so already')
  })

  it('starts with the data that stays where nothing can be deleted', async () => {
    free = { ...free, mail: false, ended: [{ organizations: 1, untold: 0 }] }
    await open()
    await click('free-over-move')
    expect(document.getElementById('free-gone')).toBeNull()
  })

  it('exempts an organization, and not any more', async () => {
    found = [
      { id: 'a', name: 'Acme', status: 'free', kept: true }, { id: 'b', name: 'Beta', status: 'freeEnded', kept: false },
      { id: 'c', name: 'Ceres', status: 'ended', kept: true }, { id: 'd', name: 'Dora', status: 'none', kept: false },
    ]
    free.kept = 1
    await open()
    expect(text('free-ending')).toContain('1 organization keeps Free for good.')
    await whom('One')
    await find('ada@example.com')
    expect(['Acme, for good', 'Beta, its plan has ended', 'Ceres, its subscription ended', 'Dora, no plan'].map((s, i) => text('free-found', i).includes(s))).toEqual([true, true, true, true])
    // None of them can be given an end.
    await setDate(ahead(30))
    await submit()
    expect(text('free-ending')).toContain('Choose one that has the plan and is not exempt.')
    await click('free-exempt')
    expect(dialog()).toContain('Exempt Acme no more?')
    await click('free-confirm')
    expect(sent('PUT /free/keep')).toEqual([{ organizationId: 'a', keep: false }])
    expect(said()[0]).toBe('Acme is exempt no more.')
    await whom('One')
    await find('ada@example.com')
    await click('free-exempt', 2)
    expect(dialog()).toContain('Keep Free for Ceres for good?')
    expect(dialog()).toContain('It gets Free and can work again.')
    await click('free-confirm')
    expect(sent('PUT /free/keep')[1]).toEqual({ organizationId: 'c', keep: true })
    expect(said()[1]).toBe('Ceres keeps Free for good.')
    // One on the plan has it already; and a refusal is said in the dialog.
    found = [{ id: 'e', name: 'Eos', status: 'free', kept: false }]
    over['PUT /free/keep'] = refusal(409, 'The data of this organization is being deleted right now. Try again in an hour.')
    await whom('One')
    await find('ada@example.com')
    await click('free-exempt')
    expect(dialog()).not.toContain('It gets Free')
    await click('free-confirm')
    expect(text('free-asking')).toContain('being deleted right now')
    over['PUT /free/keep'] = () => json({ ...free, changed: 0 })
    await click('free-confirm')
    expect(said()[2]).toContain('it is so already, or it has another plan')
  })

  it('lists every organization, and what becomes of each', async () => {
    const o = (id, more) => ({ id, name: `Name ${id}`, admins: [`${id}@example.com`], status: 'free', kept: false, ...more })
    list = { count: 5, organizations: [o('a', { endsAt: '2027-02-01T12:00:00Z', deletesAt: '2027-02-15T12:00:00Z' }), o('b', { status: 'freeEnded', admins: ['b@example.com', 'c@example.com'] }), o('c', { kept: true })] }
    await open()
    expect(sent('GET /free/organizations?most=100')).toEqual([])
    await click('free-show')
    const rows = () => all('free-row').map((_, i) => text('free-row', i))
    expect(rows()).toEqual([
      'Name aa@example.comFree until Feb 1, 2027Deleted from Feb 15, 2027 on', 'Name bb@example.com and 1 moreFree has endedIts data stays', 'Name cc@example.comKeeps Free for goodIts data stays',
    ])
    expect(text('free-list')).toContain('3 of 5 organizations')
    // It is read anew, with more: the first one's data was deleted meanwhile.
    over['GET /free/organizations?most=103'] = () => json({ count: 5, organizations: [o('b', { status: 'freeEnded' }), o('c', { kept: true }), o('f'), o('d'), o('e', { status: 'freeEnded', deletedAt: '2027-02-15T12:00:00Z' })] })
    await click('free-list-more')
    expect(rows().map((r) => r.slice(0, 6))).toEqual(['Name b', 'Name c', 'Name f', 'Name d', 'Name e'])
    expect(rows().slice(3)).toEqual(['Name dd@example.comFree, no endIts data stays', 'Name ee@example.comFree has endedDeleted on Feb 15, 2027'])
    expect(all('free-list-more')).toEqual([])
    // So it is after a change, from the first on.
    await setDate(ahead(30))
    await submit()
    await click('free-confirm')
    expect(rows()).toHaveLength(3)
    // Fewer than were counted: there is no more to ask for.
    over['GET /free/organizations?most=103'] = () => json({ count: 5, organizations: list.organizations })
    await click('free-list-more')
    expect(all('free-list-more')).toEqual([])
  })

  it('can ask for the list again', async () => {
    over['GET /free/organizations?most=100'] = refusal(500, 'down')
    await open()
    await click('free-show')
    expect(text('free-list-error')).toBe('Failed to load the organizations')
    delete over['GET /free/organizations?most=100']
    await click('free-list-more')
    expect(all('free-list-error')).toEqual([])
  })

  it('waits while the server restarts', async () => {
    over['GET /free'] = () => { throw new TypeError('Failed to fetch') }
    await open()
    expect(page.textContent).toContain(SERVER_AWAY)
  })

  it('can be read again after an error', async () => {
    over['GET /free'] = refusal(500, 'The server had a problem.')
    await open()
    expect(text('free-error')).toBe('Failed to load the end of Free')
    delete over['GET /free']
    await click('free-retry')
    expect(all('free-ending')).toHaveLength(1)
  })

  it.each([
    ['GET /free', async () => {}],
    ['POST /free/find', async () => { await whom('One'); await find('ada@example.com') }],
    ['GET /free/organizations?most=100', async () => { await click('free-show') }],
    ['PUT /free', async () => { await setDate(ahead(30)); await submit(); await click('free-confirm') }],
  ])('leaves for the sign-in when %s says that nobody is signed in', async (request, act) => {
    over[request] = () => json({}, 401)
    await open()
    await act()
    await settled()
    expect(page.textContent).toContain('elsewhere')
  })
})
