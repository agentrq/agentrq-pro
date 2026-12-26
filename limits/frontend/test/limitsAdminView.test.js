// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The admins' Limits page: the system defaults, read, added, changed and removed. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import addOn from '../index.js'

const DEFAULTS = '/admin/v1/addons/limits/defaults'
const kinds = [
  { key: 'agents', label: 'Active agents', help: 'Agents on a machine.' },
  { key: 'machines', label: 'Machines', help: 'Machines connected.' },
  { key: 'others', label: 'Others', help: 'All others.' },
]
const { toasts } = useToasts()
const settled = async () => { for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 0)) }
const json = (body, status = 200) => new Response(JSON.stringify(body), { status })

let app, page, router, defaults, calls, answer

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
  calls = []
  answer = null
  toasts.value = []
  vi.stubGlobal('fetch', vi.fn(async (url, init) => serve(url, init)))
})
afterEach(() => {
  app.unmount()
  page.remove()
  vi.unstubAllGlobals()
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
const key = async (name, on = document.activeElement) => {
  const e = new KeyboardEvent('keydown', { key: name, bubbles: true, cancelable: true })
  on.dispatchEvent(e)
  await settled()
  return e
}
const add = async (label) => {
  await click(one('limit-add'))
  await click(all('limit-option').find((o) => o.textContent === label))
}

describe('the Limits page', () => {
  it('says that nothing is limited while no limit is set', async () => {
    await open()
    expect(calls).toEqual(['GET'])
    expect(one('limits-empty').textContent).toContain('No limits')
    expect(one('limits-save').disabled).toBe(true)
    expect(one('limits-cancel').disabled).toBe(true)
  })

  it('shows the limits set, in the order of their kinds, unlimited as an empty field', async () => {
    defaults = [{ kind: 'machines', value: 'unlimited' }, { kind: 'agents', value: '20' }]
    await open()
    expect(rows()).toEqual(['Active agents=20', 'Machines='])
    expect(one('limit-machines').placeholder).toBe('Unlimited')
    expect(one('limits-empty')).toBeUndefined()
  })

  it('adds a limit, which is asked for at once and saved with Save', async () => {
    defaults = [{ kind: 'machines', value: '3' }]
    await open()
    await add('Active agents')
    expect(rows()).toEqual(['Active agents=', 'Machines=3'])
    expect(document.activeElement).toBe(one('limit-agents'))
    expect(calls).toEqual(['GET'])
    await type('agents', ' 7 ')
    await save()
    expect(calls).toEqual(['GET', 'PUT agents 7'])
    expect(rows()).toEqual(['Active agents=7', 'Machines=3'])
    expect(one('limits-save').disabled).toBe(true)
    expect(document.activeElement).toBe(one('limits-panel'))
    expect(toasts.value.map((t) => t.message)).toEqual(['Limits saved. They count from now on.'])
  })

  it('saves only what changed: an emptied field as unlimited, a removed limit as gone', async () => {
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'machines', value: '3' }, { kind: 'others', value: '1' }]
    await open()
    await type('agents', '')
    await click(all('limit-remove')[1])
    expect(document.activeElement).toBe(one('limit-others'))
    await save()
    expect(calls).toEqual(['GET', 'DELETE machines', 'PUT agents unlimited'])
    expect(rows()).toEqual(['Active agents=', 'Others=1'])
  })

  it('keeps the focus in the panel once the last limit is removed, and brings all back with Cancel', async () => {
    defaults = [{ kind: 'agents', value: '20' }]
    await open()
    await click(one('limit-remove'))
    expect(one('limits-empty')).toBeDefined()
    expect(document.activeElement).toBe(one('limits-panel'))
    await click(one('limits-cancel'))
    expect(rows()).toEqual(['Active agents=20'])
    expect(document.activeElement).toBe(one('limits-panel'))
    expect(calls).toEqual(['GET'])
  })

  it.each(['three', '-1', '1.5', '1000001'])('refuses %s at its field, and asks the server nothing', async (value) => {
    defaults = [{ kind: 'agents', value: '20' }, { kind: 'machines', value: '3' }]
    await open()
    await type('machines', value)
    await save()
    expect(calls).toEqual(['GET'])
    const input = one('limit-machines')
    expect(document.activeElement).toBe(input)
    expect(input.getAttribute('aria-invalid')).toBe('true')
    const said = document.getElementById(input.getAttribute('aria-describedby').split(' ')[1])
    expect(said.textContent).toContain('Type a whole number from 0 to 1000000')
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
    expect(rows()).toEqual(['Active agents=5', 'Machines=4'])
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

  it('says it at the top when a limit could not be removed, and keeps the change', async () => {
    defaults = [{ kind: 'agents', value: '20' }]
    await open()
    answer = () => json({ error: { message: 'internal server error' } }, 500)
    await click(one('limit-remove'))
    await save()
    expect(one('limits-error').textContent.trim()).toBe('Failed to remove the limit')
    expect(one('limits-save').disabled).toBe(false)
  })

  it('says that the limits could not be read, and reads them again', async () => {
    answer = () => new Response('<html>', { status: 500 })
    await open()
    expect(one('limits-error').textContent.trim()).toBe('Failed to load the limits')
    expect(one('limit-add').disabled).toBe(true)
    expect(one('limit-add').title).toBe('')
    answer = null
    await click(one('limits-retry'))
    expect(one('limits-error')).toBeUndefined()
    expect(one('limits-empty')).toBeDefined()
  })

  it('waits while the server is away, and shows the limits once it answers', async () => {
    answer = () => json({}, 503)
    await open()
    expect(page.textContent).toContain('The server is not available right now')
    answer = null
    await vi.waitFor(() => expect(one('limits-empty')).toBeDefined(), 3000)
    expect(calls).toEqual(['GET', 'GET'])
  })

  it('goes to the sign-in once the session has ended, whatever it was doing', async () => {
    const signedOut = () => json({}, 401)
    for (const act of [
      async () => { answer = signedOut; await open() },
      async () => { await open(); answer = signedOut; await add('Machines'); await save() },
      async () => { defaults = [{ kind: 'agents', value: '1' }]; await open(); answer = signedOut; await click(one('limit-remove')); await save() },
    ]) {
      app?.unmount()
      answer = null
      await act()
      expect(router.currentRoute.value.path).toBe('/admin/login')
    }
  })
})

describe('its Add button', () => {
  const button = () => one('limit-add')
  const at = () => document.activeElement.textContent

  it('offers only the limits that are not on the page, and none once all are', async () => {
    defaults = [{ kind: 'agents', value: '20' }]
    await open()
    await click(button())
    expect(all('limit-option').map((o) => o.textContent)).toEqual(['Machines', 'Others'])
    await click(all('limit-option')[0])
    await add('Others')
    expect(rows()).toEqual(['Active agents=20', 'Machines=', 'Others='])
    expect(button().disabled).toBe(true)
    expect(button().title).toBe('Every limit is on the page')
    await key('ArrowDown', button())
    expect(one('limit-menu')).toBeUndefined()
  })

  it('works with the keys', async () => {
    await open()
    button().focus()
    await key('x')
    expect(one('limit-menu')).toBeUndefined()
    expect((await key('ArrowDown')).defaultPrevented).toBe(true)
    expect(button().getAttribute('aria-expanded')).toBe('true')
    const seen = [at()]
    for (const k of ['ArrowDown', 'End', 'ArrowDown', 'ArrowUp', 'Home', 'x']) {
      await key(k)
      seen.push(at())
    }
    expect(seen).toEqual(['Active agents', 'Machines', 'Others', 'Active agents', 'Others', 'Active agents', 'Active agents'])
    await key('Escape')
    expect(one('limit-menu')).toBeUndefined()
    expect(document.activeElement).toBe(button())
    await key('ArrowDown')
    await key('Tab')
    expect(one('limit-menu')).toBeUndefined()
  })

  it('closes on a second click, on a click elsewhere and as its button scrolls away', async () => {
    await open()
    await click(button())
    all('limit-option')[1].dispatchEvent(new MouseEvent('mousemove', { bubbles: true }))
    expect(at()).toBe('Machines')
    one('limit-menu').dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
    button().dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
    await settled()
    expect(one('limit-menu')).toBeDefined()
    await click(button())
    expect(one('limit-menu')).toBeUndefined()
    await click(button())
    document.body.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }))
    await settled()
    expect(one('limit-menu')).toBeUndefined()
    // jsdom lays nothing out: the button is out of sight as soon as it scrolls.
    await click(button())
    document.dispatchEvent(new Event('scroll', { bubbles: true }))
    await settled()
    expect(one('limit-menu')).toBeUndefined()
  })
})
