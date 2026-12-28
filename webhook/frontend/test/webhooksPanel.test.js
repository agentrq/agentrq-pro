// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * The Webhooks tab: the list and its empty state, a webhook's page on the
 * route, the form to add or edit one, and a fork shown its parent's.
 */

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { createApp, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

const api = vi.hoisted(() => ({
  listWebhooks: vi.fn(),
  fetchWebhookEventTypes: vi.fn(),
  createWebhook: vi.fn(),
  updateWebhook: vi.fn(),
  getWebhook: vi.fn(),
  deleteWebhook: vi.fn(),
  revealWebhookSecret: vi.fn(),
  rotateWebhookSecret: vi.fn(),
  testWebhook: vi.fn(),
  fetchWebhookDeliveries: vi.fn(),
}))
vi.mock('../api', () => api)

const { default: WebhooksPanel } = await import('../components/WebhooksPanel.vue')
const { toasts } = (await import('../../../agentrq/frontend/src/composables/useToasts')).useToasts()

const settle = () => new Promise((r) => setTimeout(r, 0))
const flush = async () => { for (let i = 0; i < 6; i++) await settle() }
const q = (el, t) => el.querySelector(`[data-test="${t}"]`)
const qa = (el, t) => [...el.querySelectorAll(`[data-test="${t}"]`)]
const text = (el) => el.textContent.replace(/\s+/g, ' ').trim()
const messages = () => toasts.value.map((t) => t.message)
const modalButton = (label) => [...document.body.querySelectorAll('button')].filter((b) => b.textContent.trim() === label).at(-1)
const apps = []

const EVENT_TYPES = [{ type: 'task.created', description: 'A task is created.' }, { type: 'pano.updated', description: 'A Pano doc changes.' }]
const hook = (over = {}) => ({ id: 'h1', url: 'https://a.example.com/x', description: '', events: ['*'], enabled: true, ...over })

async function mount(props = {}, path = '/workspaces/ws1/settings?tab=addon-webhook-webhooks') {
  const el = document.createElement('div')
  document.body.append(el)
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:any(.*)*', component: { render: () => null } }] })
  await router.push(path)
  const app = createApp({ render: () => h(WebhooksPanel, { workspaceId: 'ws1', ...props }) })
  app.use(router)
  app.mount(el)
  apps.push(app)
  await flush()
  return { el, router }
}

async function click(el) {
  el.click()
  await flush()
}

async function type(input, value) {
  input.value = value
  input.dispatchEvent(new Event('input'))
  await flush()
}

beforeEach(() => {
  for (const fn of Object.values(api)) fn.mockReset()
  api.fetchWebhookEventTypes.mockResolvedValue({ eventTypes: EVENT_TYPES })
  api.fetchWebhookDeliveries.mockResolvedValue({ deliveries: [] })
  toasts.value = []
})

afterEach(() => {
  while (apps.length) apps.pop().unmount()
  document.body.innerHTML = ''
})

describe('the Webhooks tab', () => {
  it('explains webhooks when there are none, and adds the first one', async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [] })
    const { el, router } = await mount()
    expect(api.listWebhooks).toHaveBeenCalledWith('ws1')
    expect(text(q(el, 'webhooks-empty'))).toMatch(/^No webhooks yet A webhook sends an HTTP POST/)
    expect(q(el, 'webhooks-count')).toBeNull()

    await click(q(el, 'webhook-add-first'))
    expect(q(el, 'webhook-form')).not.toBeNull()
    await type(q(el, 'webhook-url'), 'https://a.example.com/x')
    q(el, 'webhook-events-all').querySelector('input').click()
    await flush()
    api.createWebhook.mockResolvedValue({ webhook: hook({ secret: 'whsec_new' }) })
    api.getWebhook.mockResolvedValue({ webhook: hook() })
    await click(q(el, 'webhook-save'))
    // Its page opens on the route, with the secret shown once.
    expect(router.currentRoute.value.query).toEqual({ tab: 'addon-webhook-webhooks', webhook: 'h1' })
    expect(q(el, 'webhook-detail')).not.toBeNull()
    expect(q(el, 'webhook-secret-value').value).toBe('whsec_new')

    await click(q(el, 'webhook-back'))
    expect(router.currentRoute.value.query).toEqual({ tab: 'addon-webhook-webhooks' })
    expect(qa(el, 'webhook-row').length).toBe(1)
    expect(text(q(el, 'webhooks-count'))).toBe('1 of 10')
  })

  it('lists each webhook\'s state, events and last delivery', async () => {
    api.listWebhooks.mockResolvedValue({
      webhooks: [
        hook({ description: 'Releases', lastDeliveryAt: '2026-12-09T07:00:00Z', lastStatus: 'succeeded' }),
        hook({ id: 'h2', url: 'https://b.example.com', enabled: false, disabledReason: 'failing', events: ['task.created', 'task.deleted', 'pano.*', 'message.created'] }),
      ],
    })
    const { el } = await mount()
    const [first, second] = qa(el, 'webhook-row')
    expect(first.getAttribute('aria-label')).toBe('Open the webhook to https://a.example.com/x')
    expect(first.textContent).toContain('Releases')
    expect(text(q(first, 'webhook-row-state'))).toBe('On')
    expect(text(q(first, 'webhook-row-events'))).toBe('All events')
    expect(q(first, 'webhook-row-last').children[0].textContent).toBe('succeeded')
    expect(text(q(second, 'webhook-row-state'))).toBe('Turned off: failing')
    expect(text(q(second, 'webhook-row-events'))).toBe('4 events')
    expect(second.textContent).toContain('pano.*')
    expect(second.textContent).not.toContain('message.created')
    expect(second.textContent).toContain('+1')
    expect(text(q(second, 'webhook-row-last'))).toBe('Nothing sent yet')
  })

  it('stops adding at the limit', async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: Array.from({ length: 10 }, (_, i) => hook({ id: `h${i}` })) })
    const { el } = await mount()
    expect(q(el, 'webhook-add').disabled).toBe(true)
    expect(q(el, 'webhook-add').title).toBe('A workspace has up to 10 webhooks')
  })

  it('adds another from the header, or thinks better of it', async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [hook()] })
    const { el } = await mount()
    expect(q(el, 'webhook-add').title).toBe('')
    await click(q(el, 'webhook-add'))
    expect(q(el, 'webhook-form')).not.toBeNull()
    await click(q(el, 'webhook-cancel'))
    expect(q(el, 'webhook-form')).toBeNull()
    expect(qa(el, 'webhook-row').length).toBe(1)
  })

  it('opens a webhook\'s page from the list or a link, edits it and deletes it', async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [hook(), hook({ id: 'h2', url: 'https://b.example.com' })] })
    api.getWebhook.mockResolvedValue({ webhook: hook() })
    const { el, router } = await mount({}, '/workspaces/ws1/settings?tab=addon-webhook-webhooks&webhook=h1')
    expect(q(el, 'webhook-detail')).not.toBeNull()
    expect(q(el, 'webhook-secret-value')).toBeNull()

    await click(q(el, 'webhook-edit'))
    expect(q(el, 'webhook-url').value).toBe('https://a.example.com/x')
    await type(q(el, 'webhook-description'), 'Renamed')
    api.updateWebhook.mockResolvedValue({ webhook: hook({ description: 'Renamed' }) })
    await click(q(el, 'webhook-save'))
    expect(q(el, 'webhook-form')).toBeNull()
    expect(q(el, 'webhook-detail')).not.toBeNull()

    // Turned off on its page: the list says so on the way back.
    api.updateWebhook.mockResolvedValue({ webhook: hook({ description: 'Renamed', enabled: false }) })
    await click(q(el, 'webhook-enabled'))
    api.deleteWebhook.mockResolvedValue(true)
    await click(q(el, 'webhook-delete'))
    await click(modalButton('Delete'))
    expect(router.currentRoute.value.query).toEqual({ tab: 'addon-webhook-webhooks' })
    expect(qa(el, 'webhook-row').map((r) => r.getAttribute('aria-label'))).toEqual(['Open the webhook to https://b.example.com'])

    api.getWebhook.mockResolvedValue({ webhook: hook({ id: 'h2', url: 'https://b.example.com' }) })
    await click(q(el, 'webhook-row'))
    expect(router.currentRoute.value.query.webhook).toBe('h2')
  })

  it('keeps an edit in the list when a webhook is changed on its page', async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [hook(), hook({ id: 'h2', url: 'https://b.example.com' })] })
    api.getWebhook.mockResolvedValue({ webhook: hook() })
    const { el } = await mount({}, '/workspaces/ws1/settings?tab=addon-webhook-webhooks&webhook=h1')
    api.updateWebhook.mockResolvedValue({ webhook: hook({ enabled: false }) })
    await click(q(el, 'webhook-enabled'))
    await click(q(el, 'webhook-back'))
    expect(qa(el, 'webhook-row-state').map(text)).toEqual(['Off', 'On'])
  })

  it('shows a fork its parent\'s webhooks, with a link to change them there', async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [hook()] })
    const { el } = await mount({ readOnly: true, parentId: 'p1', parentName: 'api' })
    expect(text(q(el, 'webhooks-fork-note'))).toMatch(/^These are api's webhooks/)
    expect(q(el, 'webhooks-fork-note').querySelector('a').getAttribute('href')).toBe('/workspaces/p1/settings?tab=addon-webhook-webhooks')
    expect(q(el, 'webhook-add')).toBeNull()
    apps.pop().unmount()

    api.listWebhooks.mockResolvedValue({ webhooks: [] })
    const empty = (await mount({ readOnly: true, parentId: 'p1', parentName: 'api' })).el
    expect(q(empty, 'webhooks-empty')).not.toBeNull()
    expect(q(empty, 'webhook-add-first')).toBeNull()
  })

  it('says why the list could not be read', async () => {
    api.listWebhooks.mockRejectedValue(new Error('offline'))
    const { el } = await mount()
    expect(messages()).toContain('offline')
    expect(q(el, 'webhooks-empty')).not.toBeNull()
  })
})

describe('the Webhooks tab of somebody working in another account', () => {
  const NOTE = 'You are working in someone else’s account, so you can see its webhooks but not change them.'
  const CHANGES = ['webhook-add', 'webhook-add-first', 'webhook-enabled', 'webhook-test', 'webhook-edit', 'webhook-delete', 'webhook-rotate', 'webhook-reveal']
  const offered = (el) => CHANGES.filter((t) => q(el, t))

  it('lists them, says why and offers no change', async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [hook()], readOnly: true })
    const { el } = await mount()
    expect(text(q(el, 'webhooks-elsewhere-note'))).toBe(NOTE)
    expect(qa(el, 'webhook-row')).toHaveLength(1)
    expect(offered(el)).toEqual([])
  })

  it('offers no first webhook', async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [], readOnly: true })
    const { el } = await mount()
    expect(q(el, 'webhooks-empty')).toBeTruthy()
    expect(q(el, 'webhooks-elsewhere-note')).toBeTruthy()
    expect(offered(el)).toEqual([])
  })

  it("shows one webhook's page with no change, from a link too", async () => {
    let answer
    api.listWebhooks.mockReturnValue(new Promise((r) => { answer = r }))
    api.getWebhook.mockResolvedValue({ webhook: hook() })
    const { el } = await mount({}, '/workspaces/ws1/settings?tab=addon-webhook-webhooks&webhook=h1')
    // Nothing is offered before the list has said who is asking.
    expect(offered(el)).toEqual([])
    answer({ webhooks: [hook()], readOnly: true })
    await flush()
    expect(q(el, 'webhook-detail')).toBeTruthy()
    expect(offered(el)).toEqual([])
    expect(text(q(el, 'webhook-secret'))).toContain('Only somebody working in their own account can reveal it.')
    expect(text(q(el, 'webhook-secret'))).not.toContain('parent')
    expect(q(el, 'webhooks-elsewhere-note')).toBeTruthy()
  })

  it("says of a fork whose webhooks they are, not that the parent's settings change them", async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [hook()], readOnly: true })
    const { el } = await mount({ readOnly: true, parentId: 'p1', parentName: 'api' })
    expect(q(el, 'webhooks-elsewhere-note')).toBeTruthy()
    expect(text(q(el, 'webhooks-fork-note'))).toBe("These are api's webhooks, and this fork's events are sent to them too.")
  })

  it('words a webhook that is failing or turned off for somebody who can only read', async () => {
    for (const [over, says] of [
      [{ enabled: false, disabledReason: 'failing' }, 'emailed the account’s owner. Only somebody working in their own account can turn it back on.'],
      [{ failingSince: '2026-12-01T10:00:00Z' }, 'the webhook is turned off and the account’s owner is emailed.'],
    ]) {
      api.listWebhooks.mockResolvedValue({ webhooks: [hook(over)], readOnly: true })
      api.getWebhook.mockResolvedValue({ webhook: hook(over) })
      const { el } = await mount({}, '/workspaces/ws1/settings?tab=addon-webhook-webhooks&webhook=h1')
      expect(text(q(el, 'webhook-failing-banner'))).toContain(says)
      expect(text(q(el, 'webhook-no-deliveries'))).toBe('Nothing sent in the last 3 days.')
      apps.pop().unmount()
      document.body.innerHTML = ''
    }
  })

  it('offers nothing while it does not know who is asking, the list unread', async () => {
    api.listWebhooks.mockRejectedValue(new Error('offline'))
    api.getWebhook.mockResolvedValue({ webhook: hook() })
    const { el } = await mount({}, '/workspaces/ws1/settings?tab=addon-webhook-webhooks&webhook=h1')
    expect(q(el, 'webhook-detail')).toBeFalsy()
    expect(offered(el)).toEqual([])
  })

  it("says nothing of it on one's own account", async () => {
    api.listWebhooks.mockResolvedValue({ webhooks: [hook()] })
    const { el } = await mount()
    expect(q(el, 'webhooks-elsewhere-note')).toBeFalsy()
    expect(q(el, 'webhook-add')).toBeTruthy()
  })
})
