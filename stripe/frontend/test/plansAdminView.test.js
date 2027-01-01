// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The admins' Plans page: the list, those without a decision, and a plan made, changed, copied and deleted. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { SERVER_AWAY } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import addOn from '../index.js'

const BASE = '/admin/v1/addons'
const FREE = { id: 1, name: 'Free', description: '', state: 'given', position: 0, trialDays: 0, agentsIncluded: 0, agentsMost: 0, seatMonth: 0, seatYear: 0, agentMonth: 0, agentYear: 0, revision: 1, organizations: 0, missing: false }
const PRO = { ...FREE, id: 2, name: 'Pro', description: 'For work.', state: 'onSale', position: 1, trialDays: 7, agentsIncluded: 10, agentsMost: 500, seatMonth: 2000, seatYear: 20000, agentMonth: 100, agentYear: 1000, revision: 4, organizations: 3 }
const KINDS = [
  { key: 'agents', label: 'Active agent connections', help: 'Agents.', least: 0, deletes: false },
  { key: 'machines', label: 'Machines', help: 'Machines.', least: 0, deletes: false },
  { key: 'data', label: 'Data kept', help: 'Tasks.', unit: 'days', least: 1, deletes: true },
]
const { toasts } = useToasts()
const settled = async () => { for (let i = 0; i < 8; i++) await new Promise((r) => setTimeout(r, 0)) }
const json = (body, status = 200) => new Response(JSON.stringify(body), { status })
const refusal = (status, message, field) => () => json({ error: { message, code: status }, field }, status)
const lost = () => { throw new TypeError('Failed to fetch') }

// server is the stripe add-on's answer and limits the Limits add-on's; over
// answers a request, by its method and path, in place of them.
let app, page, router, server, limits, calls, over, impact, preview

function serve(url, init) {
  const path = url.slice(BASE.length), method = init?.method ?? 'GET', body = init?.body && JSON.parse(init.body)
  calls.push([`${method} ${path}`, ...(body ? [body] : [])])
  const other = over[`${method} ${path}`]
  if (other) return other()
  if (path === '/limits/defaults') return limits ? json(limits) : json({}, 404)
  if (path.includes('/impact')) return json(impact)
  if (path.includes('/preview')) return json(preview)
  if (path.startsWith('/limits/plans/')) return json(limits)
  if (method === 'POST' && path === '/stripe/plans') server.plans = [...server.plans, { ...body, id: 9, revision: 1, position: 2 }]
  if (method === 'PUT') server.plans = server.plans.map((p) => (p.id === body.id ? { ...body, revision: p.revision + 1, missing: false } : p))
  if (method === 'DELETE') server.plans = server.plans.filter((p) => path !== `/stripe/plans/${p.id}?revision=${p.revision}`)
  if (path === '/stripe/undecided') {
    const decided = server.undecided
    server.undecided = 0
    return json({ ...server, decided })
  }
  return json(server)
}

beforeEach(() => {
  server = { plans: [FREE, PRO], undecided: 0, unknownPrice: 0 }
  limits = { kinds: KINDS, defaults: [{ kind: 'machines', value: '3' }, { kind: 'data', value: '365' }], plans: [{ id: 2, limits: [{ kind: 'machines', value: '10' }] }] }
  calls = []
  over = {}
  impact = { organizations: 3, over: { machines: 1 }, all: true }
  preview = { shorter: true, days: 5, tasks: 4, all: true }
  toasts.value = []
  Element.prototype.scrollIntoView = vi.fn()
  vi.stubGlobal('fetch', vi.fn(async (url, init) => serve(url, init)))
})
afterEach(() => {
  app.unmount()
  page.remove()
  vi.unstubAllGlobals()
})

async function open(query = '') {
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
// A dialog is drawn in the body.
const all = (name) => [...document.querySelectorAll(`[data-test="${name}"]`)]
const one = (name) => all(name)[0]
const click = async (name, i = 0) => { all(name)[i].click(); await settled() }
const field = (name) => document.getElementById(`plan-${name}`)
const type = async (name, value) => {
  field(name).value = value
  field(name).dispatchEvent(new Event('input'))
  await nextTick()
}
// The last one: a dialog's Cancel comes after the page's own.
const button = (name) => [...document.querySelectorAll('button')].findLast((b) => b.textContent.trim() === name)
const press = async (name) => { button(name).click(); await settled() }
const pick = async (group, label) => {
  const at = document.querySelector(`[aria-label="${group}"]`)
  const el = [...at.querySelectorAll('button, label')].find((b) => b.textContent.trim() === label)
  el.click()
  await settled()
}
const save = async () => {
  one('plan-form').querySelector('form').dispatchEvent(new Event('submit', { cancelable: true }))
  await settled()
}
const text = (name) => one(name)?.textContent.replace(/\s+/g, ' ').trim()
const sent = (start) => calls.filter(([c]) => c.startsWith(start))
const at = () => router.currentRoute.value.fullPath
const errorAt = (name) => field(name).getAttribute('aria-invalid')

describe('the list', () => {
  it('says when Free ends', async () => {
    server.plans = [{ ...FREE, organizations: 5 }, PRO]
    await open()
    expect(one('plan-ends')).toBeUndefined()
    Object.assign(server, { freeEndsAt: '2027-02-10T12:00:00Z', freeEnding: 2, freeEndsForAll: false })
    app.unmount()
    page.remove()
    await open()
    expect([text('plan-ends'), text('plans-list').match(/Ends on/g).length]).toEqual(['Ends on Feb 10, 2027 for 2 organizations.', 1])
  })

  it('has every plan with its state, prices and organizations', async () => {
    server.plans = [FREE, PRO, { ...PRO, id: 3, name: 'Old', description: '', state: 'offSale', organizations: 1, missing: true }]
    await open()
    expect(all('plan-row').map((r) => [...r.children].map((c) => c.textContent))).toEqual([
      ['Free', 'Given by an admin', 'No price', 'Nobody yet'],
      ['ProFor work.', 'On sale', '$20 a month, $200 a year', '3 organizations'],
      ['OldNobody can buy it: its prices are not in this Stripe account yet. Open it and save it.', 'Not on sale', '$20 a month, $200 a year', '1 organization'],
    ])
    expect([one('plans-undecided'), one('plans-unknown')]).toEqual([undefined, undefined])
    await click('plan-row', 1)
    expect(at()).toBe('/admin/stripe?plan=2')
    expect(page.querySelector('h1').textContent).toBe('Plans/Pro')
    await click('plans-back')
    expect(at()).toBe('/admin/stripe')
    expect(sent('GET /stripe/plans')).toHaveLength(2)
  })

  it('has those whose subscription ended, and when their data is deleted', async () => {
    await open()
    expect(one('plans-canceled')).toBeUndefined()
    app.unmount()
    page.remove()
    server.canceled = 5
    const some = { organizations: [{ id: 'a', name: 'Acme', admins: ['ada@example.com'], endedAt: '2027-01-27T12:00:00Z', deletesAt: '2027-02-10T12:00:00Z' }, { id: 'b', name: 'Beta', admins: ['bob@example.com', 'eve@example.com'], endedAt: '2027-01-28T12:00:00Z', deletesAt: null }], count: 5, deletes: true }
    over['GET /stripe/canceled'] = () => json(some)
    await open()
    expect(text('plans-canceled')).toBe('Cancelled5 organizations')
    await click('plans-canceled')
    expect([at(), page.querySelector('h1').textContent, one('plan-new')]).toEqual(['/admin/stripe?canceled=1', 'Plans/Cancelled', undefined])
    const rows = () => all('canceled-row').map((r) => [...r.children].map((c) => c.textContent.trim()))
    expect(rows()).toEqual([['Acmeada@example.com', 'Ended on Jan 27, 2027', 'Deleted from Feb 10, 2027 on', 'Count what is in it'], ['Betabob@example.com and 1 more', 'Ended on Jan 28, 2027', 'No date yet']])
    expect([text('canceled-more'), one('canceled-off')]).toEqual(['And 3 more organizations.', undefined])
    expect(text('canceled-on')).toContain('at most 10 a day')
    await click('plans-back')
    expect([at(), one('canceled-list')]).toEqual(['/admin/stripe', undefined])

    Object.assign(some, { count: 1, deletes: false, organizations: [{ ...some.organizations[1], admins: [] }] })
    over['GET /stripe/canceled'] = refusal(500, 'internal server error')
    await click('plans-canceled')
    expect(text('canceled-failed')).toContain('Failed to load the cancelled organizations')
    over['GET /stripe/canceled'] = () => json(some)
    await click('canceled-retry')
    expect([rows()[0][0], rows()[0][2], one('canceled-more')]).toEqual(['BetaNo email address', 'Its data stays', undefined])
    expect(text('canceled-off')).toContain('Nothing is deleted')
    const would = { ...some.organizations[0], wouldDeleteAt: '2027-02-11T12:00:00Z' }
    Object.assign(some, { count: 3, organizations: [would, { ...would, id: 'c', confirmed: true }, { ...would, id: 'd', wouldDeleteAt: null, deletedAt: '2027-02-12T12:00:00Z' }] })
    app.unmount()
    page.remove()
    await open('?canceled=1')
    expect(rows().map((r) => r[2])).toEqual(['Would be deleted from Feb 11, 2027 on', 'Would have been deleted from Feb 11, 2027 on', 'Deleted on Feb 12, 2027'])
    app.unmount()
    page.remove()
    Object.assign(some, { count: 0, organizations: [] })
    over['GET /stripe/canceled'] = lost
    await open('?canceled=1')
    expect(page.textContent).toContain(SERVER_AWAY)
    app.unmount()
    page.remove()
    over['GET /stripe/canceled'] = () => json(some)
    await open('?canceled=1')
    expect(text('canceled-none')).toBe('No subscription has ended.')
  })

  it('counts what is in a cancelled one when asked', async () => {
    server.canceled = 1
    const o = { id: 'a', name: 'Acme', admins: ['ada@example.com'], endedAt: '2027-01-27T12:00:00Z', deletesAt: null, wouldDeleteAt: '2027-02-10T12:00:00Z' }
    over['GET /stripe/canceled'] = () => json({ organizations: [o, { ...o, id: 'b', wouldDeleteAt: null }], count: 2, deletes: false })
    over['GET /stripe/canceled/a/contents'] = refusal(500, 'internal server error')
    await open('?canceled=1')
    expect(all('canceled-count').map((b) => [b.textContent, b.getAttribute('aria-label')])).toEqual([['Count what is in it', 'Count what is in Acme of ada@example.com']])
    await click('canceled-count')
    expect([text('canceled-contents'), text('canceled-count')]).toEqual(['It could not be counted. Try again.', 'Try again'])
    over['GET /stripe/canceled/a/contents'] = lost
    await click('canceled-count')
    expect(text('canceled-contents')).toBe('It could not be counted. Try again.')
    over['GET /stripe/canceled/a/contents'] = () => json({ workspaces: 1, tasks: 1200, files: 0, others: 3 })
    await click('canceled-count')
    expect([text('canceled-contents'), one('canceled-count')]).toEqual(['1 workspace, 1,200 tasks and 3 other records, and what add-ons keep for it.', undefined])
    app.unmount()
    page.remove()
    over['GET /stripe/canceled/a/contents'] = () => json({}, 401)
    await open('?canceled=1')
    one('canceled-count').click()
    await nextTick()
    expect([text('canceled-count'), one('canceled-count').disabled]).toEqual(['Counting…', true])
  })

  it('says how many pay a price of no plan', async () => {
    server.unknownPrice = 1
    await open()
    expect(text('plans-unknown')).toContain('1 organization pays a price')
    app.unmount()
    server.unknownPrice = 2
    await open()
    expect(text('plans-unknown')).toContain('2 organizations pay a price')
  })

  it('does not promise that data stays where it is deleted some day', async () => {
    Object.assign(server, { undecided: 2, deletes: true })
    await open()
    await click('plans-none')
    expect(text('plans-decide')).toContain('Where a subscription ended, that data is deleted 14 days after an email told their admins')
    expect(text('plans-decide')).not.toContain('stays')
  })

  it('asks once before those without a decision get Free, or no plan', async () => {
    server.undecided = 2
    await open()
    expect(text('plans-undecided')).toContain('They were here before plans were turned on. Everything works for them until you decide.')
    await click('plans-none')
    expect(text('plans-decide')).toContain("They can't work from now on until they choose a plan. Their data stays")
    await press('Cancel')
    expect(sent('POST')).toEqual([])
    await click('plans-none')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await settled()
    over['POST /stripe/undecided'] = lost
    await click('plans-free')
    expect(text('plans-decide')).toContain('with the limits of Free')
    await click('plans-decide-confirm')
    expect(text('plans-decide')).toContain('The server could not confirm it. Reload to see what is stored.')
    over = {}
    await click('plans-decide-confirm')
    expect(sent('POST').at(-1)).toEqual(['POST /stripe/undecided', { free: true, selling: true }])
    expect([one('plans-undecided'), toasts.value[0].message]).toEqual([undefined, '2 organizations given Free.'])
  })

  it('calls what it gives by its name', async () => {
    server.undecided = 2
    server.plans = server.plans.map((p) => (p.state === 'given' ? { ...p, name: 'Beta' } : p))
    limits.plans.push({ id: 1, limits: [{ kind: 'data', value: '30' }] })
    await open()
    expect(text('plans-free')).toBe('Give Beta')
    await click('plans-none')
    expect(text('plans-decide')).toContain('give Beta instead')
    expect(text('plans-decide-confirm')).toBe('Give no plan')
    await press('Cancel')
    await click('plans-free')
    expect(document.body.textContent).toContain('Give 2 organizations Beta?')
    expect(text('plans-decide')).toContain('with the limits of Beta.')
    expect(text('plans-free-deletes')).toContain(': Beta keeps them for less time')
    expect(text('plans-decide-confirm')).toBe('Give Beta')
    expect(document.body.textContent).not.toContain('Free')
    await click('plans-decide-confirm')
    expect(toasts.value[0].message).toBe('2 organizations given Beta.')
    server.undecided = 1
    await router.push('/admin/stripe?plan=2')
    await settled()
    await router.push('/admin/stripe')
    await settled()
    over['GET /limits/defaults'] = lost
    await click('plans-free')
    expect(toasts.value.at(-1).message).toBe('Nothing was changed: what Beta deletes could not be read. Try again.')
  })

  it('says it when Free deletes what is kept now', async () => {
    server.undecided = 2
    limits.plans.push({ id: 1, limits: [{ kind: 'data', value: '30' }] })
    await open()
    await click('plans-free')
    expect(text('plans-free-deletes')).toMatch(/^From .+ on, every finished task that nobody touched for 30 days is deleted, .+ A deleted task cannot be brought back\.$/)
    await press('Cancel')
    await click('plans-none')
    expect(one('plans-free-deletes')).toBeUndefined()
    // Those that had no plan before keep everything, also what the system deletes.
    app.unmount()
    page.remove()
    server.reopened = 1
    limits.plans.pop()
    limits.defaults = [{ kind: 'data', value: '45' }]
    await open()
    await click('plans-free')
    expect(text('plans-free-deletes')).toContain('for 45 days is deleted')
  })

  it('says what Free deletes by the limits of now', async () => {
    server.undecided = 2
    await open()
    // Another admin changed them since the page was opened.
    limits = { ...limits, plans: [{ id: 1, limits: [{ kind: 'data', value: '20' }] }] }
    await click('plans-free')
    expect(text('plans-free-deletes')).toContain('nobody touched for 20 days is deleted')
    await press('Cancel')
    // The Limits add-on was turned off.
    limits = null
    await click('plans-free')
    expect([text('plans-decide').includes('with the limits of Free'), one('plans-free-deletes')]).toEqual([true, undefined])
    await press('Cancel')
    over['GET /limits/defaults'] = lost
    await click('plans-free')
    expect([one('plans-decide'), toasts.value[0].message]).toEqual([undefined, 'Nothing was changed: what Free deletes could not be read. Try again.'])
    // They went on to a plan before it was read.
    let answer
    over['GET /limits/defaults'] = () => new Promise((resolve) => { answer = () => resolve(json({ kinds: KINDS, defaults: [], plans: [] })) })
    one('plans-free').click()
    await router.push('/admin/stripe?plan=2')
    answer()
    await settled()
    expect(one('plans-decide')).toBeUndefined()
  })

  it('says it when another admin was faster', async () => {
    server.undecided = 2
    await open()
    server.undecided = 0
    await click('plans-free')
    await click('plans-decide-confirm')
    expect([toasts.value[0].message, toasts.value[0].type]).toEqual(['Another admin has decided already. Nothing was changed.', 'info'])
  })

  it('gives no plan as well', async () => {
    server.undecided = 1
    await open()
    expect(text('plans-undecided')).toContain('It was here before plans were turned on. Everything works for it until you decide.')
    await click('plans-none')
    await click('plans-decide-confirm')
    expect(sent('POST')).toEqual([['POST /stripe/undecided', { free: false, selling: true }]])
    expect(toasts.value[0].message).toBe('1 organization given no plan.')
  })

  it.each([
    [2, 2, 'They worked without a plan while plans were turned off.'],
    [1, 1, 'It worked without a plan while plans were turned off.'],
    [3, 2, 'They came while plans were turned off, or worked without a plan then.'],
  ])('asks about those that worked while it was off: %i, %i of them without a plan before', async (undecided, reopened, says) => {
    Object.assign(server, { undecided, reopened })
    await open()
    expect(text('plans-undecided')).toContain(says)
  })

  it('says that nobody stops working while there is no plan to buy', async () => {
    Object.assign(server, { undecided: 2, plans: [FREE, { ...PRO, state: 'draft' }] })
    await open()
    await click('plans-none')
    expect(text('plans-decide')).toContain('They go on working until you put a plan on sale.')
  })

  it('asks again when it does something else than it said', async () => {
    Object.assign(server, { undecided: 2, plans: [FREE, { ...PRO, state: 'draft' }] })
    await open()
    await click('plans-none')
    // Another admin puts the first plan on sale.
    server.plans = [FREE, PRO]
    over['POST /stripe/undecided'] = refusal(409, 'This has another effect now.')
    await click('plans-decide-confirm')
    expect(sent('POST')).toEqual([['POST /stripe/undecided', { free: false, selling: false }]])
    expect(text('plans-decide')).toMatch(/^They can't work from now on.+This has another effect now\.$/)
    // The plans cannot be read just now: it stays as it was asked.
    over['GET /stripe/plans'] = lost
    await click('plans-decide-confirm')
    expect(sent('POST').at(-1)).toEqual(['POST /stripe/undecided', { free: false, selling: true }])
    expect(text('plans-decide')).toContain('This has another effect now.')
    delete over['GET /stripe/plans']
    server.undecided = 0
    await click('plans-decide-confirm')
    expect([one('plans-decide'), toasts.value[0].message]).toEqual([undefined, 'This has another effect now.'])
  })

  it('says why nobody can subscribe, and stops nobody until then', async () => {
    const lacks = 'app.termsUrl has the address of your terms, but no version.'
    for (const [waiting, then] of [[0, '.'], [1, "; from then on 1 organization without one can't work until it chooses one."], [2, "; from then on 2 organizations without one can't work until they choose one."]]) {
      Object.assign(server, { lacks, waiting, undecided: 3, plans: [FREE, PRO] })
      await open()
      expect(text('plans-lacks')).toContain(`${lacks} Set it under Config and restart the server. Until then nobody needs a plan${then}`)
      app.unmount()
    }
    server.plans = [FREE]
    await open()
    expect(text('plans-lacks')).toContain("; once a plan is on sale too, 2 organizations without one can't work until they choose one.")
    await click('plans-none')
    expect(text('plans-decide')).toContain('once the terms are complete and a plan is on sale. From then on')
    app.unmount()
    server.plans = [FREE, PRO]
    await open('?plan=2')
    expect([one('plan-closes'), !!one('plan-form')]).toEqual([undefined, true])
    app.unmount()
    await open()
    await click('plans-none')
    expect(text('plans-decide')).toContain("They go on working until people can subscribe again, once the terms are complete. From then on they can't work until they choose a plan.")
  })

  it.each([[1, "1 organization without a plan can't work from then on until it chooses one."], [2, "2 organizations without a plan can't work from then on until they choose one."]])('says how many the first plan on sale stops: %i', async (waiting, says) => {
    Object.assign(server, { waiting, plans: [FREE, { ...PRO, state: 'draft' }] })
    await open('?plan=2')
    expect(one('plan-closes')).toBeUndefined()
    await pick('Sale', 'On sale')
    expect(text('plan-closes')).toBe(says)
    await click('plan-save')
    expect(sent('PUT')[0][1]).toMatchObject({ state: 'onSale', warned: waiting })
  })

  it('says why it could not be read, and tries again', async () => {
    over['GET /limits/defaults'] = refusal(400, 'Not so.')
    await open()
    expect([text('plans-error'), one('plan-new')]).toEqual(['Not so.', undefined])
    over['GET /stripe/plans'] = () => new Response('no json', { status: 400 })
    await click('plans-retry')
    expect(text('plans-error')).toBe('Failed to load the plans')
    over = {}
    await click('plans-retry')
    expect([one('plans-error'), all('plan-row').length]).toEqual([undefined, 2])
  })

  it.each([['answers so', () => json({ error: { message: 'internal server error' } }, 503)], ['is not there', lost]])('waits for a server that %s', async (_, away) => {
    over['GET /stripe/plans'] = away
    await open()
    expect(page.textContent).toContain('The server is not available right now')
    over = {}
    await vi.waitFor(() => expect(all('plan-row')).toHaveLength(2), 3000)
  })
})

describe('a new plan', () => {
  it('is stored as a draft once it is saved, and its limits after it', async () => {
    await open()
    await click('plan-new')
    expect([page.querySelector('h1').textContent, field('state'), field('position'), one('plan-copy')]).toEqual(['Plans/New plan', null, null, undefined])
    await type('name', ' Team ')
    await type('description', 'For teams.')
    await type('seatMonth', '30.5')
    await type('agentsIncluded', '20')
    await pick('Machines', 'Number')
    expect(document.activeElement).toBe(field('limit-machines'))
    await type('limit-machines', '7')
    await pick('Data kept', 'Unlimited')
    await save()
    expect(sent('POST')[0][1]).toMatchObject({ id: 0, name: 'Team', state: 'draft', seatMonth: 3050, agentsIncluded: 20, agentsMost: 20 })
    expect(sent('PUT')).toEqual([['PUT /limits/plans/9', { changes: [{ kind: 'machines', value: '7', was: '__DEFAULT__' }, { kind: 'data', value: 'unlimited', was: '__DEFAULT__' }] }]])
    expect([at(), toasts.value[0].message, page.querySelector('h1').textContent]).toEqual(['/admin/stripe?plan=9', 'Draft created.', 'Plans/Team'])
    expect(text('plan-form')).toContain('AgentRQ keeps the plan')
  })

  it('is not made a second time when only its limits could not be saved', async () => {
    await open('?plan=new')
    await type('name', 'Team')
    await pick('Machines', 'Unlimited')
    over['PUT /limits/plans/9'] = refusal(400, 'Not so.')
    await save()
    expect(text('plan-failed')).toBe('The plan is saved, but not its limits. Not so.')
    over = {}
    await save()
    expect([sent('POST').length, sent('PUT').length, at()]).toEqual([1, 2, '/admin/stripe?plan=9'])
  })

  it('goes back to the list when it is not wanted', async () => {
    await open('?plan=new')
    await click('plan-cancel')
    expect([at(), sent('POST')]).toEqual(['/admin/stripe', []])
  })
})

describe('a plan', () => {
  it('can only be saved once something of it differs', async () => {
    await open('?plan=2')
    expect(one('plan-save').disabled).toBe(true)
    await type('trialDays', '14')
    await type('position', '')
    await type('seatYear', '210')
    await type('agentMonth', '2')
    await type('agentYear', '20')
    await type('agentsMost', '600')
    expect(text('plan-form')).toContain('A new price, also a lower one, is for new customers. 3 organizations on this plan keep their price. To change it for them, you have to do it in Stripe, and write to them 30 days before.')
    await pick('Sale', 'Not on sale')
    await save()
    expect(sent('PUT')).toEqual([['PUT /stripe/plans/2', { ...PRO, trialDays: 14, position: 0, seatYear: 21000, agentMonth: 200, agentYear: 2000, agentsMost: 600, state: 'offSale', warned: 0 }]])
    expect(toasts.value[0].message).toBe('Plan saved. It counts from now on.')
    expect(one('plan-save').disabled).toBe(true)
  })

  it('of Free has no price and no sale, and is not copied', async () => {
    await open('?plan=1')
    expect(text('plan-form')).toContain('Only an admin gives this plan.')
    expect(['state', 'trialDays', 'seatMonth', 'agentsMost'].map(field)).toEqual([null, null, null, null])
    expect([one('plan-copy'), one('plan-delete'), one('plan-save').disabled]).toEqual([undefined, undefined, true])
  })

  it('that is a draft can go on sale, and one that Stripe does not have is saved as it is', async () => {
    server.plans = [FREE, { ...PRO, state: 'draft', organizations: 0 }]
    await open('?plan=2')
    expect(document.querySelector('[aria-label="Sale"]').textContent).toBe('DraftOn sale')
    app.unmount()
    server.plans = [FREE, { ...PRO, missing: true }]
    await open('?plan=2')
    expect(text('plan-form')).toContain('Its prices are not in this Stripe account yet')
    await save()
    expect(sent('PUT').map(([c]) => c)).toEqual(['PUT /stripe/plans/2'])
  })

  it('says it quietly when it keeps finished tasks for less time than Free, and refuses nothing', async () => {
    await open('?plan=2')
    expect(one('plan-keeps-less')).toBeUndefined()
    await pick('Data kept', 'Number')
    await type('limit-data', '30')
    expect(text('plan-keeps-less')).toBe('Free keeps them for 365 days, which is longer.')
    expect(errorAt('limit-data')).toBeNull()
  })

  it('has no limits while the Limits add-on is off, and is saved without a question', async () => {
    limits = null
    await open('?plan=2')
    expect([all('plan-limit-row').length, text('plan-form').includes('The Limits add-on is off')]).toEqual([0, true])
    await type('agentsIncluded', '4')
    await save()
    expect(calls.filter(([c]) => c.includes('/limits/')).map(([c]) => c)).toEqual(['GET /limits/defaults', 'GET /limits/defaults'])
    expect(sent('PUT')).toHaveLength(1)
  })

  it('shows what is wrong at its field, whoever found it', async () => {
    await open('?plan=2')
    await type('seatMonth', 'x')
    await save()
    expect([errorAt('seatMonth'), sent('PUT').length]).toEqual(['true', 0])
    await type('seatMonth', '20')
    expect(errorAt('seatMonth')).toBeNull()
    over['PUT /stripe/plans/2'] = refusal(400, 'Another plan has this name.', 'name')
    await type('name', 'Free')
    await save()
    expect([errorAt('name'), text('plan-form').includes('Another plan has this name.')]).toEqual(['true', true])
    over['PUT /stripe/plans/2'] = refusal(400, 'Not so.', 'organizations')
    await save()
    expect(text('plan-failed')).toBe('Not so.')
  })

  it('says it when it was not saved, and is read again when somebody else saved it', async () => {
    await open('?plan=2')
    await type('name', 'Mine')
    over['PUT /stripe/plans/2'] = refusal(500, 'internal server error')
    await save()
    expect([text('plan-failed'), one('plan-reload')]).toEqual(['The server could not confirm the save. Go back to the plans to see what is stored.', undefined])
    over['PUT /stripe/plans/2'] = refusal(409, 'Somebody else changed this plan.')
    await save()
    expect(text('plan-failed')).toBe('Somebody else changed this plan.')
    server.plans = [FREE, { ...PRO, name: 'Theirs' }]
    await click('plan-reload')
    expect(field('name').value).toBe('Theirs')
  })

  it('waits while it is saved, and saves what was typed before', async () => {
    await open('?plan=2')
    await type('name', 'Mine')
    let answered
    over['PUT /stripe/plans/2'] = () => new Promise((r) => { answered = r })
    await save()
    expect(field('limit-machines').matches(':disabled')).toBe(true)
    expect(['plans-back', 'plan-copy', 'plan-cancel', 'plan-save'].map((b) => one(b).disabled)).toEqual([true, true, true, true])
    await type('limit-machines', '99')
    server.plans = [FREE, { ...PRO, name: 'Mine' }]
    answered(json(server))
    await settled()
    expect(sent('PUT').map(([c]) => c)).toEqual(['PUT /stripe/plans/2'])
    expect(one('plans-back').disabled).toBe(false)
  })

  it('goes back to the list when the last organization left Free meanwhile', async () => {
    for (const leaves of [false, true]) {
      server.plans = [FREE, PRO]
      await open('?plan=1')
      await type('description', 'For friends.')
      let answered
      over['PUT /stripe/plans/1'] = () => new Promise((r) => { answered = r })
      await save()
      if (leaves) {
        await router.push('/admin/other')
        await settled()
      }
      server.plans = [PRO]
      answered(json(server))
      await settled()
      expect(toasts.value.at(-1).message).toBe('Free is saved. Nobody has it any more, so it is not listed.')
      expect([at(), all('plan-row').length]).toEqual(leaves ? ['/admin/other', 0] : ['/admin/stripe', 1])
      app.unmount()
      page.remove()
    }
    // Its limits would count for nobody: they are not sent, and that is said.
    server.plans = [FREE, PRO]
    await open('?plan=1')
    await type('description', 'For friends.')
    await pick('Machines', 'Unlimited')
    over['PUT /stripe/plans/1'] = () => { server.plans = [PRO]; return json(server) }
    await save()
    expect(toasts.value.at(-1)).toMatchObject({ message: 'Free is saved, but not its limits. Nobody has it any more, so it is not listed.', type: 'info' })
    expect(sent('PUT').some(([c]) => c.includes('/limits/'))).toBe(false)
  })

  it('says what became of a save when the page was left', async () => {
    const leaves = async (answer) => {
      await open('?plan=2')
      await type('name', 'Mine')
      await type('limit-machines', '5')
      let answered
      over['GET /limits/plans/2/impact?machines=5'] = () => new Promise((r) => { answered = r })
      await save()
      await router.push('/admin/stripe')
      await settled()
      answered(json(answer))
      await settled()
      app.unmount()
      return toasts.value.pop().message
    }
    expect(await leaves(impact)).toBe('Mine: Nothing was saved, as the page was left before you confirmed the lower limits.')
    expect(sent('PUT')).toEqual([])
    expect(await leaves({ organizations: 0, over: {}, all: true })).toBe('Mine is saved.')
    await open()
  })

  it('is saved once, however often the button is pressed', async () => {
    await open('?plan=2')
    await type('name', 'Mine')
    save()
    await save()
    expect(sent('PUT')).toHaveLength(1)
  })
})

describe('when something goes another way', () => {
  it('keeps a limit as it is when its name is clicked', async () => {
    limits.plans[0].limits = [{ kind: 'machines', value: 'unlimited' }]
    await open('?plan=2')
    for (const name of ['machines', 'data']) document.querySelector(`label[for="plan-limit-${name}"]`).click()
    await settled()
    expect([field('limit-machines').value, field('limit-data').value, one('plan-save').disabled]).toEqual(['unlimited', 'default', true])
  })

  it('says of limits alone that they were not saved, and why', async () => {
    await open('?plan=2')
    await type('limit-machines', '20')
    for (const [answer, says] of [
      [refusal(400, 'Not so.'), 'Its limits were not saved. Not so.'],
      [refusal(409, 'Changed by someone else: reload to see it. Nothing was saved.'), 'Its limits were not saved. Someone else changed them: reload to see them.'],
      [refusal(500, 'internal server error'), 'Its limits were not saved. The server could not confirm it. Reload to see what is stored.'],
      [lost, 'Its limits were not saved. The server could not confirm it. Reload to see what is stored.'],
    ]) {
      over['PUT /limits/plans/2'] = answer
      await save()
      expect(text('plan-failed')).toBe(says)
    }
  })

  it('shows the plan that was saved around the form, though its limits were not', async () => {
    await open('?plan=2')
    await type('name', 'Team')
    await type('limit-machines', '20')
    over['PUT /limits/plans/2'] = refusal(400, 'Not so.')
    await save()
    expect([page.querySelector('h1').textContent, field('limit-machines').value]).toEqual(['Plans/Team', '20'])
    await click('plan-copy')
    expect(field('name').value).toBe('Team copy')
  })

  it('reads a new plan by its own address once it is stored', async () => {
    await open('?plan=new')
    await type('name', 'Team')
    await pick('Machines', 'Unlimited')
    over['PUT /limits/plans/9'] = refusal(409, 'Changed by someone else.')
    await save()
    await click('plan-reload')
    expect([at(), field('name').value]).toEqual(['/admin/stripe?plan=9', 'Team'])
  })

  it('stays on the new plan when it was never stored and is read again', async () => {
    await open('?plan=new')
    await type('name', 'Team')
    over['POST /stripe/plans'] = refusal(409, 'Somebody added a plan at the same moment.')
    await save()
    await click('plan-reload')
    expect([at(), field('name').value, sent('GET /stripe/plans').length]).toEqual(['/admin/stripe?plan=new', '', 2])
  })

  it('says what became of a question that was closed before its answer', async () => {
    server.plans = [FREE, { ...PRO, organizations: 0 }]
    await open('?plan=2')
    let answered
    over['DELETE /stripe/plans/2?revision=4'] = () => new Promise((r) => { answered = r })
    await click('plan-delete')
    await press('Delete plan')
    await press('Cancel')
    answered(json({ error: { message: 'internal server error' } }, 500))
    await settled()
    expect([toasts.value[0].message, toasts.value[0].type]).toEqual(['The server could not confirm that the plan is deleted.', 'error'])
  })

  it('closes a question about a plan that is left', async () => {
    server.plans = [FREE, { ...PRO, organizations: 0 }]
    await open('?plan=2')
    await click('plan-delete')
    await router.push('/admin/stripe')
    await settled()
    expect(button('Delete plan')).toBeUndefined()
  })

  it('counts nobody as "at least none"', async () => {
    impact = { organizations: 0, over: {}, all: false }
    await open('?plan=2')
    await type('limit-machines', '5')
    await save()
    expect(text('plan-lower')).toContain('The organizations on Pro could not all be counted. It counts for every one of them at once.')
    expect(text('plan-lower')).not.toContain('At least 0')
  })

  it('says one day where the system keeps for one', async () => {
    limits.defaults = [{ kind: 'data', value: '1' }]
    await open('?plan=2')
    expect(text('plan-form')).toContain('The system default is 1 day.')
  })
})

describe('lower limits of a plan that organizations have', () => {
  const lower = async () => {
    await open('?plan=2')
    await type('agentsIncluded', '4')
    await type('limit-machines', '5')
    await save()
  }

  it('are asked about with whom it concerns, and saved after it', async () => {
    await lower()
    expect(sent('GET /limits/plans')).toEqual([['GET /limits/plans/2/impact?agents=4&machines=5']])
    expect(text('plan-lower')).toContain('3 organizations are on Pro, and it counts for them at once.')
    expect([...one('plan-lower').querySelectorAll('li')].map((l) => [...l.children].map((c) => c.textContent))).toEqual([['Active agent connections: 10 per user to 4 per user', 'None has more'], ['Machines: 10 to 5', '1 has more']])
    expect(text('plan-lower')).toContain('Nothing is stopped or removed.')
    expect(one('plan-deletes')).toBeUndefined()
    await press('Cancel')
    expect([one('plan-lower'), sent('PUT').length, one('plan-form').contains(document.activeElement)]).toEqual([undefined, 0, true])
    await save()
    document.querySelector('[role=dialog] [aria-label=Close]').click()
    await settled()
    expect([one('plan-lower'), sent('PUT').length]).toEqual([undefined, 0])
    await save()
    await click('plan-lower-confirm')
    expect(sent('PUT').map(([c]) => c)).toEqual(['PUT /stripe/plans/2', 'PUT /limits/plans/2'])
  })

  it('can be a copy of the plan instead', async () => {
    await lower()
    await click('plan-lower-copy')
    expect([at(), field('name').value, field('agentsIncluded').value, field('limit-machines').value]).toEqual(['/admin/stripe?plan=new', 'Pro copy', '4', '5'])
    await save()
    expect(sent('PUT').map(([c]) => c)).toEqual(['PUT /limits/plans/9'])
  })

  it('say from when tasks are deleted, and how many', async () => {
    impact = { organizations: 1, over: { machines: 1200 }, all: false }
    limits.defaults = [{ kind: 'data', value: '1' }]
    limits.plans[0].limits.push({ kind: 'data', value: '1000' })
    await open('?plan=2')
    const deletes = async (picked, days, answer) => {
      preview = answer
      await pick('Data kept', picked)
      if (days) await type('limit-data', days)
      await save()
      const says = text('plan-deletes')
      if (one('plan-lower')) await press('Cancel')
      return says
    }
    expect(await deletes('Number', '30', { shorter: true, days: 30, tasks: 4, all: true })).toMatch(/^From .+ on, every finished task that nobody touched for 30 days is deleted, with its messages and files: about 4 tasks now\. A deleted/)
    expect(await deletes('Number', '30', { shorter: true, days: 30, tasks: 1000, all: false })).toContain(': more than 1,000 tasks now.')
    expect(await deletes('Number', '30', { shorter: true, days: 30, tasks: 0, all: true })).toContain('files. None is that old now. A deleted')
    expect(await deletes('Number', '30', { shorter: true, days: 30, tasks: 0, all: false })).toContain('files. How many they are now could not be counted. A deleted')
    expect(await deletes('Default', '', { shorter: true, days: 1, tasks: 0, all: false, plansAway: true })).toMatch(/^Once deleting goes on, every finished task that nobody touched for a day is deleted, with its messages and files\. A deleted/)
    // The system default is another by now than the page has read.
    expect(await deletes('Default', '', { shorter: true, days: 20, tasks: 0, all: true })).toContain('nobody touched for 20 days is deleted')
    await deletes('Number', '30', { shorter: true, days: 30, tasks: 1, all: true })
    await type('limit-machines', '5')
    await save()
    expect(text('plan-lower')).toContain('At least 1 organization is on Pro, and it counts for it at once.')
    expect(text('plan-lower')).toContain('At least 1,200 have more')
    expect(one('plan-lower-confirm').textContent).toBe('Save and delete')
    await press('Cancel')
    await type('limit-machines', '10')
    await deletes('Number', '2000', { shorter: false, tasks: 0, all: false })
    expect(sent('PUT').map(([c]) => c)).toEqual(['PUT /limits/plans/2'])
  })

  it('are not said to concern nobody while not all are counted', async () => {
    impact = { organizations: 3, over: {}, all: false }
    await lower()
    expect(text('plan-lower')).toContain('Not all counted')
  })

  it('are asked about when somebody came to the plan since the page was opened, and else not', async () => {
    server.plans = [FREE, { ...PRO, organizations: 0 }]
    await lower()
    expect(one('plan-lower')).toBeDefined()
    app.unmount()
    impact = { organizations: 0, over: {}, all: true }
    await lower()
    expect([one('plan-lower'), sent('PUT').length]).toEqual([undefined, 2])
  })

  it('on Free offer no copy, and name a system without a number', async () => {
    server.plans = [{ ...FREE, organizations: 2 }]
    limits = { ...limits, defaults: [], plans: [] }
    await open('?plan=1')
    await pick('Machines', 'Number')
    await type('limit-machines', '5')
    await save()
    expect(text('plan-lower')).toContain('Machines: unlimited to 5')
    expect([one('plan-lower-copy'), one('plan-lower-confirm').textContent]).toEqual([undefined, 'Lower for all'])
  })

  it('are not saved when nobody could be counted', async () => {
    over['GET /limits/plans/2/impact?agents=4&machines=5'] = lost
    await lower()
    expect([text('plan-failed'), sent('PUT').length]).toEqual(['Nothing was saved: whom it concerns could not be counted. Try again.', 0])
  })
})

describe('the buttons of a plan', () => {
  it('copy it as a new one', async () => {
    await open('?plan=2')
    expect(one('plan-delete')).toBeUndefined()
    await click('plan-copy')
    expect([at(), field('name').value, field('limit-machines').value]).toEqual(['/admin/stripe?plan=new', 'Pro copy', '10'])
  })

  it('delete one that nobody has', async () => {
    server.plans = [FREE, { ...PRO, organizations: 0 }]
    await open('?plan=2')
    expect(page.textContent).toContain('On sale. Nobody is on it.')
    await click('plan-delete')
    await press('Cancel')
    over['DELETE /stripe/plans/2?revision=4'] = refusal(409, 'Somebody has had this plan.')
    await click('plan-delete')
    await press('Delete plan')
    expect(document.body.textContent).toContain('Somebody has had this plan.')
    over = {}
    await press('Delete plan')
    expect([at(), all('plan-row').length, toasts.value[0].message]).toEqual(['/admin/stripe', 1, 'Plan deleted.'])
  })
})

it('goes to the sign-in once the session has ended, whatever it was doing', async () => {
  const ended = () => json({}, 401)
  server.undecided = 1
  const changed = async (name, value) => { await open('?plan=2'); await type(name, value) }
  for (const [path, act] of [
    ['GET /stripe/plans', () => open()],
    ['GET /limits/defaults', () => open()],
    ['POST /stripe/undecided', async () => { await open(); await click('plans-free'); await click('plans-decide-confirm') }],
    ['GET /stripe/canceled', async () => { await open('?canceled=1') }],
    ['GET /limits/defaults ', async () => { await open(); over['GET /limits/defaults'] = ended; await click('plans-free') }],
    ['POST /stripe/plans', async () => { await open('?plan=new'); await save() }],
    ['PUT /stripe/plans/2', async () => { await changed('name', 'x'); await save() }],
    ['PUT /limits/plans/2', async () => { await changed('limit-machines', '20'); await save() }],
    ['GET /limits/plans/2/impact?machines=1', async () => { await changed('limit-machines', '1'); await save() }],
    ['GET /limits/plans/2/data/preview?value=5', async () => { await open('?plan=2'); await pick('Data kept', 'Number'); await type('limit-data', '5'); await save() }],
  ]) {
    app?.unmount()
    over = { [path]: ended }
    await act()
    expect([path, at()]).toEqual([path, '/admin/login'])
  }
})

it('has help for its settings', () => {
  expect(Object.keys(addOn.adminConfig.help)).toEqual(['stripe', 'stripe.enabled', 'stripe.allowLiveKey', 'stripe.managedPayments', 'stripe.promotionCodes', 'stripe.termsVersion', 'stripe.supportEmail', 'stripe.followUp', 'stripe.followUpReplyTo', 'stripe.followUpCompany', 'stripe.followUpAddress', 'stripe.followUpBcc', 'stripe.followUpAlerts', 'stripe.followUpAlertsTo'])
})
