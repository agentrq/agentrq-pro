// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The admins' Limits page: every limit by its category, read, set, changed and emptied. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import addOn from '../index.js'

const DEFAULTS = '/admin/v1/addons/limits/defaults'
const running = { title: 'Agent connections and machines', help: 'What runs.' }
const KINDS = [
  { key: 'agents', label: 'Active agent connections', help: 'Agents on a machine.', category: running },
  { key: 'machines', label: 'Machines', help: 'Machines connected.', category: running },
  { key: 'others', label: 'Others', help: 'All others.', category: { title: 'More', help: 'The rest.' } },
].map((k) => ({ ...k, least: 0, deletes: false }))
const days = { key: 'days', label: 'Days', help: 'Days kept.', unit: 'days', least: 1, deletes: true, category: { title: 'Data', help: 'What is kept.' } }
const UNCONFIRMED = 'The server could not confirm the save. Save again, or press Cancel to see what is stored.'
const CHANGED = 'Changed by someone else: reload to see it. Nothing was saved.'
const { toasts } = useToasts()
const settled = async () => { for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 0)) }
const json = (body, status = 200) => new Response(JSON.stringify(body), { status })

// preview answers what a number of days deletes.
let app, page, router, defaults, kinds, plans, plansAway, calls, answer, preview

/** The server: what it is asked of the limits, and what it answers. */
function serve(path, init) {
  if (!path.startsWith(DEFAULTS)) return json({}, 404)
  if (path.includes('/preview')) {
    calls.push(`GET ${path.slice(DEFAULTS.length + 1)}`)
    return preview(Number(path.split('=')[1]))
  }
  const method = init?.method ?? 'GET'
  const changes = init?.body ? JSON.parse(init.body).changes : []
  calls.push([method, ...changes.map((c) => `${c.kind} ${c.was}>${c.value}`)].join(' '))
  const other = answer?.(method, changes)
  if (other) return other
  const at = (kind) => defaults.find((d) => d.kind === kind)?.value ?? 'unlimited'
  const stale = changes.filter((c) => at(c.kind) !== c.was && at(c.kind) !== c.value).map((c) => c.kind)
  if (stale.length) return json({ error: { message: CHANGED }, conflict: true, kinds: stale }, 409)
  for (const { kind, value } of changes) {
    defaults = [...defaults.filter((d) => d.kind !== kind), ...(value === 'unlimited' ? [] : [{ kind, value: String(Number(value)) }])]
  }
  return json({ defaults, kinds, plans, plansAway })
}

beforeEach(() => {
  defaults = []
  kinds = KINDS
  plans = plansAway = undefined
  calls = []
  preview = () => json({ shorter: true, tasks: 3, all: true })
  answer = null
  toasts.value = []
  // jsdom has no layout, and so no scrolling.
  Element.prototype.scrollIntoView = vi.fn()
  vi.stubGlobal('fetch', vi.fn(async (url, init) => serve(url, init)))
})
afterEach(() => {
  app.unmount()
  page.remove()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

async function open() {
  const { default: component } = await addOn.adminPage.component()
  router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/admin/limits', component }, { path: '/:rest(.*)', component: { render: () => h('p', 'elsewhere') } }],
  })
  await router.push('/admin/limits')
  page = document.createElement('div')
  document.body.append(page)
  app = createApp({ render: () => h(RouterView) })
  app.use(router)
  app.mount(page)
  await settled()
}
const all = (name) => [...page.querySelectorAll(`[data-test="${name}"]`)]
const one = (name) => all(name)[0]
const rows = () => all('limit-row').map((r) => `${r.querySelector('label').textContent}=${r.querySelector('input').value}`)
const click = async (el) => { el.click(); await settled() }
const type = async (kind, value) => {
  const input = one(`limit-${kind}`)
  input.value = value
  input.dispatchEvent(new Event('input'))
  await settled()
}
const save = async () => {
  one('limits-panel').querySelector('form').dispatchEvent(new Event('submit', { cancelable: true }))
  await settled()
}
const said = () => one('limits-failed')?.textContent
const button = (name) => [...page.querySelectorAll('button')].find((b) => b.textContent.trim() === name)

describe('the Limits page', () => {
  it('shows every limit under its category, in the order of the server, an empty field for each that is not set', async () => {
    defaults = [{ kind: 'others', value: '4' }, { kind: 'machines', value: 'unlimited' }]
    await open()
    expect(calls).toEqual(['GET'])
    expect(all('limit-category').map((c) => [c.querySelector('legend').textContent, c.querySelector('p').textContent, c.querySelectorAll('input').length]))
      .toEqual([['Agent connections and machines', 'What runs.', 2], ['More', 'The rest.', 1]])
    expect(rows()).toEqual(['Active agent connections=', 'Machines=', 'Others=4'])
    expect(one('limits-plans')).toBeUndefined()
    expect(all('limit-row').map((r) => r.querySelector('input').placeholder)).toEqual(['Unlimited', 'Unlimited', 'Unlimited'])
    expect([...page.querySelectorAll('[data-test=limits-panel] button')].map((b) => [b.textContent, b.disabled])).toEqual([['Cancel', true], ['Save', true]])
  })

  it('shows what each plan says beside the default, and only to read', async () => {
    kinds = [...KINDS, days]
    plans = [
      { id: 1, name: 'Free', agentsIncluded: 0, limits: [{ kind: 'agents', value: '__DEFAULT__' }, { kind: 'machines', value: '1' }, { kind: 'days', value: '30' }] },
      { id: 2, name: 'Pro', agentsIncluded: 1000, limits: [{ kind: 'machines', value: 'unlimited' }, { kind: 'others', value: '2000' }] },
    ]
    await open()
    const cells = () => all('limit-row').map((r) => [...r.querySelectorAll('[data-test=plan-limit]')].map((c) => [...c.children].map((e) => e.textContent).join(' ')))
    expect(one('limits-plans').querySelector('a').getAttribute('href')).toBe('/admin/stripe')
    expect(cells()).toEqual([['Free Default', 'Pro 1,000 per user'], ['Free 1', 'Pro Unlimited'], ['Free Default', 'Pro 2,000'], ['Free 30 days', 'Pro Default']])
    expect(all('plan-names').map((n) => n.textContent)).toEqual(Array(3).fill('System defaultFreePro'))
    // A long name of a plan wraps: cut off, only a mouse could read it.
    for (const name of page.querySelectorAll('[data-test=plan-names] span, [data-test=plan-limit] dt')) expect(name.classList.contains('truncate')).toBe(false)
    expect(all('limits-panel')[0].textContent).toContain('These hold for each user without a plan, and wherever a plan says Default,')
    expect(page.querySelectorAll('input')).toHaveLength(4)
    await type('machines', '0')
    await save()
    expect(one('limits-none').textContent).toContain('for everyone whose plan has no number of its own: Machines.')
    await click(button('Allow none'))
    expect(cells()[1]).toEqual(['Free 1', 'Pro Unlimited'])
    // Who has a number of their own is not the default's.
    await type('days', '30')
    await save()
    expect(one('limits-deletes').textContent).toContain('This is for users without a plan, and those whose plan says Default.')
  })

  it('says one day of a plan that keeps for one', async () => {
    kinds = [...KINDS, days]
    plans = [{ id: 1, name: 'Free', agentsIncluded: 0, limits: [{ kind: 'days', value: '1' }] }]
    await open()
    expect(all('limit-row').at(-1).querySelector('[data-test=plan-limit] dd').textContent).toBe('1 day')
  })

  it('saves only what changed, in one request: a number is set, an emptied field is no limit', async () => {
    defaults = [{ kind: 'machines', value: '3' }, { kind: 'others', value: '1' }]
    await open()
    await type('agents', ' 7 ')
    await type('machines', '')
    await save()
    expect(calls).toEqual(['GET', 'PUT agents unlimited>7 machines 3>unlimited'])
    expect(rows()).toEqual(['Active agent connections=7', 'Machines=', 'Others=1'])
    expect(one('limits-save').disabled).toBe(true)
    expect(document.activeElement).toBe(one('limits-panel'))
    expect(toasts.value.map((t) => t.message)).toEqual(['Limits saved. They count from now on.'])
  })

  it('brings all back with Cancel, and asks the server nothing', async () => {
    defaults = [{ kind: 'agents', value: '20' }]
    await open()
    await type('agents', 'x')
    await type('machines', '3')
    await save()
    await click(one('limits-cancel'))
    expect(rows()).toEqual(['Active agent connections=20', 'Machines=', 'Others='])
    expect(all('field-error')).toEqual([])
    expect(document.activeElement).toBe(one('limits-panel'))
    expect(calls).toEqual(['GET'])
  })

  it('asks before it saves a 0, which allows none, and never again once it is saved', async () => {
    defaults = [{ kind: 'agents', value: '20' }]
    await open()
    await type('agents', '5')
    await type('machines', '0')
    await type('others', '00')
    await save()
    expect(calls).toEqual(['GET'])
    expect(document.activeElement).toBe(one('limits-none'))
    expect(one('limits-none').textContent).toContain('every new one is refused, for everyone: Machines, Others.')
    await click(all('limits-panel')[0].parentElement.querySelector('.modal-shell button:not([aria-label])'))
    expect(one('limits-none')).toBeUndefined()
    expect(document.activeElement).toBe(one('limit-machines'))
    await type('others', '')
    await save()
    await click(button('Allow none'))
    expect(one('limits-none')).toBeUndefined()
    expect(calls).toEqual(['GET', 'PUT agents 20>5 machines unlimited>0'])
    await type('agents', '6')
    await save()
    expect(calls.at(-1)).toBe('PUT agents 5>6')
  })

  it.each(['three', '-1', '1.5', '1,000', '1000001'])('refuses %s at its field, and asks the server nothing', async (value) => {
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'machines', value: '3' }]
    await open()
    await type('machines', value)
    await save()
    expect(calls).toEqual(['GET'])
    const input = one('limit-machines')
    expect(document.activeElement).toBe(input)
    expect(input.getAttribute('aria-invalid')).toBe('true')
    const said = document.getElementById(input.getAttribute('aria-describedby').split(' ')[0])
    expect(said.textContent).toBe('Type a whole number from 0 to 1000000 in digits only, or leave it empty for no limit.')
    await type('machines', '4')
    expect(all('field-error')).toEqual([])
  })

  it('says at each field what is wrong with it once it is left, and links to all of them beside Save', async () => {
    kinds = [...KINDS, days]
    await open()
    await type('machines', 'x')
    expect(all('field-error'), 'nothing is red while somebody types').toEqual([])
    one('limit-machines').dispatchEvent(new Event('change'))
    await settled()
    expect(all('field-error')).toHaveLength(1)
    await type('days', '0')
    await save()
    expect(calls).toEqual(['GET'])
    expect(all('field-error')).toHaveLength(2)
    expect(document.activeElement).toBe(one('limit-machines'))
    expect(one('wrong-fields').textContent.trim()).toBe('Check: Machines, Days')
    await click(one('wrong-fields').querySelectorAll('a')[1])
    expect(document.activeElement).toBe(one('limit-days'))
    await type('days', '30')
    expect(one('wrong-fields').textContent.trim()).toBe('Check: Machines')
  })

  it('says a refusal of the server beside Save, and keeps what is typed', async () => {
    await open()
    answer = () => json({ error: { message: 'There is no such limit.' } }, 404)
    await type('machines', '4')
    await save()
    expect(said()).toBe('There is no such limit.')
    expect(document.activeElement).toBe(one('limit-machines'))
    expect(rows()).toEqual(['Active agent connections=', 'Machines=4', 'Others='])
    answer = () => json({ error: 'Not Found' }, 404)
    await save()
    expect(said()).toBe('Not saved. Reload the page and try again.')
    answer = null
    await save()
    expect(said()).toBeUndefined()
  })

  it.each([
    [{ tasks: 1234, all: true }, '90', 'From Dec 27, 10:30 AM on, every finished task that nobody touched for 90 days is deleted, with its messages and files. That is about 1,234 tasks now.'],
    [{ tasks: 5000, all: false }, '90', 'That is more than 5,000 tasks now.'],
    [{ tasks: 1, all: true }, '1', 'every finished task that nobody touched for a day is deleted, with its messages and files. That is about 1 task now.'],
    [{ tasks: 0, all: true }, '90', 'That is 0 tasks now.'],
    [{ tasks: 0, all: false }, '90', 'There are too many tasks to count how many that is now.'],
  ])('counts what a shorter time deletes, and saves it only once that is confirmed: %j', async (counted, value, words) => {
    vi.setSystemTime(new Date(2026, 11, 26, 10, 30))
    kinds = [...KINDS, days]
    defaults = [{ kind: 'days', value: '365' }]
    await open()
    await type('days', value)
    await type('machines', '0')
    preview = () => json({ shorter: true, ...counted })
    await save()
    await click(button('Allow none'))
    expect(one('limits-deletes').textContent.replace(/\s+/g, ' ').trim()).toContain(words)
    expect(document.activeElement).toBe(one('limits-deletes'))
    await click(all('limits-panel')[0].parentElement.querySelector('.modal-shell button:not([aria-label])'))
    expect(one('limits-deletes')).toBeUndefined()
    expect(document.activeElement).toBe(one('limit-days'))
    await type('machines', '')
    await save()
    expect(calls.some((c) => c.startsWith('PUT'))).toBe(false)
    await click(button('Save and delete'))
    expect(calls).toEqual(['GET', `GET days/preview?value=${value}`, `GET days/preview?value=${value}`, `PUT days 365>${value}`])
    expect(one('limits-deletes')).toBeUndefined()
  })

  it('asks for a first number of days, never for a longer time or none', async () => {
    kinds = [...KINDS, days]
    await open()
    preview = () => json({}, 500)
    await type('days', '0')
    await save()
    expect(one('field-error').textContent).toContain('from 1 to 1000000')
    await type('days', '30')
    await save()
    expect(one('field-error').textContent).toBe('Nothing was saved: what this deletes could not be counted. Try again.')
    expect(document.activeElement).toBe(one('limit-days'))
    preview = (value) => json({ shorter: value < 60, tasks: 0, all: true })
    await save()
    // The failure said of the last try is not said of this one.
    expect(one('field-error')).toBeUndefined()
    await click(button('Save and delete'))
    for (const value of ['60', '']) {
      await type('days', value)
      await save()
    }
    expect(calls.slice(-4)).toEqual(['PUT days unlimited>30', 'GET days/preview?value=60', 'PUT days 30>60', 'PUT days 60>unlimited'])
  })

  it('locks nothing while it counts, and forgets the count once a field is changed, cancelled or left', async () => {
    kinds = [...KINDS, days]
    await open()
    const ways = [() => type('agents', '4'), () => click(one('limits-cancel')), () => { app.unmount(); return settled() }]
    for (const [i, leave] of ways.entries()) {
      let done
      preview = () => new Promise((r) => { done = () => r(json({ shorter: i === 0, tasks: 3, all: true })) })
      await type('days', `${30 + i}`)
      await save()
      expect(one('limits-save').textContent).toBe('Counting…')
      expect([one('limits-save').disabled, one('limit-days').disabled, one('limits-cancel').disabled]).toEqual([true, false, false])
      await leave()
      if (i < 2) expect(one('limits-save').textContent).toBe('Save')
      done()
      await settled()
      expect(one('limits-deletes')).toBeUndefined()
    }
    expect(calls.some((c) => c.startsWith('PUT'))).toBe(false)
  })

  it('says from when a number deletes, as long as that is to come', async () => {
    kinds = [...KINDS, days]
    defaults = [{ kind: 'days', value: '30', deletesFrom: new Date(2026, 11, 27, 9, 5).toISOString() }]
    await open()
    expect(one('limit-days-from').textContent).toBe('Deletes from Dec 27, 09:05 AM on. Change it until then, and nothing is lost.')
    expect(one('limit-days').getAttribute('aria-describedby').split(' ').map((id) => document.getElementById(id).textContent.trim()))
      .toEqual(['Days kept.', one('limit-days-from').textContent, 'days'])
    defaults = [{ kind: 'days', value: '30' }]
    await type('agents', '4')
    await save()
    expect(one('limit-days-from')).toBeUndefined()
  })

  it('says that nothing is deleted while only another add-on knows the plans', async () => {
    kinds = [...KINDS, days]
    plansAway = true
    defaults = [{ kind: 'agents', value: '2' }]
    await open()
    expect(one('limit-days-from')).toBeUndefined()
    defaults = [{ kind: 'days', value: '365', deletesFrom: new Date(2026, 11, 27).toISOString() }]
    app.unmount()
    page.remove()
    await open()
    expect(one('limit-days-from').textContent).toBe('Nothing is deleted while the Stripe add-on is off, as only it knows which plan an organization has.')
    preview = () => json({ shorter: true, tasks: 0, all: false, plansAway: true })
    for (const [value, words] of [['1', 'a day'], ['90', '90 days']]) {
      await type('days', value)
      await save()
      expect(one('limits-deletes').textContent).toContain(`Once it is on again, every finished task that nobody touched for ${words} is deleted, with its messages and files.`)
      expect(one('limits-deletes').textContent).not.toMatch(/From |too many/)
      if (value === '1') await click(all('limits-panel')[0].parentElement.querySelector('.modal-shell button:not([aria-label])'))
    }
    await click([...document.querySelectorAll('.modal-shell button')].find((b) => b.textContent.trim() === 'Save'))
    expect(calls.at(-1)).toBe('PUT days 365>90')
  })

  it('asks by the time the server has now, and still stores nothing over a change of another admin', async () => {
    kinds = [...KINDS, days]
    defaults = [{ kind: 'days', value: '30' }]
    await open()
    defaults = [{ kind: 'days', value: '365' }]
    await type('days', '60')
    await save()
    expect(one('limits-deletes').textContent).toContain('about 3 tasks')
    await click(button('Save and delete'))
    expect(defaults).toEqual([{ kind: 'days', value: '365' }])
    expect(one('field-error').textContent).toBe(CHANGED)
    await click(one('limit-days-reload'))
    expect(one('limit-days').value).toBe('365')
  })

  it('stores nothing over what another admin changed, and says it at that field', async () => {
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'machines', value: '3' }]
    await open()
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'machines', value: '50' }]
    await type('agents', '5')
    await type('machines', '1')
    await save()
    expect(defaults).toEqual([{ kind: 'agents', value: '20' }, { kind: 'machines', value: '50' }])
    expect(all('field-error').map((e) => e.textContent)).toEqual([CHANGED])
    expect(document.activeElement).toBe(one('limit-machines'))
    expect(Element.prototype.scrollIntoView.mock.contexts.at(-1)).toBe(all('limit-row')[1])
    expect(rows()).toEqual(['Active agent connections=5', 'Machines=1', 'Others='])
    expect(toasts.value).toEqual([])
    // Saving again overwrites nothing either.
    await save()
    expect(defaults.find((d) => d.kind === 'machines').value).toBe('50')

    await click(one('limit-machines-reload'))
    expect(rows()).toEqual(['Active agent connections=5', 'Machines=50', 'Others='])
    expect(all('field-error')).toEqual([])
    expect(one('limit-machines-reload')).toBeUndefined()
    expect(document.activeElement).toBe(one('limit-machines'))
    await save()
    expect(calls.at(-1)).toBe('PUT agents 20>5')
    expect(toasts.value.map((t) => t.message)).toEqual(['Limits saved. They count from now on.'])
  })

  it('keeps what is typed over its old value, so a change to that too is refused', async () => {
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'machines', value: '3' }]
    await open()
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'machines', value: '50' }]
    await type('agents', '5')
    await type('machines', '1')
    await save()
    // Changed too, after the save was refused and before the reload.
    defaults = [{ kind: 'agents', value: '21' }, { kind: 'machines', value: '50' }, { kind: 'others', value: '2' }]
    await click(one('limit-machines-reload'))
    expect(rows()).toEqual(['Active agent connections=5', 'Machines=50', 'Others=2'])
    await save()
    expect(all('field-error').map((e) => e.textContent)).toEqual([CHANGED])
    expect(one('limit-agents-reload')).toBeDefined()
    expect(defaults.find((d) => d.kind === 'agents').value).toBe('21')
    // Cancel shows what is stored, never what the page had read before.
    await click(one('limits-cancel'))
    expect(rows()).toEqual(['Active agent connections=21', 'Machines=50', 'Others=2'])
  })

  it('takes a field typed in again after its refusal as typed, not as read', async () => {
    defaults = [{ kind: 'machines', value: '3' }]
    await open()
    defaults = [{ kind: 'machines', value: '50' }]
    await type('machines', '1')
    await type('agents', '2')
    await save()
    await type('machines', '7')
    expect(one('limit-machines-reload')).toBeUndefined()
    await save()
    await type('agents', 'x')
    const press = new MouseEvent('mousedown', { bubbles: true, cancelable: true })
    one('limit-machines-reload').dispatchEvent(press)
    expect(press.defaultPrevented, 'the focus stays in Active agent connections, whose error would move Reload').toBe(true)
    await click(one('limit-machines-reload'))
    expect(rows()).toEqual(['Active agent connections=x', 'Machines=50', 'Others='])
  })

  it('says that the reload failed, and offers it again', async () => {
    await open()
    defaults = [{ kind: 'machines', value: '50' }]
    await type('machines', '1')
    await save()
    answer = () => json({}, 500)
    await click(one('limit-machines-reload'))
    expect(one('field-error').textContent).toBe('Reloading failed. Try again.')
    expect(document.activeElement).toBe(one('limit-machines'))
    answer = null
    await click(one('limit-machines-reload'))
    expect(rows()).toEqual(['Active agent connections=', 'Machines=50', 'Others='])
  })

  it('says nothing of a reload once the page is left', async () => {
    await open()
    defaults = [{ kind: 'machines', value: '50' }]
    await type('machines', '1')
    await save()
    let go
    fetch.mockImplementationOnce(() => new Promise((resolve) => { go = () => resolve(json({ defaults, kinds })) }))
    one('limit-machines-reload').click()
    await router.push('/elsewhere')
    go()
    await settled()
    expect(toasts.value).toEqual([])
  })

  it('says what to do when the server fails or is gone, and keeps the changes', async () => {
    defaults = [{ kind: 'agents', value: '20' }]
    await open()
    await type('agents', '')
    answer = () => json({ error: { message: 'internal server error' } }, 500)
    await save()
    expect(said()).toBe(UNCONFIRMED)
    expect(one('limits-save').disabled).toBe(false)
    answer = null
    fetch.mockRejectedValueOnce(new TypeError('Failed to fetch'))
    await save()
    expect(said()).toBe(UNCONFIRMED)
    expect(document.activeElement).toBe(one('limit-agents'))
    await save()
    expect(said()).toBeUndefined()
    expect(rows()).toEqual(['Active agent connections=', 'Machines=', 'Others='])
  })

  it('says what is typed wrong after a failed save, and no more that it failed', async () => {
    await open()
    await type('agents', '4')
    answer = () => json({}, 500)
    await save()
    expect(said()).toBe(UNCONFIRMED)
    await type('machines', 'x')
    one('limit-machines').dispatchEvent(new Event('change'))
    await settled()
    expect(one('wrong-fields').textContent.trim(), 'beside the failure').toBe('Check: Machines')
    await save()
    expect(said()).toBeUndefined()
    expect(one('wrong-fields').textContent.trim()).toBe('Check: Machines')
    expect(one('field-error').getAttribute('role')).toBe('alert')
    expect(calls.filter((c) => c.startsWith('PUT'))).toHaveLength(1)
  })

  it('saves again what was stored though its answer never came', async () => {
    await open()
    await type('machines', '1')
    answer = () => { defaults = [{ kind: 'machines', value: '1' }]; return json({}, 500) }
    await save()
    answer = null
    await save()
    expect(all('field-error')).toEqual([])
    expect(toasts.value.map((t) => t.message)).toEqual(['Limits saved. They count from now on.'])
  })

  it('reads the limits again on Cancel when a failed save may have been stored', async () => {
    await open()
    await type('machines', '1')
    answer = (method) => { if (method === 'PUT') { defaults = [{ kind: 'machines', value: '1' }]; return json({}, 500) } }
    await save()
    await click(one('limits-cancel'))
    expect(calls).toEqual(['GET', 'PUT machines unlimited>1', 'GET'])
    expect(rows()).toEqual(['Active agent connections=', 'Machines=1', 'Others='])
    expect(document.activeElement).toBe(one('limits-panel'))
    expect(said()).toBeUndefined()
  })

  it('shows Try again, never old values, when Cancel cannot read what may have been saved', async () => {
    await open()
    await type('machines', '1')
    answer = () => json({}, 500)
    await save()
    await click(one('limits-cancel'))
    expect(one('limits-panel')).toBeUndefined()
    expect(document.activeElement).toBe(one('limits-retry'))
    await click(one('limits-retry'))
    expect(document.activeElement).toBe(one('limits-retry'))
    answer = null
    defaults = [{ kind: 'machines', value: '1' }]
    await click(one('limits-retry'))
    expect(rows()).toEqual(['Active agent connections=', 'Machines=1', 'Others='])
    expect(document.activeElement).toBe(one('limits-panel'))
    expect(one('limits-error')).toBeUndefined()
  })

  it('keeps Cancel to read again when the old value is typed back after a failed save', async () => {
    await open()
    await type('machines', '1')
    answer = (method) => { if (method === 'PUT') { defaults = [{ kind: 'machines', value: '1' }]; return json({}, 500) } }
    await save()
    await type('machines', '')
    expect(one('limits-save').disabled).toBe(true)
    expect(one('limits-cancel').disabled).toBe(false)
    await click(one('limits-cancel'))
    expect(rows()).toEqual(['Active agent connections=', 'Machines=1', 'Others='])
    expect(one('limits-cancel').disabled).toBe(true)
  })

  it('says in a notice what happened to a save, once the page is left', async () => {
    await open()
    await type('machines', '1')
    for (const [status, body, told] of [
      [500, {}, 'Limits: The server could not confirm the save. Open Limits to see what is stored.'],
      [409, { error: { message: CHANGED }, conflict: true, kinds: ['machines'] }, `Machines: ${CHANGED}`],
      [404, { error: { message: 'There is no such limit.' } }, 'Limits: There is no such limit.'],
      [200, { defaults: [], kinds }, 'Limits saved. They count from now on.'],
    ]) {
      let go
      fetch.mockImplementationOnce(() => new Promise((resolve) => { go = () => resolve(json(body, status)) }))
      one('limits-panel').querySelector('form').dispatchEvent(new Event('submit', { cancelable: true }))
      // Left, and opened again before the answer: the new page's fields are not this one's.
      await router.push('/elsewhere')
      await router.push('/admin/limits')
      await settled()
      go()
      await settled()
      expect(toasts.value.map((t) => t.message)).toEqual([told])
      expect(all('field-error')).toEqual([])
      toasts.value = []
      await type('machines', '1')
    }
  })

  it('says that the limits could not be read, and reads them again', async () => {
    answer = () => new Response('<html>', { status: 500 })
    await open()
    expect(one('limits-error').textContent.trim()).toBe('Failed to load the limits')
    expect(one('limits-panel')).toBeUndefined()
    answer = null
    await click(one('limits-retry'))
    expect(one('limits-error')).toBeUndefined()
    expect(rows()).toHaveLength(3)
  })

  it('waits while the server is away, and shows the limits once it answers', async () => {
    answer = () => json({}, 503)
    await open()
    expect(page.textContent).toContain('The server is not available right now')
    answer = null
    await vi.waitFor(() => expect(rows()).toHaveLength(3), 3000)
    expect(calls).toEqual(['GET', 'GET'])
  })

  it('goes to the sign-in once the session has ended, whatever it was doing', async () => {
    const signedOut = () => json({}, 401)
    for (const act of [
      async () => { answer = signedOut; await open() },
      async () => { await open(); answer = signedOut; await type('machines', '2'); await save() },
      async () => { kinds = [...KINDS, days]; await open(); preview = signedOut; await type('days', '3'); await save() },
      async () => {
        await open()
        defaults = [{ kind: 'machines', value: '50' }]
        await type('machines', '2')
        await save()
        answer = signedOut
        await click(one('limit-machines-reload'))
        defaults = []
      },
      async () => { defaults = [{ kind: 'agents', value: '1' }]; await open(); answer = signedOut; await type('agents', ''); await save() },
    ]) {
      app?.unmount()
      answer = null
      await act()
      expect(router.currentRoute.value.path).toBe('/admin/login')
    }
  })
})
