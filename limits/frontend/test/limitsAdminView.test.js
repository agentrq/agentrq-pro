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
const running = { title: 'Agents and machines', help: 'What runs.' }
const KINDS = [
  { key: 'agents', label: 'Active agents', help: 'Agents on a machine.', category: running },
  { key: 'machines', label: 'Machines', help: 'Machines connected.', category: running },
  { key: 'others', label: 'Others', help: 'All others.', category: { title: 'More', help: 'The rest.' } },
].map((k) => ({ ...k, least: 0, deletes: false }))
const days = { key: 'days', label: 'Days', help: 'Days kept.', least: 1, deletes: true, category: { title: 'Data', help: 'What is kept.' } }
const UNCONFIRMED = 'The server could not confirm this was saved. Save again, or press Cancel to see what is stored.'
const { toasts } = useToasts()
const settled = async () => { for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 0)) }
const json = (body, status = 200) => new Response(JSON.stringify(body), { status })

let app, page, router, defaults, kinds, calls, answer

/** The server: what it is asked of the limits, and what it answers. */
function serve(path, init) {
  if (!path.startsWith(DEFAULTS)) return json({}, 404)
  const kind = path.slice(DEFAULTS.length + 1)
  const method = init?.method ?? 'GET'
  calls.push([method, kind, init?.body && JSON.parse(init.body).value].filter(Boolean).join(' '))
  const other = answer?.(method, kind)
  if (other) return other
  if (method !== 'GET') defaults = defaults.filter((d) => d.kind !== kind)
  if (method === 'PUT') defaults = [...defaults, { kind, value: JSON.parse(init.body).value }]
  return json({ defaults, kinds })
}

beforeEach(() => {
  defaults = []
  kinds = KINDS
  calls = []
  answer = null
  toasts.value = []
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
  one('limits-panel').dispatchEvent(new Event('submit', { cancelable: true }))
  await settled()
}
const button = (name) => [...page.querySelectorAll('button')].find((b) => b.textContent.trim() === name)

describe('the Limits page', () => {
  it('shows every limit under its category, in the order of the server, an empty field for each that is not set', async () => {
    defaults = [{ kind: 'others', value: '4' }, { kind: 'machines', value: 'unlimited' }]
    await open()
    expect(calls).toEqual(['GET'])
    expect(all('limit-category').map((c) => [c.querySelector('legend').textContent, c.querySelector('p').textContent, c.querySelectorAll('input').length]))
      .toEqual([['Agents and machines', 'What runs.', 2], ['More', 'The rest.', 1]])
    expect(rows()).toEqual(['Active agents=', 'Machines=', 'Others=4'])
    expect(all('limit-row').map((r) => r.querySelector('input').placeholder)).toEqual(['Unlimited', 'Unlimited', 'Unlimited'])
    expect([...page.querySelectorAll('[data-test=limits-panel] button')].map((b) => [b.textContent, b.disabled])).toEqual([['Cancel', true], ['Save', true]])
  })

  it('saves only what changed: a number is set, an emptied field is no limit', async () => {
    defaults = [{ kind: 'machines', value: '3' }, { kind: 'others', value: '1' }]
    await open()
    await type('agents', ' 7 ')
    await type('machines', '')
    await save()
    expect(calls).toEqual(['GET', 'PUT agents 7', 'DELETE machines'])
    expect(rows()).toEqual(['Active agents=7', 'Machines=', 'Others=1'])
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
    expect(rows()).toEqual(['Active agents=20', 'Machines=', 'Others='])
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
    expect(one('limits-none').textContent).toContain('every new one is refused, for every organization: Machines, Others.')
    await click(all('limits-panel')[0].parentElement.querySelector('.modal-shell button:not([aria-label])'))
    expect(one('limits-none')).toBeUndefined()
    expect(document.activeElement).toBe(one('limit-machines'))
    await type('others', '')
    await save()
    await click(button('Allow none'))
    expect(one('limits-none')).toBeUndefined()
    expect(calls).toEqual(['GET', 'PUT agents 5', 'PUT machines 0'])
    await type('agents', '6')
    await save()
    expect(calls.at(-1)).toBe('PUT agents 6')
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
    const said = document.getElementById(input.getAttribute('aria-describedby').split(' ')[1])
    expect(said.textContent).toBe('Type a whole number from 0 to 1000000 in digits only, or leave it empty for no limit.')
    await type('machines', '4')
    expect(all('field-error')).toEqual([])
  })

  it('shows a refusal of the server at its field, and saves only the rest the next time', async () => {
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'machines', value: '3' }]
    await open()
    answer = (method, kind) => kind === 'machines' && json({ error: { message: 'Not this one.' } }, 400)
    await type('agents', '5')
    await type('machines', '4')
    await save()
    expect(one('field-error').textContent).toBe('Not this one.')
    expect(document.activeElement).toBe(one('limit-machines'))
    answer = null
    await save()
    expect(calls).toEqual(['GET', 'PUT agents 5', 'PUT machines 4', 'PUT machines 4'])
    expect(rows()).toEqual(['Active agents=5', 'Machines=4', 'Others='])
  })

  it('leaves what another admin set in the meantime alone, also when it saves the rest again', async () => {
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'others', value: '1' }]
    await open()
    defaults.push({ kind: 'machines', value: '3' })
    await type('agents', '5')
    await type('others', '2')
    answer = (method, kind) => (kind === 'others' ? json({}, 500) : undefined)
    await save()
    answer = null
    calls = []
    await save()
    expect(calls).toEqual(['PUT others 2'])
    expect(rows()).toEqual(['Active agents=5', 'Machines=3', 'Others=2'])
  })

  it.each([
    [{ tasks: 1234, all: true }, '90', 'From Dec 27, 10:30 AM on, every finished task that nobody touched for 90 days is deleted, with its messages and files. That is about 1,234 tasks now.'],
    [{ tasks: 5000, all: false }, '90', 'That is more than 5,000 tasks now.'],
    [{ tasks: 1, all: true }, '1', 'every finished task that nobody touched for a day is deleted, with its messages and files. That is about 1 task now.'],
    [{ tasks: 0, all: true }, '90', 'That is 0 tasks now.'],
    [{ tasks: 0, all: false }, '90', 'There are too many tasks to count how many that is now.'],
  ])('counts what a shorter time deletes, and saves it only once that is confirmed: %j', async (preview, value, said) => {
    vi.setSystemTime(new Date(2026, 11, 26, 10, 30))
    kinds = [...KINDS, days]
    defaults = [{ kind: 'days', value: '365' }]
    await open()
    await type('days', value)
    await type('machines', '0')
    answer = (method, kind) => (kind.includes('/preview') ? json({ shorter: true, ...preview }) : undefined)
    await save()
    await click(button('Allow none'))
    expect(one('limits-deletes').textContent.replace(/\s+/g, ' ').trim()).toContain(said)
    expect(document.activeElement).toBe(one('limits-deletes'))
    await click(all('limits-panel')[0].parentElement.querySelector('.modal-shell button:not([aria-label])'))
    expect(one('limits-deletes')).toBeUndefined()
    expect(document.activeElement).toBe(one('limit-days'))
    await type('machines', '')
    await save()
    expect(calls.some((c) => c.startsWith('PUT'))).toBe(false)
    await click(button('Save and delete'))
    expect(calls).toEqual(['GET', `GET days/preview?value=${value}`, `GET days/preview?value=${value}`, `PUT days ${value}`])
    expect(one('limits-deletes')).toBeUndefined()
  })

  it('asks for a first number of days, never for a longer time or none', async () => {
    kinds = [...KINDS, days]
    await open()
    answer = (method, kind) => (kind.includes('/preview') ? json({}, 500) : undefined)
    await type('days', '0')
    await save()
    expect(one('field-error').textContent).toContain('from 1 to 1000000')
    await type('days', '30')
    await save()
    expect(one('field-error').textContent).toBe('Nothing was saved: what this deletes could not be counted. Try again.')
    expect(document.activeElement).toBe(one('limit-days'))
    answer = (method, kind) => (kind.includes('/preview') ? json({ shorter: Number(kind.split('=')[1]) < 60, tasks: 0, all: true }) : undefined)
    await save()
    await click(button('Save and delete'))
    for (const value of ['60', '']) {
      await type('days', value)
      await save()
    }
    expect(calls.slice(-4)).toEqual(['PUT days 30', 'GET days/preview?value=60', 'PUT days 60', 'DELETE days'])
  })

  it('locks nothing while it counts, and forgets the count once a field is changed, cancelled or left', async () => {
    kinds = [...KINDS, days]
    await open()
    const ways = [() => type('agents', '4'), () => click(one('limits-cancel')), () => { app.unmount(); return settled() }]
    for (const [i, leave] of ways.entries()) {
      let done
      answer = (method, kind) => (kind.includes('/preview') ? new Promise((r) => { done = () => r(json({ shorter: i === 0, tasks: 3, all: true })) }) : undefined)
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
    defaults = [{ kind: 'days', value: '30' }]
    await type('agents', '4')
    await save()
    expect(one('limit-days-from')).toBeUndefined()
  })

  it('asks by the time the server has now, not by the one the page was read with', async () => {
    kinds = [...KINDS, days]
    defaults = [{ kind: 'days', value: '30' }]
    await open()
    // Another admin made it 365 meanwhile.
    answer = (method, kind) => (kind.includes('/preview') ? json({ shorter: true, tasks: 9, all: true }) : undefined)
    await type('days', '60')
    await save()
    expect(one('limits-deletes').textContent).toContain('about 9 tasks')
    expect(calls.some((c) => c.startsWith('PUT'))).toBe(false)
  })

  it('says it at the field when a limit could not be removed, and keeps the change', async () => {
    defaults = [{ kind: 'agents', value: '20' }]
    await open()
    answer = () => json({ error: { message: 'internal server error' } }, 500)
    await type('agents', '')
    await save()
    expect(one('field-error').textContent).toBe(UNCONFIRMED)
    expect(one('limits-save').disabled).toBe(false)
  })

  it('says what to do when the server is gone, and when it refuses with no reason', async () => {
    await open()
    await type('machines', '1')
    fetch.mockRejectedValueOnce(new TypeError('Failed to fetch'))
    await save()
    expect(one('field-error').textContent).toBe(UNCONFIRMED)
    answer = () => json({ error: 'Not Found' }, 404)
    await save()
    expect(one('field-error').textContent).toBe('Not saved. Reload the page and try again.')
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
    expect(rows()).toEqual(['Active agents=', 'Machines=1', 'Others='])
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
    expect(rows()).toEqual(['Active agents=', 'Machines=1', 'Others='])
    expect(one('limits-cancel').disabled).toBe(true)
  })

  it('still reads again on Cancel when a refusal follows the failed save', async () => {
    await open()
    await type('agents', '1')
    answer = () => json({}, 500)
    await save()
    await type('agents', '')
    await type('machines', '2')
    answer = () => json({ error: { message: 'Not this one.' } }, 400)
    await save()
    await click(one('limits-cancel'))
    expect(calls).toEqual(['GET', 'PUT agents 1', 'PUT machines 2', 'GET'])
  })

  it('says in a notice what failed when the page was left and opened again before the answer', async () => {
    await open()
    await type('machines', '1')
    let go
    fetch.mockImplementationOnce(() => new Promise((resolve) => { go = () => resolve(json({}, 500)) }))
    one('limits-panel').dispatchEvent(new Event('submit', { cancelable: true }))
    await router.push('/elsewhere')
    await router.push('/admin/limits')
    await settled()
    go()
    await settled()
    expect(toasts.value.map((t) => t.message)).toEqual(['Machines: The server could not confirm this was saved. Open Limits to see what is stored.'])
    expect(all('field-error')).toEqual([])
  })

  it('clears the error of a field once it is saved, though the next one is refused', async () => {
    await open()
    await type('agents', '5')
    await type('machines', '4')
    answer = (method, kind) => (kind === 'agents' ? json({}, 500) : undefined)
    await save()
    answer = (method, kind) => (kind === 'machines' ? json({}, 500) : undefined)
    await save()
    expect(all('limit-row').map((r) => r.querySelectorAll('[data-test=field-error]').length)).toEqual([0, 1, 0])
  })

  it('reads the limits again on Cancel when a failed save may have been stored', async () => {
    await open()
    await type('machines', '1')
    answer = (method) => { if (method === 'PUT') { defaults = [{ kind: 'machines', value: '1' }]; return json({}, 500) } }
    await save()
    await click(one('limits-cancel'))
    expect(calls).toEqual(['GET', 'PUT machines 1', 'GET'])
    expect(rows()).toEqual(['Active agents=', 'Machines=1', 'Others='])
    expect(document.activeElement).toBe(one('limits-panel'))
  })

  it('says in a notice what was not saved, once the page is left', async () => {
    await open()
    await type('machines', '1')
    for (const [status, said] of [[500, 'Machines: The server could not confirm this was saved. Open Limits to see what is stored.'], [200, 'Limits saved. They count from now on.']]) {
      let go
      fetch.mockImplementationOnce(() => new Promise((resolve) => { go = () => resolve(json({ defaults, kinds }, status)) }))
      one('limits-panel').dispatchEvent(new Event('submit', { cancelable: true }))
      await router.push('/elsewhere')
      go()
      await settled()
      expect(toasts.value.map((t) => t.message)).toEqual([said])
      toasts.value = []
      await router.push('/admin/limits')
      await settled()
      await type('machines', '2')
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
      async () => { defaults = [{ kind: 'agents', value: '1' }]; await open(); answer = signedOut; await type('agents', ''); await save() },
      async () => { kinds = [...KINDS, days]; await open(); answer = signedOut; await type('days', '3'); await save() },
    ]) {
      app?.unmount()
      answer = null
      await act()
      expect(router.currentRoute.value.path).toBe('/admin/login')
    }
  })
})
